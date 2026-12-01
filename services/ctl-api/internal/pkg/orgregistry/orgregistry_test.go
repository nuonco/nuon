package orgregistry

import "testing"

func TestGARTokenScope(t *testing.T) {
	if got := garTokenScope(false); got != garReadOnlyScope {
		t.Fatalf("pull scope = %s", got)
	}
	if got := garTokenScope(true); got != garScope {
		t.Fatalf("push scope = %s", got)
	}
}
