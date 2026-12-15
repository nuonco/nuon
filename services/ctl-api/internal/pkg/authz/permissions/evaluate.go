package permissions

import (
	"fmt"
	"slices"
)

// Target describes the resource being authorized, including ownership and related
// jobs or runners. Callers resolve these facts from trusted resource lookups.
type Target struct {
	ResolvedTarget
	RelatedJobs    []Scope
	RelatedRunners []Scope
}

func (t Target) ValidateShape() error {
	if !validScopeID(t.OrgID) || !validScopeID(t.ID) || (t.Kind == KindOrg && t.ID != t.OrgID) {
		return fmt.Errorf("target requires explicit org and resource IDs")
	}
	if err := t.Kind.Validate(); err != nil {
		return err
	}
	if err := t.validateAncestry(); err != nil {
		return err
	}
	for _, job := range t.RelatedJobs {
		if t.Kind != KindLogStream || job.Kind != KindRunnerJob || job.OrgID != t.OrgID || job.ValidateShape() != nil {
			return fmt.Errorf("invalid related job")
		}
	}
	for _, runner := range t.RelatedRunners {
		if (t.Kind != KindLogStream && t.Kind != KindRunnerJob) || runner.Kind != KindRunner || runner.OrgID != t.OrgID || runner.ValidateShape() != nil {
			return fmt.Errorf("invalid related runner")
		}
	}
	return nil
}

type MatchReason string

const (
	ReasonMatched           MatchReason = "matched"
	ReasonInvalidPermission MatchReason = "invalid_permission"
	ReasonInvalidTarget     MatchReason = "invalid_target"
	ReasonInvalidGrant      MatchReason = "invalid_grant"
	ReasonNoGrant           MatchReason = "no_grant"
)

type PermissionMatch struct {
	Matched bool
	Reason  MatchReason
}

type Check struct {
	Operation OperationID
	Target    Target
	Grants    []*CompiledGrant
}

// Match allows an operation when a grant includes it and its scope covers the
// target. Each binding's permissions and scope are evaluated together.
func (c *Catalog) Match(input Check) PermissionMatch {
	definition, ok := c.operations[input.Operation]
	if !ok {
		return PermissionMatch{Reason: ReasonInvalidPermission}
	}
	if input.Target.ValidateShape() != nil || !slices.Contains(definition.Targets, input.Target.Kind) {
		return PermissionMatch{Reason: ReasonInvalidTarget}
	}
	scopes, err := c.QueryScopes(input.Operation, input.Target.Kind, input.Target.OrgID, input.Grants)
	if err != nil {
		return PermissionMatch{Reason: ReasonInvalidGrant}
	}
	for _, scope := range scopes {
		if scope.covers(input.Target, input.Operation) {
			return PermissionMatch{Matched: true, Reason: ReasonMatched}
		}
	}
	return PermissionMatch{Reason: ReasonNoGrant}
}

func (s BindingScope) covers(target Target, operation OperationID) bool {
	if target.Kind == KindOrg && orgContextOperation(operation) && (s.Kind == KindApp || s.Kind == KindInstall) {
		return true
	}
	var rootID string
	switch s.Kind {
	case KindOrg:
		rootID = target.OrgID
	case KindApp:
		rootID = target.AppID
	case KindInstall:
		rootID = target.InstallID
	case KindRunnerJob:
		if RelatedScopeSupports(s.Kind, target.Kind, operation) {
			for _, job := range target.RelatedJobs {
				if s.selects(job.ID) {
					return true
				}
			}
			return false
		}
		if target.Kind == KindRunnerJob {
			rootID = target.ID
		}
	case KindRunner:
		if RelatedScopeSupports(s.Kind, target.Kind, operation) {
			for _, runner := range target.RelatedRunners {
				if s.selects(runner.ID) {
					return true
				}
			}
			return false
		}
		if target.Kind == KindRunner {
			rootID = target.ID
		}
	default:
		if s.Kind == target.Kind {
			rootID = target.ID
		}
	}
	return rootID != "" && s.selects(rootID)
}

func (s BindingScope) selects(id string) bool {
	return s.ID == "*" || s.ID == id
}

func scopeSupports(scope, target ResourceKind, operation OperationID) bool {
	switch scope {
	case KindOrg:
		return true
	case KindApp:
		return target != KindOrg || orgContextOperation(operation)
	case KindInstall:
		return target != KindApp && (target != KindOrg || orgContextOperation(operation))
	default:
		return scope == target || RelatedScopeSupports(scope, target, operation)
	}
}

// orgContextOperation reports whether an app or install binding grants the
// operation on its own org. Clients such as the CLI read these org details before
// acting on a scoped resource. The grant's org already matches the target's org.
func orgContextOperation(operation OperationID) bool {
	return operation == OrgInspect || operation == OrgFeaturesRead
}

// RelatedScopeSupports defines which operations a job or runner binding grants
// on associated resources, such as reading a job's log stream.
func RelatedScopeSupports(scope, target ResourceKind, operation OperationID) bool {
	switch scope {
	case KindRunnerJob:
		return target == KindLogStream && operation == LogStreamRead
	case KindRunner:
		return (target == KindRunnerJob && (operation == RunnerJobClaim || operation == RunnerJobInspect || operation == RunnerJobPlanRead)) ||
			(target == KindLogStream && operation == LogStreamAppend)
	default:
		return false
	}
}
