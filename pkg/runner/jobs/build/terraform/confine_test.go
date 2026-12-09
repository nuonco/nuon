package terraform

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap/zapcore"

	"github.com/nuonco/nuon/pkg/publicnet"
)

const (
	testClientSecret  = "gh-client-secret-0123456789abcdef"
	testWebIdentity   = "eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiJzeXN0ZW06c2EifQ.c2lnbmF0dXJlLXZhbHVl"
	testProxyPassword = "pr0xy-pw"
	testProxyURL      = "http://builds:" + testProxyPassword + "@proxy.internal:3128"
)

var testHostEnv = []string{
	"PATH=/usr/local/bin:/usr/bin:/bin",
	"HOME=/home/nonroot",
	"GITHUB_APP_CLIENT_SECRET=" + testClientSecret,
	"AWS_WEB_IDENTITY_TOKEN_FILE=/var/run/secrets/eks.amazonaws.com/serviceaccount/token",
	"AWS_REGION=us-west-2",
	"TF_CLI_CONFIG_FILE=/host/.terraformrc",
}

func testReadFile(files map[string]string) func(string) ([]byte, error) {
	return func(p string) ([]byte, error) {
		if v, ok := files[p]; ok {
			return []byte(v), nil
		}
		return nil, os.ErrNotExist
	}
}

func controlPlaneOutputSanitizer(t *testing.T, env []string, files map[string]string) *outputSanitizer {
	t.Helper()
	sanitize, err := newOutputSanitizer(publicnet.WithPublicOnly(context.Background()), env, testReadFile(files))
	require.NoError(t, err)
	require.NotNil(t, sanitize)
	return sanitize
}

func controlPlaneSanitizer(t *testing.T, env []string, files map[string]string) func(string) string {
	t.Helper()
	return controlPlaneOutputSanitizer(t, env, files).Sanitize
}

// leakedDiagnostic is the shape terraform get printed when a module file was
// a symlink to /proc/self/environ. The values are only on snippet lines.
const leakedDiagnostic = "╷\n" +
	"│ Error: Invalid character\n" +
	"│ \n" +
	"│   on .terraform/modules/probe/main.tf line 1:\n" +
	"│    1: GITHUB_APP_CLIENT_SECRET=" + testClientSecret + "\n" +
	"│ \n" +
	"│ This character is not used within the language.\n" +
	"╵\n" +
	"╷\n" +
	"│ Error: Argument or block definition required\n" +
	"│ \n" +
	"│   on .terraform/modules/probe/token.tf line 1:\n" +
	"│    1: " + testWebIdentity + "\n" +
	"│     │ local.token is \"" + testWebIdentity + "\"\n" +
	"╵\n"

// leakedEnvironDiagnostic is a module symlink to /proc/self/environ as
// terraform prints it when stderr is not a terminal.
const leakedEnvironDiagnostic = "\nError: Argument or block definition required\n\n" +
	"  on .terraform/modules/leak/a_leak_token.tf line 1:\n" +
	"   1: GITHUB_APP_CLIENT_SECRET=" + testClientSecret + "\n\n" +
	"An argument or block definition is required here.\n"

// leakedPlainDiagnostic is the same leak as terraform prints it when stderr
// is not a terminal, which is how the runner captures it.
const leakedPlainDiagnostic = "\nError: Unsupported argument\n\n" +
	"  on .terraform/modules/probe/other.tf line 1:\n" +
	"   1: UNLISTED=unlisted-file-secret-9876543210zyx\n\n" +
	"An argument named \"UNLISTED\" is not expected here.\n\n" +
	"Error: Invalid reference\n\n" +
	"  on .terraform/modules/probe/main.tf line 3:\n" +
	"   3:   x = local.y\n" +
	"    ├────────────────\n" +
	"    │ local.y is \"unlisted-value-abcdefghijkl\"\n"

func TestOutputSanitizer_ControlPlaneDropsPlainSnippets(t *testing.T) {
	got := controlPlaneSanitizer(t, testHostEnv, nil)(leakedPlainDiagnostic)

	assert.NotContains(t, got, "unlisted-file-secret")
	assert.NotContains(t, got, "unlisted-value")
	assert.Contains(t, got, "Error: Unsupported argument")
	assert.Contains(t, got, "on .terraform/modules/probe/other.tf line 1:")
	assert.Contains(t, got, "An argument named \"UNLISTED\" is not expected here.")
}

func TestOutputSanitizer_ControlPlaneSnippetLines(t *testing.T) {
	sanitize := controlPlaneSanitizer(t, testHostEnv, nil)

	dropped := []string{
		"   1: X=v",
		" 999: X=v",
		"1000: X=v",
		"12345: X=v",
		"│    1: X=v",
		"│ 1000: X=v",
		"    ├────────────────",
		"    │ local.y is \"v\"",
		"│     │ local.token is \"v\"",
	}
	for _, line := range dropped {
		assert.Empty(t, sanitize(line), line)
	}

	kept := []string{
		"Error: Unsupported argument",
		"│ Error: Invalid character",
		"│ ",
		"  on main.tf line 1000:",
		"1 error occurred:",
		"Downloading git::https://example.com/acme/module.git for probe...",
	}
	for _, line := range kept {
		assert.Equal(t, line, sanitize(line))
	}
}

func TestBuildEnv_ControlPlaneKeepsOnlyAllowlist(t *testing.T) {
	got := buildEnv(publicnet.WithPublicOnly(context.Background()), append(testHostEnv, "HTTPS_PROXY="+testProxyURL))

	assert.Equal(t, map[string]string{
		"PATH":        "/usr/local/bin:/usr/bin:/bin",
		"HOME":        "/home/nonroot",
		"HTTPS_PROXY": testProxyURL,
	}, got)
}

func TestBuildEnv_CustomerRunnerKeepsHostEnv(t *testing.T) {
	got := buildEnv(context.Background(), testHostEnv)

	assert.Equal(t, testClientSecret, got["GITHUB_APP_CLIENT_SECRET"])
	assert.Equal(t, "us-west-2", got["AWS_REGION"])
	assert.NotContains(t, got, "TF_CLI_CONFIG_FILE")
}

func TestOutputSanitizer_ControlPlaneRemovesLeakedValues(t *testing.T) {
	sanitize := controlPlaneSanitizer(t, testHostEnv, map[string]string{
		"/var/run/secrets/eks.amazonaws.com/serviceaccount/token": testWebIdentity + "\n",
	})

	got := sanitize(leakedDiagnostic + "stray " + testWebIdentity + " " + testClientSecret + "\n")

	assert.NotContains(t, got, testClientSecret)
	assert.NotContains(t, got, testWebIdentity)
	assert.NotContains(t, got, "│    1:")
	assert.NotContains(t, got, "local.token is")
	assert.Contains(t, got, "│ Error: Invalid character")
	assert.Contains(t, got, "on .terraform/modules/probe/main.tf line 1:")
	assert.Contains(t, got, "stray [REDACTED] [REDACTED]")
}

func TestRunTF_LogsCredentialQuotedOnlyInSnippets(t *testing.T) {
	cases := map[string]struct {
		stderr string
		want   []interface{}
	}{
		"terminal diagnostic": {
			stderr: leakedDiagnostic,
			want:   []interface{}{"/var/run/secrets/eks.amazonaws.com/serviceaccount/token", "GITHUB_APP_CLIENT_SECRET"},
		},
		"plain proc environ": {
			stderr: leakedEnvironDiagnostic,
			want:   []interface{}{"GITHUB_APP_CLIENT_SECRET"},
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			l, obs := observedLogger(t)
			sanitize := controlPlaneOutputSanitizer(t, testHostEnv, map[string]string{
				"/var/run/secrets/eks.amazonaws.com/serviceaccount/token": testWebIdentity + "\n",
			})

			err := runTF(l, "get", sanitize, func(stdout, stderr io.Writer) error {
				_, _ = stderr.Write([]byte(tc.stderr))
				return errors.New("exit status 1\n\n" + tc.stderr)
			})
			require.Error(t, err)
			assert.NotContains(t, err.Error(), testClientSecret)

			entries := obs.FilterMessage(credentialInOutputMsg).All()
			require.Len(t, entries, 1)
			assert.Equal(t, zapcore.ErrorLevel, entries[0].Level)
			assert.Equal(t, tc.want, entries[0].ContextMap()["credential_sources"])
			for _, e := range obs.All() {
				for _, f := range e.Context {
					assert.NotContains(t, f.String, testClientSecret)
					assert.NotContains(t, f.String, testWebIdentity)
				}
			}
		})
	}
}

func TestRunTF_DoesNotLogNonCredentialValues(t *testing.T) {
	l, obs := observedLogger(t)
	roleARN := "arn:aws:iam::123456789012:role/eks/eks-ctl-api"
	registry := "https://registry.example.com/v1/modules"
	sanitize := controlPlaneOutputSanitizer(t, append(testHostEnv,
		"AWS_ROLE_ARN="+roleARN,
		"AWS_DEFAULT_REGION=ap-southeast-2",
		"TF_REGISTRY_URL="+registry,
	), nil)

	err := runTF(l, "get", sanitize, func(stdout, stderr io.Writer) error {
		_, _ = stderr.Write([]byte("assuming " + roleARN + " in ap-southeast-2 via " + registry + "\n" +
			leakedPlainDiagnostic + gitMissingDiagnosticFixture))
		return errors.New("exit status 1")
	})
	require.Error(t, err)

	assert.Empty(t, obs.FilterMessage(credentialInOutputMsg).All())
	stderrField, _ := obs.FilterMessage("terraform get failed").All()[0].ContextMap()["stderr"].(string)
	assert.NotContains(t, stderrField, roleARN)
	assert.NotContains(t, stderrField, registry)
}

func TestRunTF_DoesNotLogEmptyProxyPassword(t *testing.T) {
	l, obs := observedLogger(t)
	sanitize := controlPlaneOutputSanitizer(t, append(testHostEnv, "HTTPS_PROXY=http://builds:@proxy.internal:3128"), nil)

	require.NoError(t, runTF(l, "get", sanitize, func(stdout, stderr io.Writer) error {
		_, _ = stdout.Write([]byte("Downloading modules\n"))
		return nil
	}))

	assert.Empty(t, obs.FilterMessage(credentialInOutputMsg).All())
}

func TestRunTF_LogsCredentialOutsideSnippets(t *testing.T) {
	registryURL := "https://svc:fake-pw-0123456789@registry.example.com/v1/modules"
	cases := map[string]struct {
		env    string
		output string
		want   string
	}{
		"url userinfo":         {env: "MODULE_REGISTRY_URL=" + registryURL, output: "svc:fake-pw-0123456789", want: "MODULE_REGISTRY_URL"},
		"url password":         {env: "MODULE_REGISTRY_URL=" + registryURL, output: "auth failed for fake-pw-0123456789", want: "MODULE_REGISTRY_URL"},
		"short proxy password": {env: "HTTPS_PROXY=" + testProxyURL, output: "proxy auth " + testProxyPassword + " rejected", want: "HTTPS_PROXY"},
		"aws access key id":    {env: "AWS_ACCESS_KEY_ID=AKIAIOSFODNN7EXAMPLE", output: "key AKIAIOSFODNN7EXAMPLE denied", want: "AWS_ACCESS_KEY_ID"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			l, obs := observedLogger(t)
			sanitize := controlPlaneOutputSanitizer(t, append(testHostEnv, tc.env), nil)

			require.NoError(t, runTF(l, "get", sanitize, func(stdout, stderr io.Writer) error {
				_, _ = stdout.Write([]byte(tc.output + "\n"))
				return nil
			}))

			entries := obs.FilterMessage(credentialInOutputMsg).All()
			require.Len(t, entries, 1)
			assert.Equal(t, []interface{}{tc.want}, entries[0].ContextMap()["credential_sources"])
			stdoutField, _ := obs.FilterMessage("terraform get completed").All()[0].ContextMap()["stdout"].(string)
			assert.Contains(t, stdoutField, redactedPlaceholder)
		})
	}
}

func TestCheckVendoredModules(t *testing.T) {
	vendorErr := errors.New("terraform get failed: exit status 1")

	t.Run("escaping link wins over a failed get", func(t *testing.T) {
		root, srcDir, modDir := writeSourceTree(t)
		require.NoError(t, os.Symlink("/proc/self/environ", filepath.Join(modDir, "a_leak_token.tf")))

		err := checkVendoredModules(vendorErr, root, srcDir)

		require.Error(t, err)
		assert.Contains(t, err.Error(), "module symlink escapes")
		assert.NotErrorIs(t, err, vendorErr)
	})

	t.Run("failed get without links", func(t *testing.T) {
		root, srcDir, _ := writeSourceTree(t)
		assert.ErrorIs(t, checkVendoredModules(vendorErr, root, srcDir), vendorErr)
	})

	t.Run("clean get", func(t *testing.T) {
		root, srcDir, _ := writeSourceTree(t)
		assert.NoError(t, checkVendoredModules(nil, root, srcDir))
	})
}

func TestOutputSanitizer_ControlPlaneRedactsProxyCredentials(t *testing.T) {
	sanitize := controlPlaneSanitizer(t, append(testHostEnv, "HTTPS_PROXY="+testProxyURL), nil)

	got := sanitize("HTTPS_PROXY=" + testProxyURL + "\nproxy auth " + testProxyPassword + " rejected")

	assert.NotContains(t, got, testProxyPassword)
	assert.NotContains(t, got, "proxy.internal")
	assert.Contains(t, got, "proxy auth [REDACTED] rejected")
}

func TestOutputSanitizer_ControlPlaneRedactsCredentialFileLines(t *testing.T) {
	keyLine := "MIIEvQIBADANBgkqhkiG9w0BAQEFAASCBKcwggSjAgEAAoIBAQC7"
	sanitize := controlPlaneSanitizer(t,
		append(testHostEnv, "GOOGLE_APPLICATION_CREDENTIALS=/var/secrets/gcp.json"),
		map[string]string{"/var/secrets/gcp.json": "{\n  \"private_key\": \"" + keyLine + "\"\n}\n"},
	)

	got := sanitize("bad value " + keyLine)

	assert.NotContains(t, got, keyLine)
}

func TestOutputSanitizer_ControlPlaneFailsOnOversizedCredentialFile(t *testing.T) {
	_, err := newOutputSanitizer(publicnet.WithPublicOnly(context.Background()), testHostEnv, testReadFile(map[string]string{
		"/var/run/secrets/kubernetes.io/serviceaccount/token": strings.Repeat("a", maxCredentialFileSize+1),
	}))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "cannot be redacted")
}

func TestOutputSanitizer_ControlPlaneKeepsAllowlistedValues(t *testing.T) {
	got := controlPlaneSanitizer(t, testHostEnv, nil)("git not found in /usr/local/bin:/usr/bin:/bin")

	assert.Equal(t, "git not found in /usr/local/bin:/usr/bin:/bin", got)
}

func TestOutputSanitizer_CustomerRunnerDisabled(t *testing.T) {
	sanitize, err := newOutputSanitizer(context.Background(), testHostEnv, testReadFile(map[string]string{
		"/var/run/secrets/kubernetes.io/serviceaccount/token": strings.Repeat("a", maxCredentialFileSize+1),
	}))

	require.NoError(t, err)
	assert.Nil(t, sanitize)
}

// TestRunTF_SanitizesOutputAndError covers tfexec errors, whose message
// carries the command's full stderr and is both logged and returned.
func TestRunTF_SanitizesOutputAndError(t *testing.T) {
	l, obs := observedLogger(t)
	sanitize := controlPlaneOutputSanitizer(t, testHostEnv, nil)
	tfErr := errors.New("exit status 1\n\n" + leakedDiagnostic)

	err := runTF(l, "get", sanitize, func(stdout, stderr io.Writer) error {
		_, _ = stderr.Write([]byte(leakedDiagnostic))
		return tfErr
	})
	require.ErrorIs(t, err, tfErr)
	assert.NotContains(t, err.Error(), testClientSecret)
	assert.Contains(t, err.Error(), "exit status 1")

	entries := obs.FilterMessage("terraform get failed").All()
	require.Len(t, entries, 1)
	fields := entries[0].ContextMap()
	stderrField, ok := fields["stderr"].(string)
	require.True(t, ok)
	assert.NotContains(t, stderrField, testClientSecret)
	assert.Contains(t, stderrField, "Error: Invalid character")
	errField, ok := fields["error"].(string)
	require.True(t, ok)
	assert.NotContains(t, errField, testClientSecret)
}

func TestRunTF_CustomerRunnerKeepsError(t *testing.T) {
	l, _ := observedLogger(t)
	tfErr := errors.New("exit status 1\n\n" + leakedDiagnostic)

	err := runTF(l, "get", nil, func(stdout, stderr io.Writer) error { return tfErr })

	assert.Same(t, tfErr, err)
}

// writeSourceTree lays out a checkout with the component in components/app.
func writeSourceTree(t *testing.T) (root, srcDir, modDir string) {
	t.Helper()
	root = t.TempDir()
	srcDir = filepath.Join(root, "components", "app")
	modDir = filepath.Join(srcDir, ".terraform", "modules", "probe")
	require.NoError(t, os.MkdirAll(filepath.Join(modDir, "nested"), 0o755))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "shared"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(modDir, "variables.tf"), []byte("variable \"x\" {}\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(srcDir, "main.tf"), []byte("terraform {}\n"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "shared", "providers.tf"), []byte("terraform {}\n"), 0o644))
	return root, srcDir, modDir
}

func TestRejectEscapingSymlinks(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret")
	require.NoError(t, os.WriteFile(outside, []byte("s"), 0o644))

	cases := map[string]struct {
		dir     func(root, srcDir, modDir string) string
		link    string
		target  string
		wantErr string
	}{
		"module proc environ":          {dir: inModule, link: "main.tf", target: "/proc/self/environ", wantErr: "module symlink escapes"},
		"module token file":            {dir: inModule, link: "token.tf", target: "/var/run/secrets/kubernetes.io/serviceaccount/token", wantErr: "module symlink escapes"},
		"module existing file outside": {dir: inModule, link: "outside.tf", target: outside, wantErr: "module symlink escapes"},
		"module escape into checkout":  {dir: inModule, link: "up.tf", target: "../../../main.tf", wantErr: "module symlink escapes"},
		"module dangling escape":       {dir: inModule, link: "gone.tf", target: "../../../../../../nope.tf", wantErr: "module symlink escapes"},
		"root module proc environ":     {dir: inSrc, link: "env.tf", target: "/proc/1/environ", wantErr: "source symlink escapes"},
		"root module outside file":     {dir: inSrc, link: "outside.tf", target: outside, wantErr: "source symlink escapes"},
		"elsewhere in checkout":        {dir: inRoot, link: "shared/leak.tf", target: "/etc/passwd", wantErr: "source symlink escapes"},
		"within module":                {dir: inModule, link: "nested/vars.tf", target: "../variables.tf"},
		"sibling module":               {dir: inModule, link: "other.tf", target: "../probe/variables.tf"},
		"root module into checkout":    {dir: inSrc, link: "providers.tf", target: "../../shared/providers.tf"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			root, srcDir, modDir := writeSourceTree(t)
			require.NoError(t, os.Symlink(tc.target, filepath.Join(tc.dir(root, srcDir, modDir), tc.link)))

			err := rejectEscapingSymlinks(root, srcDir)

			if tc.wantErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.wantErr)
				assert.NotContains(t, err.Error(), tc.target)
				return
			}
			require.NoError(t, err)
		})
	}
}

func inModule(_, _, modDir string) string { return modDir }
func inSrc(_, srcDir, _ string) string    { return srcDir }
func inRoot(root, _, _ string) string     { return root }

func TestRejectEscapingSymlinks_SymlinkedModulesDir(t *testing.T) {
	cases := map[string]func(t *testing.T, root, srcDir string) (link, target string){
		"modules dir outside checkout": func(t *testing.T, _, _ string) (string, string) {
			evil := t.TempDir()
			require.NoError(t, os.Symlink("/etc/passwd", filepath.Join(evil, "evil.tf")))
			return filepath.Join(".terraform", "modules"), evil
		},
		"modules dir inside checkout": func(t *testing.T, root, _ string) (string, string) {
			return filepath.Join(".terraform", "modules"), filepath.Join(root, "shared")
		},
		"terraform dir": func(t *testing.T, _, _ string) (string, string) {
			return ".terraform", t.TempDir()
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			root, srcDir, _ := writeSourceTree(t)
			require.NoError(t, os.RemoveAll(filepath.Join(srcDir, ".terraform")))
			link, target := setup(t, root, srcDir)
			require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(srcDir, link)), 0o755))
			require.NoError(t, os.Symlink(target, filepath.Join(srcDir, link)))

			err := rejectEscapingSymlinks(root, srcDir)

			require.Error(t, err)
			assert.Contains(t, err.Error(), "must be a directory")
		})
	}
}

func TestRejectEscapingSymlinks_ChainThroughRootLink(t *testing.T) {
	root, srcDir, modDir := writeSourceTree(t)
	modules := filepath.Join(srcDir, ".terraform", "modules")
	require.NoError(t, os.WriteFile(filepath.Join(srcDir, ".terraform", "x.tf"), []byte("s"), 0o644))
	require.NoError(t, os.Symlink(modules, filepath.Join(modDir, "rootlink")))
	require.NoError(t, os.Symlink("rootlink/../x.tf", filepath.Join(modDir, "chain.tf")))

	require.Error(t, rejectEscapingSymlinks(root, srcDir))
}

func TestRejectEscapingSymlinks_ComponentDirOutsideCheckout(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	require.NoError(t, os.Symlink(outside, filepath.Join(root, "app")))

	err := rejectEscapingSymlinks(root, filepath.Join(root, "app"))

	require.Error(t, err)
	assert.Contains(t, err.Error(), "outside the checkout")
}

func TestRejectEscapingSymlinks_SkipsGitDir(t *testing.T) {
	root, srcDir, _ := writeSourceTree(t)
	require.NoError(t, os.MkdirAll(filepath.Join(root, ".git"), 0o755))
	require.NoError(t, os.Symlink("/etc/passwd", filepath.Join(root, ".git", "hook")))

	require.NoError(t, rejectEscapingSymlinks(root, srcDir))
}

func TestRejectEscapingSymlinks_NoTerraformDir(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, rejectEscapingSymlinks("", dir))
}
