package require

import (
	"encoding/json"
	"slices"

	"github.com/gin-gonic/gin"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

const AcceptedPermissionsHeader = "X-Nuon-Accepted-Permissions"
const descriptionKey = "nuon.authz.description"

// RequirementDescription describes a route check, independently of caller grants.
// All entries on a route apply. any_organization admits one listed operation;
// other kinds require every listed operation. Conditional operations also apply
// when their stated request or resource condition holds.
// These hints describe admission, not sufficient authority for every handler effect.
type RequirementDescription struct {
	Kind        string                    `json:"kind"`
	Operations  []permissions.OperationID `json:"operations,omitempty"`
	Conditional []ConditionalOperation    `json:"conditional,omitempty"`
}

// ConditionalOperation documents when a resolver adds an operation. The resolver
// evaluates the condition; this text is a client hint, not executable policy.
type ConditionalOperation struct {
	Operation permissions.OperationID `json:"operation"`
	When      string                  `json:"when"`
}

func operationIDs(operations []permissions.OperationID) []permissions.OperationID {
	ids := slices.Clone(operations)
	slices.Sort(ids)
	return slices.Compact(ids)
}

func declareRoute(requirements []RequirementDescription) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		ctx.Set(nativeRouteKey, true)
		// Child declarations execute before inherited markers. Prepend the parent
		// requirements so nested groups retain their complete admission contract.
		description := append(slices.Clone(requirements), RouteRequirements(ctx)...)
		ctx.Set(descriptionKey, description)
		data, _ := json.Marshal(description)
		ctx.Header(AcceptedPermissionsHeader, string(data))
	}
}

// RouteRequirements is available before authentication; it never contains target
// IDs or the caller's effective permissions. A nil result means undeclared.
func RouteRequirements(ctx *gin.Context) []RequirementDescription {
	value, _ := ctx.Get(descriptionKey)
	requirements, _ := value.([]RequirementDescription)
	result := slices.Clone(requirements)
	for i := range result {
		result[i].Operations = slices.Clone(result[i].Operations)
		result[i].Conditional = slices.Clone(result[i].Conditional)
	}
	return result
}
