package aws

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBootAuthMethod(t *testing.T) {
	script, err := os.ReadFile("init.sh")
	require.NoError(t, err)
	fn := regexp.MustCompile(`(?ms)^boot_auth_method\(\) \{.*?^\}`).Find(script)
	require.NotEmpty(t, fn)
	require.Contains(t, string(script), `RUNNER_AUTH_METHOD="$AUTH_METHOD" "$RUNNER_BIN" mng fetch-token`)

	for name, tc := range map[string]struct{ env, want string }{
		"default":            {"RUNNER_ID=run1\nRUNNER_AUTH_METHOD=iid\n", "iid"},
		"template override":  {"RUNNER_AUTH_METHOD=iid\nRUNNER_AUTH_METHOD=sts-bound\n", "sts-bound"},
		"quoted override":    {"RUNNER_AUTH_METHOD=iid\nRUNNER_AUTH_METHOD=\"sts-bound\"\n", "sts-bound"},
		"missing":            {"RUNNER_ID=run1\n", "iid"},
		"unsupported vendor": {"RUNNER_AUTH_METHOD=iid\nRUNNER_AUTH_METHOD=sts-vendor\n", "iid"},
		"similar name":       {"RUNNER_AUTH_METHOD=iid\nMY_RUNNER_AUTH_METHOD=sts\n", "iid"},
	} {
		t.Run(name, func(t *testing.T) {
			env := filepath.Join(t.TempDir(), "env")
			require.NoError(t, os.WriteFile(env, []byte(tc.env), 0o600))
			out, err := exec.Command("bash", "-c", "set -euo pipefail\n"+string(fn)+"\nboot_auth_method \"$1\"", "bash", env).CombinedOutput()
			require.NoError(t, err, string(out))
			require.Equal(t, tc.want, string(out))
		})
	}
}
