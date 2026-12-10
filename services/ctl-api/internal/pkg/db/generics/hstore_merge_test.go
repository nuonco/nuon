package generics

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func mergeTestPtr(s string) *string {
	return &s
}

func TestMergeHstore_KeepsOtherKeys(t *testing.T) {
	existing := pgtype.Hstore{
		"managed_by":          mergeTestPtr("nuon/dashboard"),
		"previous_managed_by": mergeTestPtr("nuon/cli/install-config"),
	}

	got := MergeHstore(existing, map[string]string{"managed_by": "nuon/git/install-config"})

	if v, ok := got["managed_by"]; !ok || v == nil || *v != "nuon/git/install-config" {
		t.Fatalf("managed_by = %v, want nuon/git/install-config", got["managed_by"])
	}
	if v, ok := got["previous_managed_by"]; !ok || v == nil || *v != "nuon/cli/install-config" {
		t.Fatalf("previous_managed_by = %v, want nuon/cli/install-config (other keys must be kept)", got["previous_managed_by"])
	}
}

func TestMergeHstore_EmptyValueDeletesKey(t *testing.T) {
	existing := pgtype.Hstore{
		"a": mergeTestPtr("1"),
		"b": mergeTestPtr("2"),
	}

	got := MergeHstore(existing, map[string]string{"a": ""})

	if _, ok := got["a"]; ok {
		t.Fatalf("key a present after empty-value update, want deleted")
	}
	if v, ok := got["b"]; !ok || v == nil || *v != "2" {
		t.Fatalf("key b = %v, want 2 (untouched)", got["b"])
	}
}

func TestMergeHstore_NilExisting(t *testing.T) {
	got := MergeHstore(nil, map[string]string{"managed_by": "nuon/git/install-config"})

	if v, ok := got["managed_by"]; !ok || v == nil || *v != "nuon/git/install-config" {
		t.Fatalf("managed_by = %v, want nuon/git/install-config", got["managed_by"])
	}
	if len(got) != 1 {
		t.Fatalf("len(got) = %d, want 1", len(got))
	}
}
