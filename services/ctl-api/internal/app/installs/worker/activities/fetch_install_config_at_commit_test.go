package activities

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-playground/validator/v10"
	"github.com/stretchr/testify/require"

	"github.com/nuonco/nuon/pkg/workspace"
)

func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com",
		"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
	return strings.TrimSpace(string(out))
}

func writeInstall(t *testing.T, repo, name, region string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(repo, "installs"), 0o755))
	body := "name = \"" + name + "\"\n\n[aws_account]\nregion = \"" + region + "\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(repo, "installs", name+".toml"), []byte(body), 0o644))
}

func twoCommitRepo(t *testing.T) (repo, c1, c2 string) {
	repo = t.TempDir()
	gitRun(t, repo, "init", "-q", "-b", "main")
	writeInstall(t, repo, "acme", "us-west-2")
	gitRun(t, repo, "add", ".")
	gitRun(t, repo, "commit", "-q", "-m", "one")
	c1 = gitRun(t, repo, "rev-parse", "HEAD")
	writeInstall(t, repo, "acme", "us-east-1")
	gitRun(t, repo, "commit", "-qam", "two")
	c2 = gitRun(t, repo, "rev-parse", "HEAD")
	return
}

func TestStepModeUsesGivenCommit(t *testing.T) {
	repo, c1, c2 := twoCommitRepo(t)
	require.NotEqual(t, c1, c2)

	inst, err := fetchInstallAtGitSource(context.Background(), validator.New(),
		&workspace.GitSource{URL: repo, Ref: c1}, "installs", "acme")
	require.NoError(t, err)
	require.NotNil(t, inst)
	require.Equal(t, "us-west-2", inst.AWSAccount.Region)

	inst, err = fetchInstallAtGitSource(context.Background(), validator.New(),
		&workspace.GitSource{URL: repo, Ref: c2}, "installs", "acme")
	require.NoError(t, err)
	require.Equal(t, "us-east-1", inst.AWSAccount.Region)
}

func TestStepModeNoFile(t *testing.T) {
	repo, c1, _ := twoCommitRepo(t)
	inst, err := fetchInstallAtGitSource(context.Background(), validator.New(),
		&workspace.GitSource{URL: repo, Ref: c1}, "installs", "missing")
	require.NoError(t, err)
	require.Nil(t, inst)
}

func TestParseInstallFromDirNoFile(t *testing.T) {
	inst, err := parseInstallFromDir(context.Background(), t.TempDir(), "installs", "acme")
	require.NoError(t, err)
	require.Nil(t, inst)
}

func TestParseInstallFromDirFound(t *testing.T) {
	dir := t.TempDir()
	writeInstall(t, dir, "acme", "us-west-2")
	inst, err := parseInstallFromDir(context.Background(), dir, "installs", "acme")
	require.NoError(t, err)
	require.NotNil(t, inst)
	require.Equal(t, "acme", inst.Name)
}
