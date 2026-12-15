package permissions

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func strPtr(s string) *string { return &s }

func TestSetAddKeepsStrongerGrant(t *testing.T) {
	const org = "org_abc"
	for name, tc := range map[string]struct {
		grants []Permission
		want   Permission
	}{
		"all is not clobbered by a later read": {[]Permission{PermissionAll, PermissionRead}, PermissionAll},
		"read is upgraded to all":              {[]Permission{PermissionRead, PermissionAll}, PermissionAll},
		"read alone stays read":                {[]Permission{PermissionRead}, PermissionRead},
	} {
		t.Run(name, func(t *testing.T) {
			set := Set(NewSet())
			for _, grant := range tc.grants {
				require.NoError(t, set.Add(map[string]*string{org: strPtr(string(grant))}))
			}
			assert.Equal(t, Set{org: tc.want}, set)
		})
	}
}

func TestLegacyPolicyRemainsSeparate(t *testing.T) {
	for name, tc := range map[string]struct {
		document string
		want     Set
	}{
		"admin":          {`{"kind":"bundle","binding_kind":"org","permissions":["org.read","org.write"]}`, Set{"org_one": PermissionAll}},
		"reader":         {`{"kind":"bundle","binding_kind":"org","permissions":["org.read"]}`, Set{"org_one": PermissionRead}},
		"scoped install": {`{"kind":"resource_rules","api":"runner","binding_kind":"org","rules":[{"scope":{"kind":"install","id":"install_one"},"permissions":["install.all"]}]}`, Set{"org_one:install/install_one": PermissionAll}},
		"phone home":     {`{"kind":"resource_rules","binding_kind":"org","rules":[{"scope":{"kind":"phone_home","id":"version_one"},"permissions":["phone_home.create"]}]}`, Set{"org_one:phone_home/version_one": PermissionCreate}},
	} {
		t.Run(name, func(t *testing.T) {
			policy, err := DecodePolicy(PolicyFormatV3, []byte(tc.document))
			require.NoError(t, err)
			encoded, err := policy.MarshalJSON()
			require.NoError(t, err)
			assert.JSONEq(t, tc.document, string(encoded))
			grants, err := policy.Compile("org_one", Scope{KindOrg, "org_one", "org_one"})
			require.NoError(t, err)
			sources, err := LegacySources(grants)
			require.NoError(t, err)
			assert.Equal(t, tc.want, sources)
		})
	}
	_, err := DecodePolicy(PolicyFormatV3, []byte(`{"kind":"bundle","binding_kind":"org","permissions":["org:read"]}`))
	require.Error(t, err)
}
