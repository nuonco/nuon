package cmd

import (
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/nuonco/nuon/bins/nuon-local/internal/oidc"
)

var (
	flagOIDCAddr   string
	flagOIDCIssuer string
)

var oidcCmd = &cobra.Command{
	Use:    "oidc",
	Short:  "Run the embedded local OIDC provider",
	Hidden: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		srv, err := oidc.NewServer(flagOIDCIssuer)
		if err != nil {
			return err
		}
		fmt.Printf("nuon-local oidc listening on %s (issuer: %s)\n", flagOIDCAddr, flagOIDCIssuer)
		return http.ListenAndServe(flagOIDCAddr, srv.Handler())
	},
}

func init() {
	oidcCmd.Flags().StringVar(&flagOIDCAddr, "addr", ":5556", "listen address")
	oidcCmd.Flags().StringVar(&flagOIDCIssuer, "issuer", oidc.DefaultIssuer, "OIDC issuer URL")
}

func oidcPIDFile(stateDir string) string {
	return filepath.Join(stateDir, "oidc.pid")
}

func oidcHealthy() bool {
	c := &http.Client{Timeout: 500 * time.Millisecond}
	resp, err := c.Get("http://127.0.0.1:5556/healthz")
	if err != nil {
		return false
	}
	_ = resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

// ensureOIDCRunning starts the embedded OIDC provider in the background if it
// is not already listening on :5556.
func ensureOIDCRunning(stateDir string) error {
	if oidcHealthy() {
		return nil
	}

	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("resolve executable for embedded oidc: %w", err)
	}

	logFile, err := os.OpenFile(filepath.Join(stateDir, "oidc.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("open oidc log: %w", err)
	}
	defer logFile.Close()

	c := exec.Command(exe, "oidc", "--addr", ":5556", "--issuer", oidc.DefaultIssuer)
	c.Stdout = logFile
	c.Stderr = logFile
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := c.Start(); err != nil {
		return fmt.Errorf("start embedded oidc: %w", err)
	}

	_ = os.WriteFile(oidcPIDFile(stateDir), []byte(strconv.Itoa(c.Process.Pid)), 0o600)
	_ = c.Process.Release()

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if oidcHealthy() {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("embedded oidc did not become healthy on :5556 (see %s)", filepath.Join(stateDir, "oidc.log"))
}

func stopOIDC(stateDir string) {
	pidPath := oidcPIDFile(stateDir)
	raw, err := os.ReadFile(pidPath)
	if err != nil {
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(raw)))
	if err == nil && pid > 0 {
		if proc, err := os.FindProcess(pid); err == nil {
			_ = proc.Signal(syscall.SIGTERM)
		}
	}
	_ = os.Remove(pidPath)
}
