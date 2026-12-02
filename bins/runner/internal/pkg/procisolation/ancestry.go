package procisolation

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const (
	runnerComm       = "runner"
	maxAncestryDepth = 128
)

// StartedByRunner reports whether any ancestor of this process is the runner
// binary. It checks the whole chain rather than PID 1 alone, because an install
// container may put an init or a shell at PID 1 with the runner beneath it. On
// Linux an unreadable /proc is treated as started by the runner, so a broken or
// masked procfs cannot be used to slip past the check.
func StartedByRunner() bool {
	if runtime.GOOS != "linux" {
		return false
	}
	under, err := underRunner("/proc", os.Getppid())
	return err != nil || under
}

func underRunner(procfs string, pid int) (bool, error) {
	for depth := 0; pid > 0 && depth < maxAncestryDepth; depth++ {
		comm, ppid, err := readProcess(procfs, pid)
		if err != nil {
			return false, err
		}
		if comm == runnerComm {
			return true, nil
		}
		if pid == 1 {
			return false, nil
		}
		pid = ppid
	}
	return false, nil
}

// readProcess returns a process's comm and parent pid from /proc/<pid>/stat.
// comm is read from the stat line rather than /proc/<pid>/comm so one read
// gives both fields. The comm field is parenthesised and may itself contain
// spaces or parentheses, so the line is split at the last ')'.
func readProcess(procfs string, pid int) (string, int, error) {
	raw, err := os.ReadFile(filepath.Join(procfs, strconv.Itoa(pid), "stat"))
	if err != nil {
		return "", 0, err
	}
	line := string(raw)
	open := strings.IndexByte(line, '(')
	closeIdx := strings.LastIndexByte(line, ')')
	if open < 0 || closeIdx < open {
		return "", 0, fmt.Errorf("malformed stat for pid %d", pid)
	}
	comm := line[open+1 : closeIdx]
	fields := strings.Fields(line[closeIdx+1:])
	if len(fields) < 2 {
		return "", 0, fmt.Errorf("malformed stat for pid %d", pid)
	}
	ppid, err := strconv.Atoi(fields[1])
	if err != nil {
		return "", 0, fmt.Errorf("malformed ppid for pid %d: %w", pid, err)
	}
	return comm, ppid, nil
}
