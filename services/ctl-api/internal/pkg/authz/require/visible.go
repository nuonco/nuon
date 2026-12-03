package require

import (
	"fmt"

	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/middlewares/stderr"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

// VisibleMatch picks the record an org-wide name refers to. Names are unique only
// within an app, so when several records match, the caller sees just those its
// authority can read with operation. A single candidate is returned as is and is
// checked by the route's own requirement. It returns gorm.ErrRecordNotFound when
// no candidate is visible and a user error when several visible records match.
func VisibleMatch[T any](authority *authz.Authority, operation permissions.OperationID, candidates []T, target func(T) permissions.Target) (T, error) {
	var zero T
	if len(candidates) == 1 {
		return candidates[0], nil
	}
	var visible []T
	for _, candidate := range candidates {
		if authority.Check(operation, target(candidate)).Matched {
			visible = append(visible, candidate)
		}
	}
	switch len(visible) {
	case 0:
		return zero, gorm.ErrRecordNotFound
	case 1:
		return visible[0], nil
	default:
		return zero, stderr.ErrUser{
			Err:         fmt.Errorf("name matches %d records in different apps", len(visible)),
			Description: "this name is used in more than one app; use the ID or specify the app",
		}
	}
}
