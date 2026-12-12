package generics

import (
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func mergeTestPtr(s string) *string {
	return &s
}

func TestMergeHstore(t *testing.T) {
	cases := map[string]struct {
		existing pgtype.Hstore
		updates  map[string]string
		want     pgtype.Hstore
	}{
		"keeps_other_keys": {
			existing: pgtype.Hstore{
				"managed_by":          mergeTestPtr("nuon/dashboard"),
				"previous_managed_by": mergeTestPtr("nuon/cli/install-config"),
			},
			updates: map[string]string{"managed_by": "nuon/git/install-config"},
			want: pgtype.Hstore{
				"managed_by":          mergeTestPtr("nuon/git/install-config"),
				"previous_managed_by": mergeTestPtr("nuon/cli/install-config"),
			},
		},
		"empty_value_deletes_key": {
			existing: pgtype.Hstore{
				"a": mergeTestPtr("1"),
				"b": mergeTestPtr("2"),
			},
			updates: map[string]string{"a": ""},
			want: pgtype.Hstore{
				"b": mergeTestPtr("2"),
			},
		},
		"nil_existing": {
			existing: nil,
			updates:  map[string]string{"managed_by": "nuon/git/install-config"},
			want: pgtype.Hstore{
				"managed_by": mergeTestPtr("nuon/git/install-config"),
			},
		},
		"update_overrides_existing_key": {
			existing: pgtype.Hstore{
				"a": mergeTestPtr("1"),
			},
			updates: map[string]string{"a": "2"},
			want: pgtype.Hstore{
				"a": mergeTestPtr("2"),
			},
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got := MergeHstore(tc.existing, tc.updates)
			if !reflect.DeepEqual(pgtype.Hstore(got), tc.want) {
				t.Errorf("MergeHstore() = %v, want %v", got, tc.want)
			}
		})
	}
}
