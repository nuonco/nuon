package permissions

import (
	"fmt"
)

type ScopedPermissions struct {
	Scope       Scope
	Permissions PermissionSet
}

func LegacySources(grants []ScopedPermissions) (Set, error) {
	sources := Set(NewSet())
	for i := range grants {
		grant := &grants[i]
		if err := grant.Scope.ValidateShape(); err != nil {
			return nil, err
		}
		add := func(object string, verb Permission) error {
			if _, exists := sources[object]; exists {
				return fmt.Errorf("multiple rules target legacy object %q", object)
			}
			sources[object] = verb
			return nil
		}
		if grant.Scope.Kind == KindOrg {
			verb, err := LegacyOrgPermission(grant.Permissions)
			if err != nil {
				return nil, err
			}
			if verb != PermissionUnknown {
				if err := add(grant.Scope.OrgID, verb); err != nil {
					return nil, err
				}
			}
			continue
		}
		for permission := range grant.Permissions {
			var kind ResourceKind
			verb := PermissionAll
			switch {
			case grant.Scope.Kind == KindInstall && permission == LegacyInstallAll:
				kind = KindInstall
			case grant.Scope.Kind == KindInstall && permission == LegacyTelemetryAll:
				kind = KindTelemetry
			case grant.Scope.Kind == KindInstall && permission == LegacyStackAll:
				kind = KindStack
			case grant.Scope.Kind == KindRunnerJob && permission == LegacyRunnerJobAll:
				kind = KindRunnerJob
			case grant.Scope.Kind == KindPhoneHome && permission == LegacyPhoneHomeCreate:
				kind, verb = KindPhoneHome, PermissionCreate
			case grant.Scope.Kind == KindLogStream && permission == LegacyLogStreamCreate:
				kind, verb = KindLogStream, PermissionCreate
			default:
				return nil, fmt.Errorf("permission %q at %q scope is not supported by the legacy operation adapter", permission, grant.Scope.Kind)
			}
			if err := add(Object(grant.Scope.OrgID, kind, grant.Scope.ID), verb); err != nil {
				return nil, err
			}
		}
	}
	return sources, nil
}

func LegacyOrgPermission(set PermissionSet) (Permission, error) {
	if len(set) == 0 {
		return PermissionUnknown, nil
	}
	if _, ok := set[LegacyOrgRead]; ok {
		if len(set) == 1 {
			return PermissionRead, nil
		}
		if _, ok := set[LegacyOrgWrite]; ok && len(set) == 2 {
			return PermissionAll, nil
		}
	}
	return PermissionUnknown, fmt.Errorf("bundle is not supported by the legacy operation adapter")
}
