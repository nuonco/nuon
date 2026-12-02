package procisolation

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeProcess struct {
	pid  int
	comm string
	ppid int
}

func writeProcfs(t *testing.T, procs []fakeProcess) string {
	t.Helper()
	root := t.TempDir()
	for _, p := range procs {
		dir := filepath.Join(root, strconv.Itoa(p.pid))
		require.NoError(t, os.MkdirAll(dir, 0o755))
		stat := strconv.Itoa(p.pid) + " (" + p.comm + ") S " + strconv.Itoa(p.ppid) + " 1 1 0 -1 4194560 0\n"
		require.NoError(t, os.WriteFile(filepath.Join(dir, "stat"), []byte(stat), 0o644))
	}
	return root
}

func TestUnderRunner(t *testing.T) {
	cases := map[string]struct {
		procs []fakeProcess
		start int
		want  bool
	}{
		"action step under runner as pid 1": {
			procs: []fakeProcess{{1, "runner", 0}, {20, "sh", 1}},
			start: 20,
			want:  true,
		},
		"action step under runner beneath tini": {
			procs: []fakeProcess{{1, "tini", 0}, {7, "runner", 1}, {30, "bash", 7}, {31, "sh", 30}},
			start: 31,
			want:  true,
		},
		"host invocation from systemd": {
			procs: []fakeProcess{{1, "systemd", 0}, {400, "bash", 1}},
			start: 400,
			want:  false,
		},
		"comm with spaces and parens does not confuse the parser": {
			procs: []fakeProcess{{1, "systemd", 0}, {9, "my (odd) proc", 1}, {10, "sh", 9}},
			start: 10,
			want:  false,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			got, err := underRunner(writeProcfs(t, tc.procs), tc.start)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestUnderRunnerErrorsWhenProcfsUnreadable(t *testing.T) {
	root := writeProcfs(t, []fakeProcess{{1, "systemd", 0}})
	_, err := underRunner(root, 55)
	require.Error(t, err)
}

func TestUnderRunnerStopsOnCycle(t *testing.T) {
	root := writeProcfs(t, []fakeProcess{{5, "a", 6}, {6, "b", 5}})
	got, err := underRunner(root, 5)
	require.NoError(t, err)
	assert.False(t, got)
}
