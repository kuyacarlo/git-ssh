package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adrg/xdg"
	"github.com/kuyacarlo/ssh-profile/internal/apply"
	"github.com/kuyacarlo/ssh-profile/internal/config"
	"github.com/kuyacarlo/ssh-profile/internal/include"
	"github.com/matryer/is"
)

// fakeVCS implements apply.VCS for repo-state checks.
type fakeVCS struct {
	repo    bool
	top     string
	kv      map[string]string
	remotes map[string]string
}

func (f *fakeVCS) IsRepository() bool { return f.repo }

func (f *fakeVCS) Get(key string) (string, error) { return f.kv[key], nil }

func (f *fakeVCS) Set(key string, value string) error {
	if f.kv == nil {
		f.kv = map[string]string{}
	}
	f.kv[key] = value
	return nil
}

func (f *fakeVCS) Unset(key string) error {
	delete(f.kv, key)
	return nil
}

func (f *fakeVCS) TopLevel() (string, error) { return f.top, nil }

func (f *fakeVCS) HasRemote(name string) bool {
	_, ok := f.remotes[name]
	return ok
}

func (f *fakeVCS) GetRemote(name string) (string, error) { return f.remotes[name], nil }

func (f *fakeVCS) EnsureRemote(name string, value string) error {
	if f.remotes == nil {
		f.remotes = map[string]string{}
	}
	f.remotes[name] = value
	return nil
}

func withTestHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	xdg.Reload()
	return home
}

func writeKey(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(dir, "id_ed25519")
	pem := "-----BEGIN OPENSSH PRIVATE KEY-----\nAAAA\n-----END OPENSSH PRIVATE KEY-----\n"
	if err := os.WriteFile(path, []byte(pem), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func findingsByName(r Report) map[string]Finding {
	m := map[string]Finding{}
	for _, f := range r.Findings {
		m[f.Name] = f
	}
	return m
}

func TestRunNoProfiles(t *testing.T) {
	is := is.New(t)
	withTestHome(t)

	report := Run(config.New(), nil)
	is.True(report.Failed())
	f, ok := findingsByName(report)["profiles"]
	is.True(ok)
	is.Equal(f.Level, Fail)
}

func TestRunHealthyProfile(t *testing.T) {
	is := is.New(t)
	home := withTestHome(t)

	keyDir := t.TempDir()
	key := writeKey(t, keyDir)

	// Simulate what `git-ssh add` + `use` leave behind.
	sshDir := filepath.Join(home, ".ssh")
	is.NoErr(os.MkdirAll(sshDir, 0o700))
	is.NoErr(os.WriteFile(filepath.Join(sshDir, "config"),
		[]byte("Include "+filepath.Join(sshDir, "git-ssh.d")+"/*.conf\n"), 0o600))
	fragDir := filepath.Join(sshDir, "git-ssh.d")
	is.NoErr(os.MkdirAll(fragDir, 0o700))
	is.NoErr(os.WriteFile(filepath.Join(fragDir, "alice.conf"), []byte("# fragment\n"), 0o600))

	cfg := config.New()
	is.NoErr(cfg.Store("alice", config.Profile{
		IdentityFile: key,
		GithubUser:   "alice",
	}))

	report := Run(cfg, nil)
	is.True(!report.Failed())

	m := findingsByName(report)
	for _, name := range []string{"profiles", "identity:alice", "ssh-config", "fragment:alice"} {
		f, ok := m[name]
		is.True(ok)
		is.Equal(f.Level, OK)
	}
}

func TestRunMissingIdentityAndInclude(t *testing.T) {
	is := is.New(t)
	withTestHome(t)

	// ~/.ssh/config exists but lacks the include line; key file absent.
	sshDir := filepath.Join(os.Getenv("HOME"), ".ssh")
	is.NoErr(os.MkdirAll(sshDir, 0o700))
	is.NoErr(os.WriteFile(filepath.Join(sshDir, "config"), []byte("Host bastion\n"), 0o600))

	cfg := config.New()
	is.NoErr(cfg.Store("alice", config.Profile{
		IdentityFile: filepath.Join(t.TempDir(), "gone", "id_ed25519"),
		GithubUser:   "alice",
	}))

	report := Run(cfg, nil)
	is.True(report.Failed())

	m := findingsByName(report)
	is.Equal(m["identity:alice"].Level, Fail)
	is.Equal(m["ssh-config"].Level, Fail)
	is.Equal(m["fragment:alice"].Level, Warn)
}

func TestRunStaleFragmentAndAliasCollision(t *testing.T) {
	is := is.New(t)
	home := withTestHome(t)

	sshDir := filepath.Join(home, ".ssh")
	is.NoErr(os.MkdirAll(filepath.Join(sshDir, "git-ssh.d"), 0o700))
	is.NoErr(os.WriteFile(filepath.Join(sshDir, "config"),
		[]byte("Include "+filepath.Join(sshDir, "git-ssh.d")+"/*.conf\n"), 0o600))
	// Stale fragment from a deleted profile.
	is.NoErr(os.WriteFile(filepath.Join(sshDir, "git-ssh.d", "old.conf"), []byte("# old\n"), 0o600))

	keyDir := t.TempDir()
	key := writeKey(t, keyDir)

	cfg := config.New()
	// Two profiles forced onto the same alias.
	is.NoErr(cfg.Store("alice", config.Profile{IdentityFile: key, GithubUser: "a", HostAlias: "git"}))
	is.NoErr(cfg.Store("bob", config.Profile{IdentityFile: key, GithubUser: "b", HostAlias: "git"}))

	// Fragments for both profiles so only warn-level findings appear.
	for _, n := range []string{"alice", "bob"} {
		is.NoErr(os.WriteFile(include.FragmentPath(n), []byte("# f\n"), 0o600))
	}

	report := Run(cfg, nil)
	is.True(!report.Failed())

	m := findingsByName(report)
	is.Equal(m["alias:git"].Level, Warn)
	is.True(strings.Contains(m["fragments"].Detail, "old.conf"))
}

func TestRunRepoChecks(t *testing.T) {
	is := is.New(t)
	withTestHome(t)

	sshDir := filepath.Join(os.Getenv("HOME"), ".ssh")
	is.NoErr(os.MkdirAll(filepath.Join(sshDir, "git-ssh.d"), 0o700))
	is.NoErr(os.WriteFile(filepath.Join(sshDir, "config"),
		[]byte("Include "+filepath.Join(sshDir, "git-ssh.d")+"/*.conf\n"), 0o600))

	key := writeKey(t, t.TempDir())
	cfg := config.New()
	profile := config.Profile{IdentityFile: key, GithubUser: "alice"}
	is.NoErr(cfg.Store("alice", profile))
	is.NoErr(os.WriteFile(include.FragmentPath("alice"), []byte("# f\n"), 0o600))

	// Repo with alice applied via apply.Use.
	vcs := &fakeVCS{repo: true, top: t.TempDir(), kv: map[string]string{}, remotes: map[string]string{}}
	_, err := apply.Use(vcs, "alice", profile, apply.Options{RemoteHost: "github.com"})
	is.NoErr(err)

	report := Run(cfg, vcs)
	m := findingsByName(report)
	is.Equal(m["repo"].Level, OK)
	is.Equal(m["repo-ssh-command"].Level, OK)
	is.True(!report.Failed())
}

func TestRunRepoProfileMissingFromConfig(t *testing.T) {
	is := is.New(t)
	withTestHome(t)

	sshDir := filepath.Join(os.Getenv("HOME"), ".ssh")
	is.NoErr(os.MkdirAll(filepath.Join(sshDir, "git-ssh.d"), 0o700))
	is.NoErr(os.WriteFile(filepath.Join(sshDir, "config"),
		[]byte("Include "+filepath.Join(sshDir, "git-ssh.d")+"/*.conf\n"), 0o600))

	key := writeKey(t, t.TempDir())
	cfg := config.New()
	profile := config.Profile{IdentityFile: key, GithubUser: "alice"}
	is.NoErr(cfg.Store("alice", profile))
	is.NoErr(os.WriteFile(include.FragmentPath("alice"), []byte("# f\n"), 0o600))

	// Repo applied to a profile that was since deleted.
	vcs := &fakeVCS{repo: true, top: t.TempDir(), kv: map[string]string{}, remotes: map[string]string{}}
	_, err := apply.Use(vcs, "ghost", config.Profile{IdentityFile: key}, apply.Options{NoRemote: true})
	is.NoErr(err)

	report := Run(cfg, vcs)
	is.True(report.Failed())
	m := findingsByName(report)
	is.Equal(m["repo"].Level, Fail)
	is.True(strings.Contains(m["repo"].Detail, "ghost"))
}

func TestRunRepoNoProfileApplied(t *testing.T) {
	is := is.New(t)
	withTestHome(t)

	sshDir := filepath.Join(os.Getenv("HOME"), ".ssh")
	is.NoErr(os.MkdirAll(filepath.Join(sshDir, "git-ssh.d"), 0o700))
	is.NoErr(os.WriteFile(filepath.Join(sshDir, "config"),
		[]byte("Include "+filepath.Join(sshDir, "git-ssh.d")+"/*.conf\n"), 0o600))

	key := writeKey(t, t.TempDir())
	cfg := config.New()
	is.NoErr(cfg.Store("alice", config.Profile{IdentityFile: key, GithubUser: "alice"}))
	is.NoErr(os.WriteFile(include.FragmentPath("alice"), []byte("# f\n"), 0o600))

	vcs := &fakeVCS{repo: true, top: t.TempDir(), kv: map[string]string{}, remotes: map[string]string{}}

	report := Run(cfg, vcs)
	is.True(!report.Failed())
	m := findingsByName(report)
	is.Equal(m["repo"].Level, OK)
	is.True(strings.Contains(m["repo"].Detail, "no git-ssh profile"))
}

func TestSSHIdentityPath(t *testing.T) {
	is := is.New(t)
	is.Equal(sshIdentityPath(`ssh -i /home/u/.ssh/key -o IdentitiesOnly=yes`), "/home/u/.ssh/key")
	is.Equal(sshIdentityPath(`ssh -i "/path/with space/key" -o X`), "/path/with space/key")
	is.Equal(sshIdentityPath("ssh -o Foo=bar"), "")
}
