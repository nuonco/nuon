package generics

import (
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/nuonco/nuon/pkg/generics"
)

func ToStringMapAny(val pgtype.Hstore) map[string]any {
	vals := make(map[string]any, 0)
	for k, v := range val {
		vals[k] = *v
	}

	return vals
}

func ToStringMap(val pgtype.Hstore) map[string]string {
	vals := make(map[string]string, 0)
	for k, v := range val {
		vals[k] = *v
	}

	return vals
}

func ToHstore(val map[string]string) pgtype.Hstore {
	return pgtype.Hstore(ToPtrStringMap(val))
}

func ToPtrStringMap(val map[string]string) map[string]*string {
	vals := make(map[string]*string, 0)
	for k, v := range val {
		vals[k] = generics.ToPtr(v)
	}

	return vals
}

// MergeHstore returns a copy of existing with updates applied. An empty update value deletes the key.
func MergeHstore(existing pgtype.Hstore, updates map[string]string) pgtype.Hstore {
	merged := make(pgtype.Hstore, len(existing)+len(updates))
	for k, v := range existing {
		merged[k] = v
	}

	for k, v := range updates {
		if v == "" {
			delete(merged, k)
			continue
		}
		merged[k] = generics.ToPtr(v)
	}

	return merged
}

func HstoreValue(hstore pgtype.Hstore, k string) string {
	if hstore == nil {
		return ""
	}
	if v, ok := hstore[k]; ok && v != nil {
		return *v
	}
	return ""
}
