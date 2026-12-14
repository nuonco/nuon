package authz

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

// AccessContext carries authorized operation/target pairs to downstream handlers.
// Handlers use the captured resource facts to act on the targets that were checked.
type AccessContext struct {
	authority    *Authority
	requirements []Requirement
	selection    *Selection
}

func (a *AccessContext) Identity() Identity {
	return a.authority.identity
}

// Matches reports whether these checks used the given authority snapshot.
func (a *AccessContext) Matches(authority *Authority) bool {
	return a != nil && a.authority != nil && a.authority == authority
}

// Requirements returns a deep copy of the checked resource facts, preserving
// the authorization snapshot when callers modify the returned values.
func (a *AccessContext) Requirements() []Requirement {
	result := slices.Clone(a.requirements)
	for i := range result {
		result[i].Target.RelatedJobs = slices.Clone(result[i].Target.RelatedJobs)
		result[i].Target.RelatedRunners = slices.Clone(result[i].Target.RelatedRunners)
	}
	return result
}

// Target returns the sole checked target for an operation. Multi-target consumers
// must use Requirements rather than implicitly selecting one target.
func (a *AccessContext) Target(operation permissions.OperationID) (permissions.Target, error) {
	var found *permissions.Target
	for _, requirement := range a.Requirements() {
		if requirement.Operation != operation {
			continue
		}
		if found != nil {
			return permissions.Target{}, fmt.Errorf("operation %s has multiple checked targets", operation)
		}
		target := requirement.Target
		found = &target
	}
	if found == nil {
		return permissions.Target{}, fmt.Errorf("operation %s has no checked target", operation)
	}
	return *found, nil
}

// Require extends the checked set without modifying the original. Every new check
// must pass, and repeated references to a resource must agree on its ancestry and
// relationships, even when checking different operations on that resource.
func (a *AccessContext) Require(requirements ...Requirement) (*AccessContext, error) {
	if len(requirements) == 0 {
		return nil, fmt.Errorf("%w: operation requires an authorization target", ErrDenied)
	}
	result := &AccessContext{authority: a.authority, requirements: a.Requirements(), selection: a.selection}
	missing := false
	for _, requirement := range requirements {
		if match := a.authority.Check(requirement.Operation, requirement.Target); !match.Matched {
			if match.Reason != permissions.ReasonNoGrant {
				return nil, fmt.Errorf("%w: operation %s denied: %s", ErrDenied, requirement.Operation, match.Reason)
			}
			missing = true
		}
		requirement.Target.RelatedJobs = canonicalScopes(requirement.Target.RelatedJobs)
		requirement.Target.RelatedRunners = canonicalScopes(requirement.Target.RelatedRunners)
		duplicate := false
		for _, previous := range result.requirements {
			if previous.Target.Scope != requirement.Target.Scope {
				continue
			}
			if previous.Target.ResolvedTarget != requirement.Target.ResolvedTarget ||
				!slices.Equal(previous.Target.RelatedJobs, requirement.Target.RelatedJobs) ||
				!slices.Equal(previous.Target.RelatedRunners, requirement.Target.RelatedRunners) {
				return nil, fmt.Errorf("%w: conflicting checked resource %s", ErrDenied, requirement.Target.ID)
			}
			if previous.Operation == requirement.Operation {
				duplicate = true
			}
		}
		if !duplicate {
			result.requirements = append(result.requirements, requirement)
		}
	}
	if missing {
		return nil, a.authority.permissionDenied("all_of", requirements)
	}
	return result, nil
}

func canonicalScopes(scopes []permissions.Scope) []permissions.Scope {
	scopes = slices.Clone(scopes)
	slices.SortFunc(scopes, func(a, b permissions.Scope) int {
		return cmp.Or(cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.OrgID, b.OrgID), cmp.Compare(a.ID, b.ID))
	})
	return slices.Compact(scopes)
}
