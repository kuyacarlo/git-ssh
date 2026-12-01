package apply

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kuyacarlo/ssh-profile/internal/config"
	"github.com/matryer/is"
)

func writeKeyFile(t *testing.T, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	pem := "-----BEGIN OPENSSH PRIVATE KEY-----\nAAAA\n-----END OPENSSH PRIVATE KEY-----\n"
	if err := os.WriteFile(p, []byte(pem), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// Use refuses outside a git repo and on missing/invalid identity files.
func TestUseErrorPaths(t *testing.T) {
	is := is.New(t)

	// Not a repo.
	vcs := &fakeVCS{repo: false}
	_, err := Use(vcs, "a", config.Profile{IdentityFile: "x"}, Options{})
	is.True(err != nil)
	is.True(strings.Contains(err.Error(), "not a git repository"))

	// Missing identity file.
	vcs = &fakeVCS{repo: true, kv: map[string]string{}, remotes: map[string]string{}}
	_, err = Use(vcs, "a", config.Profile{IdentityFile: filepath.Join(t.TempDir(), "nope")}, Options{NoRemote: true})
	is.True(err != nil)

	// Identity that is a public key, not private.
	dir := t.TempDir()
	pub := writeKeyFile(t, dir, "id.pub")
	is.NoErr(os.WriteFile(pub, []byte("ssh-ed25519 AAAA c\n"), 0o644))
	vcs = &fakeVCS{repo: true, kv: map[string]string{}, remotes: map[string]string{}}
	_, err = Use(vcs, "a", config.Profile{IdentityFile: pub}, Options{NoRemote: true})
	is.True(err != nil)
	is.True(strings.Contains(err.Error(), "not a private key"))

	// Empty identity.
	vcs = &fakeVCS{repo: true, kv: map[string]string{}, remotes: map[string]string{}}
	_, err = Use(vcs, "a", config.Profile{IdentityFile: ""}, Options{NoRemote: true})
	is.True(err != nil)
}

// SSHCommandFor quotes paths containing spaces and shell metacharacters.
func TestSSHCommandForQuoting(t *testing.T) {
	is := is.New(t)

	// Path with space -> double-quoted in the ssh command.
	dir := filepath.Join(t.TempDir(), "my keys")
	is.NoErr(os.MkdirAll(dir, 0o755))
	key := writeKeyFile(t, dir, "id_ed25519")

	cmd, err := SSHCommandFor(key)
	is.NoErr(err)
	is.True(strings.Contains(cmd, `ssh -i "`))
	is.True(strings.Contains(cmd, "IdentitiesOnly=yes"))

	// Plain path -> unquoted.
	plain := writeKeyFile(t, t.TempDir(), "id_ed25519")
	cmd2, err := SSHCommandFor(plain)
	is.NoErr(err)
	is.True(!strings.Contains(cmd2, `"`))
	is.True(strings.Contains(cmd2, "ssh -i "+plain))
}

// Use with NoRemote still records the profile marker and ssh command.
func TestUseNoRemoteMarkers(t *testing.T) {
	is := is.New(t)
	key := writeKeyFile(t, t.TempDir(), "id_ed25519")
	vcs := &fakeVCS{repo: true, top: t.TempDir(), kv: map[string]string{}, remotes: map[string]string{}}

	res, err := Use(vcs, "work", config.Profile{IdentityFile: key}, Options{NoRemote: true})
	is.NoErr(err)
	is.Equal(res.RemoteAction, "skipped")
	is.Equal(vcs.kv[ProfileKey], "work")
	is.True(strings.Contains(vcs.kv[SSHCommand], "IdentitiesOnly=yes"))
}

// ensureOrigin via Use: explicit target on non-GitHub host rewrites origin.
func TestUseExplicitTargetForge(t *testing.T) {
	is := is.New(t)
	key := writeKeyFile(t, t.TempDir(), "id_ed25519")
	vcs := &fakeVCS{
		repo:    true,
		top:     t.TempDir(),
		kv:      map[string]string{},
		remotes: map[string]string{"origin": "git@github.com:old/repo.git"},
	}
	p := config.Profile{IdentityFile: key, GithubUser: "u"}
	res, err := Use(vcs, "f", p, Options{Target: "team/app", RemoteHost: "forge.example.com"})
	is.NoErr(err)
	is.Equal(res.RemoteURL, "git@forge.example.com:team/app.git")
	is.Equal(res.RemoteAction, "updated")
	is.Equal(vcs.remotes["origin"], "git@forge.example.com:team/app.git")
}

// Use with an existing compatible remote normalizes it to canonical form.
func TestUseNormalizesExistingRemote(t *testing.T) {
	is := is.New(t)
	key := writeKeyFile(t, t.TempDir(), "id_ed25519")
	vcs := &fakeVCS{
		repo:    true,
		top:     t.TempDir(),
		kv:      map[string]string{},
		remotes: map[string]string{"origin": "https://github.com/alice/repo.git"},
	}
	p := config.Profile{IdentityFile: key, GithubUser: "alice"}
	res, err := Use(vcs, "a", p, Options{})
	is.NoErr(err)
	is.Equal(res.RemoteAction, "updated")
	is.Equal(vcs.remotes["origin"], "git@github.com:alice/repo.git")
}

// Use on an incompatible remote (different host family) leaves it alone.
func TestUseIncompatibleRemoteUntouched(t *testing.T) {
	is := is.New(t)
	key := writeKeyFile(t, t.TempDir(), "id_ed25519")
	vcs := &fakeVCS{
		repo:    true,
		top:     t.TempDir(),
		kv:      map[string]string{},
		remotes: map[string]string{"origin": "git@gitlab.com:alice/repo.git"},
	}
	p := config.Profile{IdentityFile: key, GithubUser: "alice"}
	res, err := Use(vcs, "a", p, Options{RemoteHost: "github.com"})
	is.NoErr(err)
	is.Equal(res.RemoteAction, "unchanged")
	is.Equal(vcs.remotes["origin"], "git@gitlab.com:alice/repo.git")
}

// Unuse outside a repo errors; inside clears both markers including legacy.
func TestUnusePaths(t *testing.T) {
	is := is.New(t)

	err := Unuse(&fakeVCS{repo: false})
	is.True(err != nil)

	vcs := &fakeVCS{
		repo: true,
		kv: map[string]string{
			ProfileKey:        "a",
			SSHCommand:        "ssh -i x",
			"git-ssh.profile": "legacy",
			"unrelated.key":   "keep",
		},
		remotes: map[string]string{"origin": "git@github.com:a/b.git"},
	}
	is.NoErr(Unuse(vcs))
	_, hasProfile := vcs.kv[ProfileKey]
	is.True(!hasProfile)
	_, hasSSH := vcs.kv[SSHCommand]
	is.True(!hasSSH)
	_, hasLegacy := vcs.kv["git-ssh.profile"]
	is.True(!hasLegacy)
	is.Equal(vcs.kv["unrelated.key"], "keep")
	// Remotes untouched.
	is.Equal(vcs.remotes["origin"], "git@github.com:a/b.git")
}

// Current returns "" for repo without marker and errors outside repo.
func TestCurrentDeep(t *testing.T) {
	is := is.New(t)

	name, err := Current(&fakeVCS{repo: false})
	is.True(err != nil)
	is.Equal(name, "")

	name, err = Current(&fakeVCS{repo: true, kv: map[string]string{}})
	is.NoErr(err)
	is.Equal(name, "")

	name, err = Current(&fakeVCS{repo: true, kv: map[string]string{ProfileKey: "  "}})
	is.NoErr(err)
	is.Equal(name, "")
}
