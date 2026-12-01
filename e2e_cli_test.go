package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// e2eEnv builds the git-ssh binary once and returns a runner bound to a temp
// HOME + XDG config so fixtures never touch the real ~/.ssh.
type e2eEnv struct {
	bin  string
	home string
	cfg  string
}

func newE2E(t *testing.T) *e2eEnv {
	t.Helper()
	if testing.Short() {
		t.Skip("skip e2e in short mode")
	}
	bin := filepath.Join(t.TempDir(), "git-ssh")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	home := t.TempDir()
	return &e2eEnv{
		bin:  bin,
		home: home,
		cfg:  filepath.Join(t.TempDir(), "config.json"),
	}
}

func (e *e2eEnv) run(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.Command(e.bin, append([]string{"-c", e.cfg}, args...)...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"HOME="+e.home,
		"XDG_CONFIG_HOME="+filepath.Join(e.home, ".config"),
	)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (e *e2eEnv) mustRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := e.run(t, dir, args...)
	if err != nil {
		t.Fatalf("git-ssh %v: %v\n%s", args, err, out)
	}
	return out
}

func (e *e2eEnv) sshConfig(t *testing.T) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(e.home, ".ssh", "config"))
	if err != nil {
		t.Fatalf("read ssh config: %v", err)
	}
	return string(body)
}

func TestE2EDoctorLifecycle(t *testing.T) {
	e := newE2E(t)

	// No profiles: doctor fails.
	out, err := e.run(t, t.TempDir(), "doctor")
	if err == nil {
		t.Fatalf("expected doctor failure with no profiles:\n%s", out)
	}
	if !strings.Contains(out, "no profiles configured") {
		t.Fatalf("unexpected output:\n%s", out)
	}

	// Add a profile with an auto-created managed key.
	out = e.mustRun(t, t.TempDir(), "add", "alice")
	if !strings.Contains(out, "Successfully added") {
		t.Fatalf("add output:\n%s", out)
	}

	// Doctor now passes: include line + fragment written by add.
	out = e.mustRun(t, t.TempDir(), "doctor")
	if !strings.Contains(out, "0 failure") {
		t.Fatalf("doctor should be clean:\n%s", out)
	}
	if !strings.Contains(out, "fingerprint:alice") {
		t.Fatalf("expected fingerprint finding:\n%s", out)
	}
	if !strings.Contains(e.sshConfig(t), "git-ssh.d/*.conf") {
		t.Fatal("~/.ssh/config missing include line")
	}
}

func TestE2EShowListUseUnuse(t *testing.T) {
	e := newE2E(t)

	e.mustRun(t, t.TempDir(), "add", "work", "--github-user", "acme", "--alias", "git-work")

	out := e.mustRun(t, t.TempDir(), "show", "work")
	for _, want := range []string{"profile: work", "github_user: acme", "host_alias: git-work", "fingerprint: SHA256:"} {
		if !strings.Contains(out, want) {
			t.Fatalf("show missing %q:\n%s", want, out)
		}
	}

	out = e.mustRun(t, t.TempDir(), "list")
	if !strings.Contains(out, "work") {
		t.Fatalf("list output:\n%s", out)
	}

	// Apply inside a real repo and verify remote rewrite + markers.
	repo := filepath.Join(t.TempDir(), "my-repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "init", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}

	out = e.mustRun(t, repo, "use", "work", "demo-repo")
	if !strings.Contains(out, "git@github.com:acme/demo-repo.git") {
		t.Fatalf("use output:\n%s", out)
	}

	url, err := exec.Command("git", "-C", repo, "remote", "get-url", "origin").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(url)); got != "git@github.com:acme/demo-repo.git" {
		t.Fatalf("origin=%q", got)
	}

	out = e.mustRun(t, repo, "current")
	if strings.TrimSpace(out) != "work" {
		t.Fatalf("current=%q", out)
	}

	out = e.mustRun(t, repo, "list")
	if !strings.Contains(out, "* work") {
		t.Fatalf("list should mark current repo:\n%s", out)
	}

	// doctor inside the repo sees the applied profile.
	out = e.mustRun(t, repo, "doctor")
	if !strings.Contains(out, "repo") || !strings.Contains(out, "0 failure") {
		t.Fatalf("doctor in repo:\n%s", out)
	}

	// Re-target origin to a different owner/repo.
	out = e.mustRun(t, repo, "use", "work", "other-org/other-repo")
	if !strings.Contains(out, "origin: updated git@github.com:other-org/other-repo.git") {
		t.Fatalf("retarget output:\n%s", out)
	}
	url, _ = exec.Command("git", "-C", repo, "remote", "get-url", "origin").Output()
	if got := strings.TrimSpace(string(url)); got != "git@github.com:other-org/other-repo.git" {
		t.Fatalf("origin after retarget=%q", got)
	}

	out = e.mustRun(t, repo, "unuse")
	if !strings.Contains(out, "removed") {
		t.Fatalf("unuse output:\n%s", out)
	}
	out = e.mustRun(t, repo, "current")
	if strings.TrimSpace(out) != "default" {
		t.Fatalf("current after unuse=%q", out)
	}
}

func TestE2EDoctorDetectsBrokenIdentity(t *testing.T) {
	e := newE2E(t)

	// Add with a throwaway key, then delete the key file.
	keyDir := t.TempDir()
	key := filepath.Join(keyDir, "id_ed25519")
	if out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-f", key, "-N", "", "-q").CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	e.mustRun(t, t.TempDir(), "add", "alice", "--identity", key)
	if err := os.Remove(key); err != nil {
		t.Fatal(err)
	}

	out, err := e.run(t, t.TempDir(), "doctor")
	if err == nil {
		t.Fatalf("expected doctor failure:\n%s", out)
	}
	if !strings.Contains(out, "identity file missing") {
		t.Fatalf("expected missing-identity finding:\n%s", out)
	}
}

func TestE2EFragmentAndIncludeOnDisk(t *testing.T) {
	e := newE2E(t)

	e.mustRun(t, t.TempDir(), "add", "alice", "--github-user", "acme", "--alias", "git-alice")

	fragPath := filepath.Join(e.home, ".ssh", "git-ssh.d", "alice.conf")
	frag, err := os.ReadFile(fragPath)
	if err != nil {
		t.Fatalf("fragment missing: %v", err)
	}
	text := string(frag)
	for _, want := range []string{"Host git-alice", "HostName github.com", "User git", "IdentityFile", "IdentitiesOnly yes"} {
		if !strings.Contains(text, want) {
			t.Fatalf("fragment missing %q:\n%s", want, text)
		}
	}

	// del removes the fragment.
	e.mustRun(t, t.TempDir(), "del", "alice")
	if _, err := os.Stat(fragPath); !os.IsNotExist(err) {
		t.Fatalf("fragment should be removed, stat err=%v", err)
	}
}
