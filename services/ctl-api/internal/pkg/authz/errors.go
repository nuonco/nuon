package authz

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

type RequirementExpression struct {
	Kind         string
	Check        *Requirement
	Requirements []RequirementExpression
}

type PermissionDeniedError struct {
	Requirement RequirementExpression `json:"-"`
	response    error
}

func (e PermissionDeniedError) Error() string { return "required permission is not granted" }

func (e PermissionDeniedError) Unwrap() []error { return []error{ErrDenied, e.response} }

func (a *Authority) permissionDenied(kind string, requirements []Requirement) error {
	expr := RequirementExpression{Kind: kind}
	for _, req := range requirements {
		req.Target.RelatedJobs = slices.Clone(req.Target.RelatedJobs)
		req.Target.RelatedRunners = slices.Clone(req.Target.RelatedRunners)
		expr.Requirements = append(expr.Requirements, RequirementExpression{Kind: "check", Check: &req})
	}
	if len(expr.Requirements) == 1 {
		expr = expr.Requirements[0]
	}
	return PermissionDeniedError{Requirement: expr, response: expr.explain(a.catalog)}
}

func (expr RequirementExpression) public() *stderr.RequirementExpression {
	result := &stderr.RequirementExpression{Kind: expr.Kind}
	if expr.Check != nil {
		target := expr.Check.Target
		if target.Kind != permissions.KindOrg {
			return nil
		}
		result.Operation = string(expr.Check.Operation)
		result.Target = &stderr.TargetReference{Kind: string(target.Kind), ID: target.ID}
		return result
	}
	for _, child := range expr.Requirements {
		part := child.public()
		if part == nil {
			return nil
		}
		result.Requirements = append(result.Requirements, *part)
	}
	return result
}

func (expr RequirementExpression) explain(catalog *permissions.Catalog) error {
	public := expr.public()
	if public == nil {
		return stderr.ConcealedResource()
	}
	label := expr.label(catalog)
	if expr.Check != nil {
		label = "Required permission: " + label
	}
	return stderr.ErrAuthorization{
		Err: errors.New("organization access denied"), Code: "missing_permission",
		Authorization: &stderr.AuthorizationDetails{Requirement: public},
		Description:   label + ". Ask an organization administrator to review your access.",
	}
}

func (expr RequirementExpression) label(catalog *permissions.Catalog) string {
	if expr.Check != nil {
		return fmt.Sprintf("%s (%s)", catalog.OperationTitle(expr.Check.Operation), expr.Check.Operation)
	}
	labels := make([]string, 0, len(expr.Requirements))
	for _, child := range expr.Requirements {
		labels = append(labels, child.label(catalog))
	}
	if expr.Kind == "any_of" {
		return "You need one of these permissions: " + strings.Join(labels, "; ")
	}
	return "You need all of these permissions: " + strings.Join(labels, "; ")
}
