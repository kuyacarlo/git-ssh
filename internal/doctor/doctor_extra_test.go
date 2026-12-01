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

// setupHealthyHome wires ~/.ssh/config + a fragment dir the way `add`/`use`
// leave them, so doctor reaches the checks under test.
func setupHealthyHome(t *testing.T) (string, string) {
	t.Helper()
	home := withTestHome(t)
	sshDir := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(filepath.Join(sshDir, "git-ssh.d"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sshDir, "config"),
		[]byte("Include "+filepath.Join(sshDir, "git-ssh.d")+"/*.conf\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return home, sshDir
}

func TestCounts(t *testing.T) {
	is := is.New(t)
	r := Report{Findings: []Finding{
		{Level: OK, Name: "a"},
		{Level: OK, Name: "b"},
		{Level: Warn, Name: "c"},
		{Level: Fail, Name: "d"},
		{Level: Fail, Name: "e"},
	}}
	ok, warn, fail := r.Counts()
	is.Equal(ok, 2)
	is.Equal(warn, 1)
	is.Equal(fail, 2)
	is.True(r.Failed())
	is.True(!Report{}.Failed())
}

func TestRunIdentityBadPathForms(t *testing.T) {
	is := is.New(t)
	setupHealthyHome(t)

	cfg := config.New()
	// "~nosuchuser/key" is rejected by file.ParseFilePath before stat.
	is.NoErr(cfg.Store("alice", config.Profile{IdentityFile: "~nosuchuser/key"}))
	// Empty identity_file — bypass Store validation by injecting into the map.
	cfg.Profiles["bob"] = config.Profile{IdentityFile: "   "}

	report := Run(cfg, nil)
	is.True(report.Failed())
	m := findingsByName(report)
	is.Equal(m["identity:alice"].Level, Fail)
	is.True(strings.Contains(m["identity:alice"].Detail, "cannot resolve"))
	is.Equal(m["identity:bob"].Level, Fail)
	is.True(strings.Contains(m["identity:bob"].Detail, "empty"))
}

func TestRunIdentityDirectoryIsMissing(t *testing.T) {
	is := is.New(t)
	setupHealthyHome(t)

	dir := t.TempDir()
	cfg := config.New()
	// Identity points at a directory — file.Exists rejects it.
	is.NoErr(cfg.Store("alice", config.Profile{IdentityFile: dir}))

	report := Run(cfg, nil)
	is.True(report.Failed())
	m := findingsByName(report)
	is.Equal(m["identity:alice"].Level, Fail)
}

func TestRunKeyNotPrivateKey(t *testing.T) {
	is := is.New(t)
	home, sshDir := setupHealthyHome(t)

	// A public-key file as identity -> classify=pubkey -> fail.
	pub := filepath.Join(home, ".ssh", "id_ed25519.pub")
	is2 := is.New(t)
	is2.NoErr(os.WriteFile(pub, []byte("ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFake comment\n"), 0o644))

	cfg := config.New()
	is2.NoErr(cfg.Store("alice", config.Profile{IdentityFile: pub}))
	is2.NoErr(os.WriteFile(filepath.Join(sshDir, "git-ssh.d", "alice.conf"), []byte("# f\n"), 0o600))

	report := Run(cfg, nil)
	is2.True(report.Failed())
	m := findingsByName(report)
	is2.Equal(m["keytype:alice"].Level, Fail)
	is2.True(strings.Contains(m["keytype:alice"].Detail, "pubkey"))
}

func TestRunFingerprintRealKeyOK(t *testing.T) {
	is := is.New(t)
	_, sshDir := setupHealthyHome(t)

	key := writeRealKey(t, t.TempDir())
	is.NoErr(os.Chmod(key, 0o600))

	cfg := config.New()
	is.NoErr(cfg.Store("alice", config.Profile{IdentityFile: key, GithubUser: "alice"}))
	is.NoErr(os.WriteFile(filepath.Join(sshDir, "git-ssh.d", "alice.conf"), []byte("# f\n"), 0o600))

	report := Run(cfg, nil)
	is.True(!report.Failed())
	m := findingsByName(report)
	f, ok := m["fingerprint:alice"]
	is.True(ok)
	is.Equal(f.Level, OK)
	is.True(strings.HasPrefix(f.Detail, "SHA256:"))
}

func TestRunSSHConfigUnreadable(t *testing.T) {
	is := is.New(t)
	home, _ := setupHealthyHome(t)

	// Replace config with a directory -> read fails non-IsNotExist.
	cfgPath := filepath.Join(home, ".ssh", "config")
	is.NoErr(os.Remove(cfgPath))
	is.NoErr(os.Mkdir(cfgPath, 0o700))

	key := writeKey(t, t.TempDir())
	cfg := config.New()
	is.NoErr(cfg.Store("alice", config.Profile{IdentityFile: key}))

	report := Run(cfg, nil)
	is.True(report.Failed())
	m := findingsByName(report)
	is.Equal(m["ssh-config"].Level, Fail)
}

func TestRunFragmentsDirUnreadable(t *testing.T) {
	is := is.New(t)
	home, _ := setupHealthyHome(t)

	// git-ssh.d as a file -> ReadDir errors (not IsNotExist) -> warn.
	dir := filepath.Join(home, ".ssh", "git-ssh.d")
	is.NoErr(os.RemoveAll(dir))
	is.NoErr(os.WriteFile(dir, []byte("x"), 0o600))

	key := writeKey(t, t.TempDir())
	cfg := config.New()
	is.NoErr(cfg.Store("alice", config.Profile{IdentityFile: key}))

	report := Run(cfg, nil)
	is.True(!report.Failed()) // fragment check is warn-only
	m := findingsByName(report)
	f, ok := m["fragments"]
	is.True(ok)
	is.Equal(f.Level, Warn)
}

func TestRunRepoSSHCommandMissingKey(t *testing.T) {
	is := is.New(t)
	setupHealthyHome(t)

	key := writeKey(t, t.TempDir())
	cfg := config.New()
	profile := config.Profile{IdentityFile: key, GithubUser: "alice"}
	is.NoErr(cfg.Store("alice", profile))
	is.NoErr(os.WriteFile(include.FragmentPath("alice"), []byte("# f\n"), 0o600))

	vcs := &fakeVCS{
		repo:    true,
		top:     t.TempDir(),
		kv:      map[string]string{apply.SSHCommand: `ssh -i "/gone/missing key" -o IdentitiesOnly=yes`},
		remotes: map[string]string{"origin": "git@github.com:alice/repo.git"},
	}
	_, err := apply.Use(vcs, "alice", profile, apply.Options{RemoteHost: "github.com", NoRemote: true})
	is.NoErr(err)
	// Point sshCommand at a missing key.
	vcs.kv[apply.SSHCommand] = `ssh -i "/gone/missing key" -o IdentitiesOnly=yes`

	report := Run(cfg, vcs)
	is.True(report.Failed())
	m := findingsByName(report)
	is.Equal(m["repo-ssh-command"].Level, Fail)
	is.True(strings.Contains(m["repo-ssh-command"].Detail, "missing key"))
}

func TestRunRepoOriginHostCompatible(t *testing.T) {
	is := is.New(t)
	setupHealthyHome(t)

	key := writeKey(t, t.TempDir())
	is.NoErr(os.Chmod(key, 0o600))
	cfg := config.New()
	profile := config.Profile{IdentityFile: key, GithubUser: "alice"} // remote_host empty -> github.com
	is.NoErr(cfg.Store("alice", profile))
	is.NoErr(os.WriteFile(include.FragmentPath("alice"), []byte("# f\n"), 0o600))

	// GitHub-family host www.github.com still counts as compatible.
	vcs := &fakeVCS{
		repo:    true,
		top:     t.TempDir(),
		kv:      map[string]string{},
		remotes: map[string]string{"origin": "git@github.com:alice/repo.git"},
	}
	_, err := apply.Use(vcs, "alice", profile, apply.Options{RemoteHost: "github.com", NoRemote: true})
	is.NoErr(err)

	report := Run(cfg, vcs)
	is.True(!report.Failed())
	m := findingsByName(report)
	_, hasOriginHost := m["origin-host"]
	is.True(!hasOriginHost)
}

func TestRunRepoNoOriginRemote(t *testing.T) {
	is := is.New(t)
	setupHealthyHome(t)

	key := writeKey(t, t.TempDir())
	is.NoErr(os.Chmod(key, 0o600))
	cfg := config.New()
	profile := config.Profile{IdentityFile: key, GithubUser: "alice", RemoteHost: "forge.example.com"}
	is.NoErr(cfg.Store("alice", profile))
	is.NoErr(os.WriteFile(include.FragmentPath("alice"), []byte("# f\n"), 0o600))

	// No remotes at all -> origin-host check skipped silently.
	vcs := &fakeVCS{repo: true, top: t.TempDir(), kv: map[string]string{}, remotes: map[string]string{}}
	_, err := apply.Use(vcs, "alice", profile, apply.Options{RemoteHost: "forge.example.com", NoRemote: true})
	is.NoErr(err)

	report := Run(cfg, vcs)
	is.True(!report.Failed())
	m := findingsByName(report)
	_, hasOriginHost := m["origin-host"]
	is.True(!hasOriginHost)
}
