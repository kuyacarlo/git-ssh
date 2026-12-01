package git

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/matryer/is"
)

// initRepo creates a real git repo in a temp dir for integration-style tests.
func initRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if out, err := exec.Command("git", "init", dir).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	// git may warn about default branch; ignore.
	return dir
}

func chdir(t *testing.T, dir string) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(wd) })
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// Real-git round trip: IsRepository, Get/Set/Unset on local config.
func TestRealRepoConfig(t *testing.T) {
	is := is.New(t)
	dir := initRepo(t)
	chdir(t, dir)
	g := New()

	is.True(g.IsRepository())

	is.NoErr(g.Set("user.name", "tester"))
	v, err := g.Get("user.name")
	is.NoErr(err)
	is.Equal(v, "tester")

	is.NoErr(g.Unset("user.name"))
	// Unset of missing key is a no-op success.
	is.NoErr(g.Unset("user.name"))
	is.NoErr(g.Unset("never.set.key"))
}

// TopLevel returns the repo root even from a subdirectory.
func TestTopLevelFromSubdir(t *testing.T) {
	is := is.New(t)
	dir := initRepo(t)
	sub := filepath.Join(dir, "a", "b")
	is.NoErr(os.MkdirAll(sub, 0o755))

	// Run inside subdir.
	wd, err := os.Getwd()
	is.NoErr(err)
	is.NoErr(os.Chdir(sub))
	t.Cleanup(func() { _ = os.Chdir(wd) })

	g := New()
	top, err := g.TopLevel()
	is.NoErr(err)
	// git may return symlink-resolved path; compare via EvalSymlinks.
	want, _ := filepath.EvalSymlinks(dir)
	got, _ := filepath.EvalSymlinks(top)
	is.Equal(got, want)
}

// HasRemote/GetRemote/EnsureRemote against a real repo.
func TestRealRemotes(t *testing.T) {
	is := is.New(t)
	dir := initRepo(t)
	chdir(t, dir)
	g := New()

	is.True(!g.HasRemote("origin"))
	_, err := g.GetRemote("origin")
	is.True(err != nil)

	is.NoErr(g.EnsureRemote("origin", "git@github.com:a/b.git"))
	is.True(g.HasRemote("origin"))
	url, err := g.GetRemote("origin")
	is.NoErr(err)
	is.Equal(url, "git@github.com:a/b.git")

	// EnsureRemote updates when present.
	is.NoErr(g.EnsureRemote("origin", "git@github.com:c/d.git"))
	url, err = g.GetRemote("origin")
	is.NoErr(err)
	is.Equal(url, "git@github.com:c/d.git")

	// UnsetRemote removes; second call is a no-op.
	is.NoErr(g.UnsetRemote("origin"))
	is.True(!g.HasRemote("origin"))
	is.NoErr(g.UnsetRemote("origin"))
}

// IsRepository is false outside a repo.
func TestIsRepositoryFalse(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()
	wd, err := os.Getwd()
	is.NoErr(err)
	is.NoErr(os.Chdir(dir))
	t.Cleanup(func() { _ = os.Chdir(wd) })

	is.True(!New().IsRepository())
}

// Worktree support: git worktree shares the repo config; git-ssh use inside
// a linked worktree must resolve the same local config keys.
func TestWorktreeSharesConfig(t *testing.T) {
	is := is.New(t)
	if testing.Short() {
		t.Skip("worktree test needs real git")
	}
	dir := initRepo(t)
	// Need an initial commit for worktree add.
	gitIn(t, dir, "config", "user.email", "t@t")
	gitIn(t, dir, "config", "user.name", "t")
	is.NoErr(os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o644))
	gitIn(t, dir, "add", ".")
	gitIn(t, dir, "commit", "-m", "init")

	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, dir, "worktree", "add", wt)

	// Set config in main worktree; worktree shares .git/config.
	g := New()
	wd, err := os.Getwd()
	is.NoErr(err)
	is.NoErr(os.Chdir(wt))
	t.Cleanup(func() { _ = os.Chdir(wd) })

	is.True(g.IsRepository())
	is.NoErr(g.Set("core.sshCommand", "ssh -i /tmp/k -o IdentitiesOnly=yes"))
	v, err := g.Get("core.sshCommand")
	is.NoErr(err)
	is.Equal(v, "ssh -i /tmp/k -o IdentitiesOnly=yes")

	top, err := g.TopLevel()
	is.NoErr(err)
	got, _ := filepath.EvalSymlinks(top)
	want, _ := filepath.EvalSymlinks(wt)
	is.Equal(got, want)
}
