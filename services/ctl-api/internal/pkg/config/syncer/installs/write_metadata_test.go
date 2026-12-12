package installs

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

// TestWriteManagedByMetadata points gorm at a PostgreSQL address with nothing listening,
// so the metadata write fails and the error must surface to the caller.
func TestWriteManagedByMetadata(t *testing.T) {
	str := func(s string) *string { return &s }
	dsn := "host=127.0.0.1 port=1 user=acme password=acme dbname=acme sslmode=disable connect_timeout=1"
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{DisableAutomaticPing: true})
	if err != nil {
		t.Fatalf("gorm.Open() error = %v", err)
	}

	existing := &app.Install{
		ID:       "ins_acme_00000000",
		Metadata: pgtype.Hstore{"managed_by": str("nuon/dashboard")},
	}

	cases := []struct {
		name     string
		canceled bool
	}{
		{name: "db_error", canceled: false},
		{name: "canceled_context", canceled: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.canceled {
				cancel()
			}

			if err := writeManagedByMetadata(ctx, db, existing); err == nil {
				t.Fatal("writeManagedByMetadata() error = nil, want non-nil")
			}
		})
	}
}
