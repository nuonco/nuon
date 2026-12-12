package installconfigsync

import "testing"

func TestSyncStatusDescription(t *testing.T) {
	for _, tt := range []struct {
		name    string
		synced  int
		created int
		skipped int
		failed  int
		want    string
	}{
		{"no_skips_keeps_current_wording", 2, 0, 0, 0, "2 installs synced"},
		{"no_skips_with_failure_keeps_current_wording", 0, 0, 0, 1, "0 installs synced, 1 failed"},
		{"some_created_keeps_suffix", 2, 1, 0, 0, "2 installs synced (1 created)"},
		{"some_skipped_mentions_count", 2, 0, 1, 0, "2 installs synced, 1 skipped"},
		{"created_and_skipped", 2, 1, 1, 0, "2 installs synced (1 created), 1 skipped"},
		{"created_skipped_and_failed", 2, 1, 1, 1, "2 installs synced (1 created), 1 skipped, 1 failed"},
		{"all_skipped", 0, 0, 3, 0, "0 installs synced, 3 skipped"},
		{"failed_and_skipped", 1, 0, 2, 1, "1 installs synced, 2 skipped, 1 failed"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := syncStatusDescription(tt.synced, tt.created, tt.skipped, tt.failed); got != tt.want {
				t.Errorf("syncStatusDescription(%d, %d, %d, %d) = %q, want %q", tt.synced, tt.created, tt.skipped, tt.failed, got, tt.want)
			}
		})
	}
}
