package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kuyacarlo/ssh-profile/internal/apply"
	"github.com/kuyacarlo/ssh-profile/internal/config"
	"github.com/kuyacarlo/ssh-profile/internal/include"
	"github.com/matryer/is"
)

// Loose private-key permissions produce a keyperm warning with a chmod hint.
func TestRunKeyPermWarn(t *testing.T) {
	is := is.New(t)
	setupHealthyHome(t)

	key := writeKey(t, t.TempDir())
	is.NoErr(os.Chmod(key, 0o644)) // world-readable -> warn

	cfg := config.New()
	is.NoErr(cfg.Store("a", config.Profile{IdentityFile: key}))
	is.NoErr(os.WriteFile(include.FragmentPath("a"), []byte("# f\n"), 0o600))

	report := Run(cfg, nil)
	m := findingsByName(report)
	f, ok := m["keyperm:a"]
	is.True(ok)
	is.Equal(f.Level, Warn)
	is.True(strings.Contains(f.Detail, "chmod 600"))
	// Not a failure — doctor still passes overall.
	is.True(!report.Failed())
}

// Profile without a fragment on disk -> warn with rewrite hint.
func TestRunMissingFragmentWarn(t *testing.T) {
	is := is.New(t)
	setupHealthyHome(t)

	key := writeKey(t, t.TempDir())
	cfg := config.New()
	is.NoErr(cfg.Store("a", config.Profile{IdentityFile: key}))
	// Deliberately no fragment file.

	report := Run(cfg, nil)
	m := findingsByName(report)
	f, ok := m["fragment:a"]
	is.True(ok)
	is.Equal(f.Level, Warn)
	is.True(strings.Contains(f.Detail, "git-ssh use a"))
}

// Identity file that is a directory -> file.Exists fails -> Fail finding.
func TestRunIdentityIsDirectory(t *testing.T) {
	is := is.New(t)
	setupHealthyHome(t)

	dir := t.TempDir()
	cfg := config.New()
	is.NoErr(cfg.Store("a", config.Profile{IdentityFile: dir}))

	report := Run(cfg, nil)
	is.True(report.Failed())
	m := findingsByName(report)
	is.Equal(m["identity:a"].Level, Fail)
}

// IdentityFile "~" style path resolves through ParseFilePath.
func TestRunIdentityTildePath(t *testing.T) {
	is := is.New(t)
	home := withTestHome(t)

	sshDir := filepath.Join(home, ".ssh")
	is.NoErr(os.MkdirAll(filepath.Join(sshDir, "git-ssh.d"), 0o700))
	is.NoErr(os.WriteFile(filepath.Join(sshDir, "config"),
		[]byte("Include "+filepath.Join(sshDir, "git-ssh.d")+"/*.conf\n"), 0o600))

	// Put a key at ~/mykey and reference it as ~/mykey.
	key := writeKey(t, home)
	// writeKey puts it in dir/home — rename to home/mykey.
	// Actually writeKey(t, home) already writes home/id_ed25519.
	cfg := config.New()
	is.NoErr(cfg.Store("a", config.Profile{IdentityFile: "~/id_ed25519"}))
	is.NoErr(os.WriteFile(include.FragmentPath("a"), []byte("# f\n"), 0o600))

	report := Run(cfg, nil)
	m := findingsByName(report)
	// Should resolve and find the key.
	is.Equal(m["identity:a"].Level, OK)
	_ = key
}

// IdentityFile "~user/x" unsupported -> Fail.
func TestRunIdentityTildeUser(t *testing.T) {
	is := is.New(t)
	setupHealthyHome(t)

	cfg := config.New()
	is.NoErr(cfg.Store("a", config.Profile{IdentityFile: "~root/.ssh/id"}))

	report := Run(cfg, nil)
	is.True(report.Failed())
	m := findingsByName(report)
	is.Equal(m["identity:a"].Level, Fail)
	is.True(strings.Contains(m["identity:a"].Detail, "cannot resolve"))
}

// ssh-config unreadable mid-check: config is a directory -> ReadFile errors
// with non-IsNotExist -> Fail.
func TestRunSSHConfigIsDirectory(t *testing.T) {
	is := is.New(t)
	home := withTestHome(t)

	sshDir := filepath.Join(home, ".ssh")
	is.NoErr(os.MkdirAll(sshDir, 0o700))
	// Replace config path with a directory.
	is.NoErr(os.MkdirAll(filepath.Join(sshDir, "config"), 0o700))

	key := writeKey(t, t.TempDir())
	cfg := config.New()
	is.NoErr(cfg.Store("a", config.Profile{IdentityFile: key}))

	report := Run(cfg, nil)
	is.True(report.Failed())
	m := findingsByName(report)
	is.Equal(m["ssh-config"].Level, Fail)
}

// Profiles finding detail includes the count.
func TestRunProfileCountDetail(t *testing.T) {
	is := is.New(t)
	setupHealthyHome(t)

	key := writeKey(t, t.TempDir())
	cfg := config.New()
	is.NoErr(cfg.Store("a", config.Profile{IdentityFile: key}))
	is.NoErr(cfg.Store("b", config.Profile{IdentityFile: key}))
	for _, n := range []string{"a", "b"} {
		is.NoErr(os.WriteFile(include.FragmentPath(n), []byte("# f\n"), 0o600))
	}

	report := Run(cfg, nil)
	m := findingsByName(report)
	is.Equal(m["profiles"].Level, OK)
	is.True(strings.Contains(m["profiles"].Detail, "2 profile"))
}

// Repo applied but core.sshCommand empty -> warn (not fail).
func TestRunRepoEmptySSHCommand(t *testing.T) {
	is := is.New(t)
	setupHealthyHome(t)

	key := writeKey(t, t.TempDir())
	cfg := config.New()
	profile := config.Profile{IdentityFile: key, GithubUser: "a"}
	is.NoErr(cfg.Store("a", profile))
	is.NoErr(os.WriteFile(include.FragmentPath("a"), []byte("# f\n"), 0o600))

	vcs := &fakeVCS{
		repo:    true,
		top:     t.TempDir(),
		kv:      map[string]string{apply.ProfileKey: "a"}, // SSHCommand missing -> Get returns ""
		remotes: map[string]string{},
	}
	_ = profile
	report := Run(cfg, vcs)
	m := findingsByName(report)
	f, ok := m["repo-ssh-command"]
	is.True(ok)
	is.Equal(f.Level, Warn)
}
