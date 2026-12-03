package serviceaccounts

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReadBindingsFile(t *testing.T) {
	for name, input := range map[string]string{
		"empty": "", "empty array": "[]", "null": "null", "object": "{}",
		"null assignment":   `[null]`,
		"null scope":        `[{"role_id":"role-acme","scope":null}]`,
		"missing scope":     `[{"role_id":"role-acme"}]`,
		"missing role":      `[{"scope":{"kind":"app","id":"app-acme"}}]`,
		"blank id":          `[{"role_id":"role-acme","scope":{"kind":"app","id":" "}}]`,
		"unknown key":       `[{"role_id":"role-acme","scope":{"kind":"app","id":"app-acme"},"role":"org-admin"}]`,
		"unknown scope key": `[{"role_id":"role-acme","scope":{"kind":"app","id":"app-acme","org_id":"org-acme"}}]`,
		"trailing value":    `[{"role_id":"role-acme","scope":{"kind":"app","id":"app-acme"}}] []`,
		"trailing garbage":  `[{"role_id":"role-acme","scope":{"kind":"app","id":"app-acme"}}] invalid`,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "bindings.json")
			require.NoError(t, os.WriteFile(path, []byte(input), 0600))
			_, err := readBindingsFile(path)
			require.Error(t, err)
		})
	}
	path := filepath.Join(t.TempDir(), "bindings.json")
	_, err := readBindingsFile(path)
	require.Error(t, err)
	require.NoError(t, os.WriteFile(path, []byte(`[{"role_id":"role-acme","scope":{"kind":"app","id":"app-acme"}},{"role_id":"role-other","scope":{"kind":"install","id":"install-acme"}}]`), 0600))
	bindings, err := readBindingsFile(path)
	require.NoError(t, err)
	require.Len(t, bindings, 2)
	require.Equal(t, "app-acme", bindings[0].Scope.ID)
	require.Equal(t, "install-acme", bindings[1].Scope.ID)
}
