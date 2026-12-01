package cmd

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matryer/is"
)

// runInRepo executes root inside dir (used to scope `use`/`doctor` to a repo).
func runInRepo(t *testing.T, dir string, args ...string) (string, string, error) {
	t.Helper()
	root := New()
	out := &bytes.Buffer{}
	errBuf := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(errBuf)
	root.SetArgs(args)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
	err = root.Command.Execute()
	return out.String(), errBuf.String(), err
}

func initRepo(t *testing.T) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "init", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return repo
}

func TestUseThenUnuseThenCurrent(t *testing.T) {
	is := is.New(t)
	withTestHome(t)

	cfg := filepath.Join(t.TempDir(), "config.json")
	key := writeTestKey(t, t.TempDir())

	root := New()
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"-c", cfg, "add", "alice", "--identity", key, "--github-user", "alice"})
	is.NoErr(root.Command.Execute())

	repo := initRepo(t)

	out, _, err := runInRepo(t, repo, "-c", cfg, "use", "alice", "--no-remote")
	is.NoErr(err)
	is.True(strings.Contains(out, "origin: skipped"))

	out, _, err = runInRepo(t, repo, "-c", cfg, "current")
	is.NoErr(err)
	is.Equal(strings.TrimSpace(out), "alice")

	out, _, err = runInRepo(t, repo, "-c", cfg, "unuse")
	is.NoErr(err)
	is.True(strings.Contains(out, "removed"))

	out, _, err = runInRepo(t, repo, "-c", cfg, "current")
	is.NoErr(err)
	is.Equal(strings.TrimSpace(out), "default")

	// core.sshCommand cleared.
	cmd := exec.Command("git", "-C", repo, "config", "--local", "--get", "core.sshCommand")
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("core.sshCommand still set: %s", out)
	}
}

func TestUseMissingProfileAndNotRepo(t *testing.T) {
	is := is.New(t)
	withTestHome(t)

	cfg := filepath.Join(t.TempDir(), "config.json")
	key := writeTestKey(t, t.TempDir())

	root := New()
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"-c", cfg, "add", "alice", "--identity", key})
	is.NoErr(root.Command.Execute())

	repo := initRepo(t)
	_, _, err := runInRepo(t, repo, "-c", cfg, "use", "ghost")
	is.True(err != nil)
	is.True(strings.Contains(err.Error(), "no profile"))

	// `use` outside a repo fails before touching config.
	notRepo := t.TempDir()
	_, _, err = runInRepo(t, notRepo, "-c", cfg, "use", "alice")
	is.True(err != nil)
	is.True(strings.Contains(err.Error(), "not a valid git repository"))
}

func TestDoctorInsideRepoHealthy(t *testing.T) {
	is := is.New(t)
	withTestHome(t)

	cfg := filepath.Join(t.TempDir(), "config.json")
	// Real key so doctor fingerprint + ssh-command checks pass.
	keyDir := t.TempDir()
	key := filepath.Join(keyDir, "id_ed25519")
	if out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-f", key, "-N", "", "-q").CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}

	root := New()
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"-c", cfg, "add", "alice", "--identity", key, "--github-user", "alice"})
	is.NoErr(root.Command.Execute())

	repo := initRepo(t)
	out, _, err := runInRepo(t, repo, "-c", cfg, "use", "alice", "demo-repo")
	is.NoErr(err)
	is.True(strings.Contains(out, "git@github.com:alice/demo-repo.git"))

	out, _, err = runInRepo(t, repo, "-c", cfg, "doctor")
	is.NoErr(err)
	is.True(strings.Contains(out, "repo"))
	is.True(strings.Contains(out, "0 failure"))
}

func TestShowWithManagedProfileAndAlias(t *testing.T) {
	is := is.New(t)
	withTestHome(t)

	cfg := filepath.Join(t.TempDir(), "config.json")

	root := New()
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"-c", cfg, "add", "work", "--github-user", "acme", "--alias", "git-work", "--set", "ForwardAgent=yes"})
	is.NoErr(root.Command.Execute())

	out := &bytes.Buffer{}
	root = New()
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"-c", cfg, "show", "work"})
	is.NoErr(root.Command.Execute())
	text := out.String()
	is.True(strings.Contains(text, "profile: work"))
	is.True(strings.Contains(text, "github_user: acme"))
	is.True(strings.Contains(text, "host_alias: git-work"))
	is.True(strings.Contains(text, "ForwardAgent: yes"))
	is.True(strings.Contains(text, "fingerprint: SHA256:"))
}

func TestListMarksCurrentRepo(t *testing.T) {
	is := is.New(t)
	withTestHome(t)

	cfg := filepath.Join(t.TempDir(), "config.json")
	key := writeTestKey(t, t.TempDir())

	root := New()
	root.SetOut(&bytes.Buffer{})
	root.SetErr(&bytes.Buffer{})
	root.SetArgs([]string{"-c", cfg, "add", "alice", "--identity", key})
	is.NoErr(root.Command.Execute())

	repo := initRepo(t)
	_, _, err := runInRepo(t, repo, "-c", cfg, "use", "alice", "--no-remote")
	is.NoErr(err)

	out, _, err := runInRepo(t, repo, "-c", cfg, "list")
	is.NoErr(err)
	is.True(strings.Contains(out, "* alice"))
}
