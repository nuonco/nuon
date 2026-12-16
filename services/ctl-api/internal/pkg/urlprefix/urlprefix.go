package urlprefix

import (
	"fmt"
	"net/url"
	"path"
	"strings"
)

// Validate reports the first entry that is not a usable https URL prefix.
func Validate(prefixes []string) error {
	for _, raw := range prefixes {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		if _, err := parsePrefix(raw); err != nil {
			return err
		}
	}
	return nil
}

// Matches reports whether rawURL is an https URL on the exact host of one of the
// prefixes with a path inside the prefix directory. Prefixes are directories: a prefix
// without a trailing slash still ends at a slash boundary. URLs with credentials, a
// query, a fragment or a path that changes under normalization never match.
func Matches(prefixes []string, rawURL string) bool {
	u, ok := parseCandidate(rawURL)
	if !ok {
		return false
	}
	for _, raw := range prefixes {
		if strings.TrimSpace(raw) == "" {
			continue
		}
		p, err := parsePrefix(raw)
		if err != nil {
			continue
		}
		if strings.EqualFold(u.Host, p.host) && strings.HasPrefix(u.Path, p.dir) {
			return true
		}
	}
	return false
}

type prefix struct {
	host string
	dir  string
}

func parsePrefix(raw string) (prefix, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return prefix{}, fmt.Errorf("url prefix %q is not a valid URL: %w", raw, err)
	}
	switch {
	case u.Scheme != "https":
		return prefix{}, fmt.Errorf("url prefix %q must use https", raw)
	case u.Host == "" || u.Hostname() == "":
		return prefix{}, fmt.Errorf("url prefix %q has no host", raw)
	case u.User != nil:
		return prefix{}, fmt.Errorf("url prefix %q must not contain credentials", raw)
	case u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#"):
		return prefix{}, fmt.Errorf("url prefix %q must not contain a query or fragment", raw)
	}

	dir := u.Path
	if !strings.HasSuffix(dir, "/") {
		dir += "/"
	}
	if dir != "/" && path.Clean(dir)+"/" != dir {
		return prefix{}, fmt.Errorf("url prefix %q has a path that is not normalized", raw)
	}
	return prefix{host: u.Host, dir: dir}, nil
}

func parseCandidate(raw string) (*url.URL, bool) {
	if strings.ContainsAny(raw, "\\#") {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, false
	}
	switch {
	case u.Scheme != "https":
		return nil, false
	case u.Hostname() == "":
		return nil, false
	case u.User != nil:
		return nil, false
	case u.RawQuery != "" || u.ForceQuery || u.Fragment != "":
		return nil, false
	case u.Path == "" || path.Clean(u.Path) != u.Path:
		return nil, false
	}
	return u, true
}
