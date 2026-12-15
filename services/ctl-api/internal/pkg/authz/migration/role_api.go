package migration

import (
	"fmt"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
	"github.com/nuonco/nuon/services/ctl-api/internal/pkg/authz/permissions"
)

func APIFromRole(role *app.Role) (permissions.API, bool, error) {
	if role == nil {
		return "", false, nil
	}
	hasDocument := role.HasPolicyDocument()
	if !hasDocument && role.Version < app.RoleVersionV2 {
		return "", false, nil
	}
	if hasDocument && len(role.Policies) != 1 {
		return "", true, fmt.Errorf("role %s requires one document policy", role.ID)
	}
	var found permissions.API
	var ok bool
	for _, policy := range role.Policies {
		api, has := permissions.APIFromPermissions(policy.Permissions)
		if policy.Document != nil {
			document, err := policy.DecodeDocument()
			if err != nil {
				return "", true, err
			}
			api, has = document.API(), document.API() != ""
		}
		if !has {
			continue
		}
		if ok && found != api {
			return "", true, fmt.Errorf("role %s has more than one api", role.ID)
		}
		found = api
		ok = true
	}
	if !ok && !hasDocument {
		return "", true, fmt.Errorf("role %s is missing an api permission", role.RoleType)
	}
	return found, ok, nil
}
