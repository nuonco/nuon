package sso

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type cacheEntry struct {
	StartURL  string    `json:"startUrl"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// session is the AWS SSO setup behind one profile.
type session struct {
	profile  string
	startURL string
	cacheDir string
}

// Ensure logs in when the profile uses AWS SSO and its cached token is missing
// or expired. Non-SSO profiles are a no-op.
func Ensure(ctx context.Context, profile string) error {
	s, ok, err := resolveSession(profile)
	if err != nil || !ok {
		return err
	}
	if s.valid(time.Now()) {
		return nil
	}

	fmt.Printf("AWS SSO session for profile %q is missing or expired; running `aws sso login`...\n", s.profile)
	if err := s.login(ctx); err != nil {
		return fmt.Errorf("aws sso login: %w", err)
	}
	return nil
}

// resolveSession returns the SSO session for profile, or "" as the start URL
// when the profile does not use SSO. An empty profile falls back to
// AWS_PROFILE, then to "default".
func resolveSession(profile string) (session, bool, error) {
	if profile == "" {
		profile = os.Getenv("AWS_PROFILE")
	}
	if profile == "" {
		profile = "default"
	}

	homeDir, err := os.UserHomeDir()
	if err != nil {
		return session{}, false, fmt.Errorf("resolve home directory: %w", err)
	}
	awsDir := filepath.Join(homeDir, ".aws")

	startURL, err := profileSSOStartURL(filepath.Join(awsDir, "config"), profile)
	if err != nil {
		return session{}, false, err
	}
	if startURL == "" {
		return session{}, false, nil
	}
	return session{profile: profile, startURL: startURL, cacheDir: filepath.Join(awsDir, "sso", "cache")}, true, nil
}

func (s session) valid(now time.Time) bool {
	return hasValidToken(s.cacheDir, s.startURL, now)
}

// login runs `aws sso login`, which opens a browser for approval.
func (s session) login(ctx context.Context) error {
	args := []string{"sso", "login"}
	if s.profile != "default" {
		args = append(args, "--profile", s.profile)
	}
	cmd := exec.CommandContext(ctx, "aws", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	return cmd.Run()
}

// profileSSOStartURL reads ~/.aws/config and returns the sso_start_url for
// profile (either directly on the profile or via its sso_session). Returns ""
// if the config file is absent or the profile does not use SSO.
func profileSSOStartURL(configPath, profile string) (string, error) {
	f, err := os.Open(configPath)
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("open %s: %w", configPath, err)
	}
	defer f.Close()

	sections := make(map[string]map[string]string)
	var current string
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			current = strings.TrimSpace(line[1 : len(line)-1])
			if sections[current] == nil {
				sections[current] = make(map[string]string)
			}
			continue
		}
		if current == "" {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		sections[current][strings.TrimSpace(k)] = strings.TrimSpace(v)
	}
	if err := scanner.Err(); err != nil {
		return "", fmt.Errorf("read %s: %w", configPath, err)
	}

	sectionName := "profile " + profile
	if profile == "default" {
		sectionName = "default"
	}
	prof := sections[sectionName]
	if prof == nil {
		return "", nil
	}
	if u := prof["sso_start_url"]; u != "" {
		return u, nil
	}
	if sess := prof["sso_session"]; sess != "" {
		if s := sections["sso-session "+sess]; s != nil {
			return s["sso_start_url"], nil
		}
	}
	return "", nil
}

func hasValidToken(cacheDir, startURL string, now time.Time) bool {
	// Fast path: AWS SDK hashes startUrl with SHA-1 for the cache filename.
	//nolint:gosec // AWS SDK specifies SHA-1 for SSO cache filenames
	sum := sha1.Sum([]byte(startURL))
	if entry, err := readCacheEntry(filepath.Join(cacheDir, hex.EncodeToString(sum[:])+".json")); err == nil {
		if entry.StartURL == startURL && entry.ExpiresAt.After(now) {
			return true
		}
	}

	files, err := os.ReadDir(cacheDir)
	if err != nil {
		return false
	}
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".json") {
			continue
		}
		entry, err := readCacheEntry(filepath.Join(cacheDir, f.Name()))
		if err != nil {
			continue
		}
		if entry.StartURL == startURL && entry.ExpiresAt.After(now) {
			return true
		}
	}
	return false
}

func readCacheEntry(path string) (cacheEntry, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return cacheEntry{}, err
	}
	var e cacheEntry
	if err := json.Unmarshal(data, &e); err != nil {
		return cacheEntry{}, err
	}
	return e, nil
}
