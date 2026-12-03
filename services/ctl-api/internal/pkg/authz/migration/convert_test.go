package migration

import (
	"context"
	"database/sql/driver"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"gorm.io/gorm"
)

func TestTransient(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"serialization failure": {&pgconn.PgError{Code: "40001"}, true},
		"deadlock":              {fmt.Errorf("wrapped: %w", &pgconn.PgError{Code: "40P01"}), true},
		"lock not available":    {&pgconn.PgError{Code: "55P03"}, true},
		"admin shutdown":        {&pgconn.PgError{Code: "57P01"}, true},
		"connection failure":    {&pgconn.PgError{Code: "08006"}, true},
		"bad connection":        {driver.ErrBadConn, true},
		"unique violation":      {&pgconn.PgError{Code: "23505"}, false},
		"undefined column":      {&pgconn.PgError{Code: "42703"}, false},
		"statement timeout":     {&pgconn.PgError{Code: "57014"}, false},
		"record not found":      {gorm.ErrRecordNotFound, false},
		"cancelled":             {context.Canceled, false},
		"deadline":              {fmt.Errorf("query: %w", context.DeadlineExceeded), false},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tc.want, transient(tc.err))
		})
	}
}
