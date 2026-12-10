package installs

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/nuonco/nuon/services/ctl-api/internal/app"
)

// TestWriteManagedByMetadata_ReturnsDBError points gorm at a PostgreSQL address with
// nothing listening, so the metadata write fails and the error must surface to the caller.
func TestWriteManagedByMetadata_ReturnsDBError(t *testing.T) {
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

	if err := writeManagedByMetadata(context.Background(), db, existing); err == nil {
		t.Fatal("writeManagedByMetadata() error = nil, want non-nil when the DB write fails")
	}
}

// TestWriteManagedByMetadata_ReturnsErrorWhenContextCanceled passes an already-canceled context
// and asserts the metadata write fails instead of running with a dead context.
func TestWriteManagedByMetadata_ReturnsErrorWhenContextCanceled(t *testing.T) {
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

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := writeManagedByMetadata(ctx, db, existing); err == nil {
		t.Fatal("writeManagedByMetadata() error = nil, want non-nil when the context is canceled")
	}
}
