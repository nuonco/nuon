package installs

import (
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/stretchr/testify/assert"
)

func TestIsInstallConfigManaged(t *testing.T) {
	str := func(s string) *string { return &s }
	tests := map[string]struct {
		md   pgtype.Hstore
		want bool
	}{
		"nil":       {md: nil, want: false},
		"empty":     {md: pgtype.Hstore{}, want: false},
		"nil value": {md: pgtype.Hstore{"managed_by": nil}, want: false},
		"cli":       {md: pgtype.Hstore{"managed_by": str("nuon/cli/install-config")}, want: true},
		"git":       {md: pgtype.Hstore{"managed_by": str("nuon/git/install-config")}, want: true},
		"dashboard": {md: pgtype.Hstore{"managed_by": str("nuon/dashboard")}, want: false},
		"other":     {md: pgtype.Hstore{"managed_by": str("foo")}, want: false},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, IsInstallConfigManaged(tc.md))
		})
	}
}
