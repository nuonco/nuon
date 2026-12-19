package aws

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBootAuthMethod(t *testing.T) {
	script, err := os.ReadFile("init.sh")
	require.NoError(t, err)
	fn := regexp.MustCompile(`(?ms)^boot_auth_method\(\) \{.*?^\}`).Find(script)
	require.NotEmpty(t, fn)
	require.Contains(t, string(script), `RUNNER_AUTH_METHOD="$AUTH_METHOD" "$RUNNER_BIN" mng fetch-token`)
	settle := regexp.MustCompile(`(?ms)^AUTH_METHOD=\$\(boot_auth_method.*?>> "\$RUNNER_HOME/env"$`).Find(script)
	require.NotEmpty(t, settle)

	for name, tc := range map[string]struct{ env, want string }{
		"default":            {"RUNNER_ID=run1\nRUNNER_AUTH_METHOD=iid\n", "iid"},
		"template override":  {"RUNNER_AUTH_METHOD=iid\nRUNNER_AUTH_METHOD=sts-bound\n", "sts-bound"},
		"quoted override":    {"RUNNER_AUTH_METHOD=iid\nRUNNER_AUTH_METHOD=\"sts-bound\"\n", "sts-bound"},
		"missing":            {"RUNNER_ID=run1\n", "iid"},
		"unsupported vendor": {"RUNNER_AUTH_METHOD=iid\nRUNNER_AUTH_METHOD=sts-vendor\n", "iid"},
		"similar name":       {"RUNNER_AUTH_METHOD=iid\nMY_RUNNER_AUTH_METHOD=sts\n", "iid"},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			env := filepath.Join(home, "env")
			require.NoError(t, os.WriteFile(env, []byte(strings.TrimSuffix(tc.env, "\n")), 0o600))
			cmd := exec.Command("bash", "-c", "set -euo pipefail\n"+string(fn)+"\n"+string(settle)+"\nprintf '%s' \"$AUTH_METHOD\"")
			cmd.Env = append(os.Environ(), "RUNNER_HOME="+home)
			out, err := cmd.CombinedOutput()
			require.NoError(t, err, string(out))
			require.Equal(t, tc.want, string(out))

			written, err := os.ReadFile(env)
			require.NoError(t, err)
			require.True(t, strings.HasSuffix(string(written), "\nRUNNER_AUTH_METHOD="+tc.want+"\n"), "later logins read the same method: %q", written)
		})
	}
}
