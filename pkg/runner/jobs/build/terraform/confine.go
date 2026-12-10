package terraform

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/nuonco/nuon/pkg/publicnet"
)

// controlPlaneEnvAllowlist is the only host environment a control-plane
// build passes to terraform. The control-plane worker's environment holds
// platform secrets, and terraform echoes any file it fails to parse,
// including /proc/self/environ reached through a module symlink.
var controlPlaneEnvAllowlist = append(append([]string{}, unredactedEnvVars...), proxyEnvVars...)

// unredactedEnvVars are passed to terraform and never carry credentials, so
// their values are left in output.
var unredactedEnvVars = []string{
	"PATH",
	"HOME",
	"TMPDIR",
	"USER",
	"LANG",
	"LC_ALL",
	"NO_PROXY",
	"no_proxy",
	"SSL_CERT_FILE",
	"SSL_CERT_DIR",
	"CHECKPOINT_DISABLE",
}

// proxyEnvVars are passed to terraform but may embed a password, so they are
// still redacted from output.
var proxyEnvVars = []string{
	"HTTP_PROXY",
	"HTTPS_PROXY",
	"http_proxy",
	"https_proxy",
}

var credentialFileEnvVars = []string{
	"AWS_WEB_IDENTITY_TOKEN_FILE",
	"AZURE_FEDERATED_TOKEN_FILE",
	"GOOGLE_APPLICATION_CREDENTIALS",
}

var credentialFilePaths = []string{
	"/var/run/secrets/kubernetes.io/serviceaccount/token",
	"/var/run/secrets/eks.amazonaws.com/serviceaccount/token",
}

const (
	minRedactedValueLen   = 12
	maxCredentialFileSize = 64 << 10
	redactedPlaceholder   = "[REDACTED]"
)

// buildEnv returns the environment terraform runs with.
func buildEnv(ctx context.Context, env []string) map[string]string {
	scrubbed := scrubbedEnvMap(env)
	if !publicnet.PublicOnly(ctx) {
		return scrubbed
	}

	out := make(map[string]string, len(controlPlaneEnvAllowlist))
	for _, k := range controlPlaneEnvAllowlist {
		if v, ok := scrubbed[k]; ok {
			out[k] = v
		}
	}
	return out
}

// diagnosticSnippetRe matches the lines of a terraform diagnostic that quote
// source text or expression values, with or without the box glyphs terraform
// draws on a terminal. A file reached through a symlink, such as
// /proc/1/environ, is quoted on these lines. Line numbers are right-aligned
// to four columns, so from line 1000 the plain format has no leading space.
var diagnosticSnippetRe = regexp.MustCompile(`^\s*(?:│\s*)?(?:\d+:|\s+(?:│|├))`)

// credentialEnvNameRe matches host env var names whose values are
// credentials. Every other non-allowlisted value is still redacted, but a
// region, role ARN or URL in terraform output is not a credential read.
var credentialEnvNameRe = regexp.MustCompile(`(?i)(secret|token|passw|private|credential|api_?key|access_?key|_key$|dsn)`)

// outputSanitizer filters terraform output and errors in control-plane builds.
// A nil *outputSanitizer leaves output unchanged.
type outputSanitizer struct {
	replacer *strings.Replacer
	// credentials maps each credential value to the env var or file it came
	// from.
	credentials map[string]string
}

// newOutputSanitizer returns the filter applied to terraform output and errors
// before they are logged or returned, or nil outside the control plane.
// Control-plane builds drop quoted source and redact every host environment
// value and credential file, since the env allowlist does not stop terraform
// from reading /proc/1/environ or a projected token. A credential file too
// large to redact fails the build rather than going unredacted.
func newOutputSanitizer(ctx context.Context, env []string, readFile func(string) ([]byte, error)) (*outputSanitizer, error) {
	if !publicnet.PublicOnly(ctx) {
		return nil, nil
	}

	secrets := map[string]struct{}{}
	credentials := map[string]string{}
	addExact := func(v string) {
		if v != "" {
			secrets[v] = struct{}{}
		}
	}
	add := func(source, v string, credential bool) {
		for _, s := range append([]string{v}, strings.Split(v, "\n")...) {
			if s = strings.TrimSpace(s); len(s) >= minRedactedValueLen {
				addExact(s)
				if credential {
					credentials[s] = source
				}
			}
		}
	}

	unredacted := make(map[string]struct{}, len(unredactedEnvVars))
	for _, k := range unredactedEnvVars {
		unredacted[k] = struct{}{}
	}

	paths := append([]string{}, credentialFilePaths...)
	for _, kv := range env {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		if _, ok := unredacted[k]; !ok {
			add(k, v, credentialEnvNameRe.MatchString(k) && !slices.Contains(credentialFileEnvVars, k))
		}
		if u, err := url.Parse(v); err == nil && u.User != nil {
			pw, hasPassword := u.User.Password()
			if slices.Contains(proxyEnvVars, k) {
				addExact(pw)
				addExact(u.User.String())
			}
			if hasPassword && pw != "" {
				if slices.Contains(proxyEnvVars, k) {
					credentials[pw] = k
				}
				add(k, pw, true)
				add(k, u.User.String(), true)
			}
		}
		if slices.Contains(credentialFileEnvVars, k) && v != "" {
			paths = append(paths, v)
		}
	}
	for _, p := range paths {
		b, err := readFile(p)
		if err != nil {
			continue
		}
		if len(b) > maxCredentialFileSize {
			return nil, fmt.Errorf("credential file %s is larger than %d bytes and cannot be redacted", p, maxCredentialFileSize)
		}
		add(p, string(b), true)
		var doc any
		if json.Unmarshal(b, &doc) == nil {
			for _, s := range jsonStrings(doc) {
				add(p, s, true)
			}
		}
	}

	values := make([]string, 0, len(secrets))
	for v := range secrets {
		values = append(values, v)
	}
	sort.Slice(values, func(i, j int) bool { return len(values[i]) > len(values[j]) })
	pairs := make([]string, 0, len(values)*2)
	for _, v := range values {
		pairs = append(pairs, v, redactedPlaceholder)
	}
	return &outputSanitizer{
		replacer:    strings.NewReplacer(pairs...),
		credentials: credentials,
	}, nil
}

// Sanitize drops quoted source lines and redacts host values.
func (o *outputSanitizer) Sanitize(s string) string {
	if o == nil {
		return s
	}
	lines := strings.Split(s, "\n")
	kept := lines[:0]
	for _, line := range lines {
		if diagnosticSnippetRe.MatchString(line) {
			continue
		}
		kept = append(kept, line)
	}
	return o.replacer.Replace(strings.Join(kept, "\n"))
}

// CredentialSources returns the env vars and files whose credential values
// appear in raw, unsanitized output. Terraform quotes a file it reads through
// a symlink on the snippet lines Sanitize drops, so this must see them.
func (o *outputSanitizer) CredentialSources(raw ...string) []string {
	if o == nil {
		return nil
	}
	s := strings.Join(raw, "\n")
	seen := map[string]struct{}{}
	for v, source := range o.credentials {
		if strings.Contains(s, v) {
			seen[source] = struct{}{}
		}
	}
	sources := make([]string, 0, len(seen))
	for source := range seen {
		sources = append(sources, source)
	}
	sort.Strings(sources)
	return sources
}

func jsonStrings(v any) []string {
	switch t := v.(type) {
	case string:
		return []string{t}
	case []any:
		var out []string
		for _, e := range t {
			out = append(out, jsonStrings(e)...)
		}
		return out
	case map[string]any:
		var out []string
		for _, e := range t {
			out = append(out, jsonStrings(e)...)
		}
		return out
	}
	return nil
}

// sanitizedError replaces a terraform error's message, which carries the
// command's full stderr, with its sanitized form.
type sanitizedError struct {
	msg string
	err error
}

func (e *sanitizedError) Error() string { return e.msg }

func (e *sanitizedError) Unwrap() error { return e.err }

func readCredentialFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxCredentialFileSize+1))
}

// checkVendoredModules runs the symlink check even when `terraform get`
// failed: a module whose links point at host files fails to parse, and the
// symlink error is what identifies the attempt.
func checkVendoredModules(vendorErr error, sourceRoot, srcDir string) error {
	if err := rejectEscapingSymlinks(sourceRoot, srcDir); err != nil {
		return err
	}
	return vendorErr
}

// rejectEscapingSymlinks fails when a symlink in the checkout resolves
// outside it, or one under the vendored modules resolves outside the modules
// directory. Terraform reads through these links, and the install side
// refuses such an artifact anyway. It runs before `terraform get`, so root
// module links are refused before terraform reads them, and again after, for
// links in downloaded modules. `.terraform` and `.terraform/modules` must be
// real directories, since WalkDir does not descend into a symlinked one.
func rejectEscapingSymlinks(sourceRoot, srcDir string) error {
	if sourceRoot == "" {
		sourceRoot = srcDir
	}

	modulesDir := filepath.Join(srcDir, ".terraform", "modules")
	for _, dir := range []string{filepath.Dir(modulesDir), modulesDir} {
		info, err := os.Lstat(dir)
		if os.IsNotExist(err) {
			break
		}
		if err != nil {
			return fmt.Errorf("unable to stat %s: %w", dir, err)
		}
		if !info.IsDir() {
			relPath, _ := filepath.Rel(srcDir, dir)
			return fmt.Errorf("%s must be a directory, not a symlink or file", relPath)
		}
	}

	realRoot, err := filepath.EvalSymlinks(sourceRoot)
	if err != nil {
		return fmt.Errorf("unable to resolve source root: %w", err)
	}
	realSrcDir, err := filepath.EvalSymlinks(srcDir)
	if err != nil {
		return fmt.Errorf("unable to resolve source directory: %w", err)
	}
	if !withinDir(realRoot, realSrcDir) {
		return fmt.Errorf("source directory resolves outside the checkout")
	}
	realModulesDir := filepath.Join(realSrcDir, ".terraform", "modules")

	return filepath.WalkDir(realRoot, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		if d.Type()&fs.ModeSymlink == 0 {
			return nil
		}

		dir, kind := realRoot, "source"
		if withinDir(realModulesDir, path) {
			dir, kind = realModulesDir, "module"
		}
		ok, err := symlinkWithin(dir, path)
		if err != nil {
			return err
		}
		if !ok {
			relPath, _ := filepath.Rel(realRoot, path)
			return fmt.Errorf("%s symlink escapes its directory: %s", kind, relPath)
		}
		return nil
	})
}

// symlinkWithin reports whether link resolves inside dir, which must be a
// resolved path. A dangling link is checked lexically, which holds because
// every link inside dir is checked too.
func symlinkWithin(dir, link string) (bool, error) {
	if resolved, err := filepath.EvalSymlinks(link); err == nil {
		return withinDir(dir, resolved), nil
	}
	target, err := os.Readlink(link)
	if err != nil {
		return false, fmt.Errorf("unable to read symlink %s: %w", link, err)
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(link), target)
	}
	return withinDir(dir, filepath.Clean(target)), nil
}

func withinDir(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
