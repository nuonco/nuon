package service

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCreateServiceAccountNullableRole(t *testing.T) {
	for name, tc := range map[string]struct {
		body    string
		present bool
		role    string
	}{
		"omitted": {body: `{"name":"acme","bindings":[]}`},
		"null":    {body: `{"name":"acme","role":null}`},
		"empty":   {body: `{"name":"acme","role":""}`, present: true},
		"preset":  {body: `{"name":"acme","role":"org_read_only"}`, present: true, role: "org_read_only"},
	} {
		t.Run(name, func(t *testing.T) {
			var req CreateServiceAccountRequest
			require.NoError(t, json.Unmarshal([]byte(tc.body), &req))
			if !tc.present {
				require.Nil(t, req.Role)
				return
			}
			require.NotNil(t, req.Role)
			require.Equal(t, tc.role, *req.Role)
		})
	}
}
