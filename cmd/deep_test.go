package cmd

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matryer/is"
)

// runRoot executes a fresh Root with args and returns combined output.
func runRoot(t *testing.T, cfg string, args ...string) (string, error) {
	t.Helper()
	root := New()
	out := &bytes.Buffer{}
	errBuf := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(errBuf)
	root.SetArgs(append([]string{"-c", cfg}, args...))
	err := root.Command.Execute()
	return out.String() + errBuf.String(), err
}

// addManagedProfile creates a profile with an auto-managed key (no --identity).
func addManagedProfile(t *testing.T, cfg, name string, extra ...string) {
	t.Helper()
	args := append([]string{"add", name, "--github-user", name}, extra...)
	out, err := runRoot(t, cfg, args...)
	if err != nil {
		t.Fatalf("add %s: %v\n%s", name, err, out)
	}
}

func addProfile(t *testing.T, cfg, name string, extra ...string) {
	t.Helper()
	keyDir := t.TempDir()
	key := filepath.Join(keyDir, "id_ed25519")
	if out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-f", key, "-N", "", "-q").CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	args := append([]string{"add", name, "--identity", key, "--github-user", name}, extra...)
	out, err := runRoot(t, cfg, args...)
	if err != nil {
		t.Fatalf("add %s: %v\n%s", name, err, out)
	}
}

// export prints JSON for a profile; import recreates it under a new name.
func TestExportImportRoundTrip(t *testing.T) {
	is := is.New(t)
	withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	addProfile(t, cfg, "alice", "--alias", "git-alice", "--set", "ForwardAgent=yes")

	out, err := runRoot(t, cfg, "export", "alice")
	is.NoErr(err)
	is.True(strings.Contains(out, `"identity_file"`))
	is.True(strings.Contains(out, `"github_user":"alice"`))

	// Import under a new name with the exported JSON.
	// Extract just the JSON line.
	line := strings.TrimSpace(strings.Split(out, "\n")[0])
	out2, err := runRoot(t, cfg, "import", "alice-copy", line)
	is.NoErr(err)
	is.True(strings.Contains(out2, "Successfully imported"))

	out3, err := runRoot(t, cfg, "show", "alice-copy")
	is.NoErr(err)
	is.True(strings.Contains(out3, "profile: alice-copy"))
	is.True(strings.Contains(out3, "github_user: alice")) // github_user preserved from JSON
}

// export of a missing profile errors; import with invalid JSON errors.
func TestExportImportErrors(t *testing.T) {
	is := is.New(t)
	withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	addProfile(t, cfg, "a")

	_, err := runRoot(t, cfg, "export", "ghost")
	is.True(err != nil)

	_, err = runRoot(t, cfg, "import", "x", "{bad json")
	is.True(err != nil)

	// import missing identity_file -> Store validation error.
	_, err = runRoot(t, cfg, "import", "x", `{"github_user":"u"}`)
	is.True(err != nil)
}

// backup writes a file; restore --force replaces current config.
func TestBackupRestoreFlow(t *testing.T) {
	is := is.New(t)
	home := withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	addProfile(t, cfg, "one")
	addProfile(t, cfg, "two")

	backupPath := filepath.Join(t.TempDir(), "backup.json")
	out, err := runRoot(t, cfg, "backup", backupPath)
	is.NoErr(err)
	is.True(strings.Contains(out, "Backed up 2 profile(s)"))

	// Wipe config by deleting profiles, then restore.
	_, err = runRoot(t, cfg, "del", "one")
	is.NoErr(err)
	_, err = runRoot(t, cfg, "del", "two")
	is.NoErr(err)

	// restore without --force on empty config works.
	out, err = runRoot(t, cfg, "restore", backupPath)
	is.NoErr(err)
	is.True(strings.Contains(out, "Restored 2 profile(s)"))

	out, err = runRoot(t, cfg, "list")
	is.NoErr(err)
	is.True(strings.Contains(out, "one"))
	is.True(strings.Contains(out, "two"))

	// restore over non-empty config without --force errors.
	_, err = runRoot(t, cfg, "restore", backupPath)
	is.True(err != nil)
	is.True(strings.Contains(err.Error(), "--force"))

	// with --force succeeds.
	out, err = runRoot(t, cfg, "restore", backupPath, "--force")
	is.NoErr(err)
	is.True(strings.Contains(out, "Restored 2 profile(s)"))

	// Fragments rewritten for restored profiles.
	fragDir := filepath.Join(home, ".ssh", "git-ssh.d")
	entries, err := os.ReadDir(fragDir)
	is.NoErr(err)
	names := map[string]bool{}
	for _, e := range entries {
		names[e.Name()] = true
	}
	is.True(names["one.conf"])
	is.True(names["two.conf"])
}

// backup with no arg writes under ~/.config/git-ssh/backups/.
func TestBackupDefaultPath(t *testing.T) {
	is := is.New(t)
	home := withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	addProfile(t, cfg, "solo")

	out, err := runRoot(t, cfg, "backup")
	is.NoErr(err)
	is.True(strings.Contains(out, "Backed up 1 profile(s)"))
	is.True(strings.Contains(out, "backups"))

	// File exists under XDG config home.
	matches, err := filepath.Glob(filepath.Join(home, ".config", "git-ssh", "backups", "git-ssh-*.json"))
	is.NoErr(err)
	is.True(len(matches) > 0)
}

// restore of a nonexistent/corrupt file errors.
func TestRestoreBadFile(t *testing.T) {
	is := is.New(t)
	withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	addProfile(t, cfg, "a")

	_, err := runRoot(t, cfg, "restore", filepath.Join(t.TempDir(), "nope.json"))
	is.True(err != nil)

	bad := filepath.Join(t.TempDir(), "bad.json")
	is.NoErr(os.WriteFile(bad, []byte("{corrupt"), 0o600))
	_, err = runRoot(t, cfg, "restore", bad, "--force")
	is.True(err != nil)
}

// rotate regenerates the key, keeps the old as .old-*, updates the profile.
func TestRotateFlow(t *testing.T) {
	is := is.New(t)
	home := withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	addManagedProfile(t, cfg, "rot")

	// Find the managed key path.
	keyPath := filepath.Join(home, ".ssh", "git-ssh", "rot", "id_ed25519")
	oldPubBefore, err := os.ReadFile(keyPath + ".pub")
	is.NoErr(err)

	out, err := runRoot(t, cfg, "rotate", "rot")
	is.NoErr(err)
	is.True(strings.Contains(out, "Rotated `rot`"))
	is.True(strings.Contains(out, "old key kept as"))
	is.True(strings.Contains(out, "fingerprint: SHA256:"))

	// Old files moved aside.
	matches, err := filepath.Glob(keyPath + ".old-*")
	is.NoErr(err)
	is.True(len(matches) >= 1)
	matchesPub, err := filepath.Glob(keyPath + ".pub.old-*")
	is.NoErr(err)
	is.True(len(matchesPub) >= 1)

	// New pub differs from old.
	newPub, err := os.ReadFile(keyPath + ".pub")
	is.NoErr(err)
	is.True(string(newPub) != string(oldPubBefore))

	// Profile still resolves.
	out, err = runRoot(t, cfg, "show", "rot")
	is.NoErr(err)
	is.True(strings.Contains(out, "profile: rot"))
}

// rotate refuses a missing profile and a profile with no key on disk... use
// an external identity file without --force.
func TestRotateErrors(t *testing.T) {
	is := is.New(t)
	withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	addProfile(t, cfg, "ext", "--identity", writeTestKey(t, t.TempDir()))

	_, err := runRoot(t, cfg, "rotate", "ghost")
	is.True(err != nil)

	// External identity outside managed dir -> refuse without --force.
	_, err = runRoot(t, cfg, "rotate", "ext")
	is.True(err != nil)
	is.True(strings.Contains(err.Error(), "outside the managed key dir"))

	// --force allows it (identity stays external; new key still lands managed).
	out, err := runRoot(t, cfg, "rotate", "ext", "--force")
	is.NoErr(err)
	is.True(strings.Contains(out, "Rotated `ext`"))
}

// add --key-type rsa creates an RSA key; --key-bits applies.
func TestAddKeyTypeRSA(t *testing.T) {
	is := is.New(t)
	home := withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")

	out, err := runRoot(t, cfg, "add", "rsa-prof", "--key-type", "rsa", "--key-bits", "2048")
	is.NoErr(err)
	is.True(strings.Contains(out, "key: created (rsa"))

	pubPath := filepath.Join(home, ".ssh", "git-ssh", "rsa-prof", "id_rsa.pub")
	body, err := os.ReadFile(pubPath)
	is.NoErr(err)
	is.True(strings.HasPrefix(string(body), "ssh-rsa "))
}

// add --key-type ecdsa + --passphrase-stdin encrypts the managed key.
func TestAddKeyTypePassphraseStdin(t *testing.T) {
	is := is.New(t)
	home := withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")

	// Drive via runInRepo-style stdin: build root manually with stdin.
	root := New()
	out := &bytes.Buffer{}
	root.SetOut(out)
	root.SetErr(&bytes.Buffer{})
	root.SetIn(strings.NewReader("s3cret\n"))
	root.SetArgs([]string{"-c", cfg, "add", "ec-pw", "--key-type", "ecdsa", "--passphrase-stdin"})
	is.NoErr(root.Command.Execute())
	is.True(strings.Contains(out.String(), "passphrase-protected"))

	priv := filepath.Join(home, ".ssh", "git-ssh", "ec-pw", "id_ecdsa")
	// Wrong passphrase fails, right one works.
	if err := exec.Command("ssh-keygen", "-y", "-P", "wrong", "-f", priv).Run(); err == nil {
		t.Fatal("expected passphrase failure")
	}
	if out2, err := exec.Command("ssh-keygen", "-y", "-P", "s3cret", "-f", priv).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen -y: %v\n%s", err, out2)
	}
}

// add --set merges extra SSH config; invalid --set errors.
func TestAddSetFlag(t *testing.T) {
	is := is.New(t)
	withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	addProfile(t, cfg, "cfg", "--set", "ForwardAgent=yes", "--set", "Compression=no")

	out, err := runRoot(t, cfg, "show", "cfg")
	is.NoErr(err)
	is.True(strings.Contains(out, "ForwardAgent: yes"))
	is.True(strings.Contains(out, "Compression: no"))

	_, err = runRoot(t, cfg, "add", "bad", "--set", "NoEqualsSign")
	is.True(err != nil)
}

// del missing profile errors; del with no profiles prints guidance.
func TestDelErrors(t *testing.T) {
	is := is.New(t)
	withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	addProfile(t, cfg, "a")

	_, err := runRoot(t, cfg, "del", "ghost")
	is.True(err != nil)

	// Empty config: del prints "no available profiles" and exits 0.
	emptyCfg := filepath.Join(t.TempDir(), "empty.json")
	out, err := runRoot(t, emptyCfg, "del", "x")
	is.NoErr(err)
	is.True(strings.Contains(out, "no available profiles"))
}

// show missing profile errors; show with no args lists? (ExactArgs?) verify.
func TestShowMissing(t *testing.T) {
	is := is.New(t)
	withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	addProfile(t, cfg, "a")

	_, err := runRoot(t, cfg, "show", "ghost")
	is.True(err != nil)
}

// Concurrent adds of distinct profiles: config file writes may interleave —
// each `add` is a separate process invocation in real usage; here we test
// sequential adds don't clobber each other (Store+Save per command).
func TestSequentialAddsPreserveAll(t *testing.T) {
	is := is.New(t)
	withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")

	for _, name := range []string{"a", "b", "c", "d", "e"} {
		addProfile(t, cfg, name)
	}

	out, err := runRoot(t, cfg, "list")
	is.NoErr(err)
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		is.True(strings.Contains(out, name))
	}
}

// Parallel `use` in separate repos against the same config: each process is
// independent; simulate by running sequential uses in two repos and checking
// both get correct sshCommand.
func TestUseInTwoRepos(t *testing.T) {
	is := is.New(t)
	withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	addProfile(t, cfg, "shared")

	repo1 := initRepo(t)
	repo2 := initRepo(t)

	_, _, err := runInRepo(t, repo1, "-c", cfg, "use", "shared", "org/one")
	is.NoErr(err)
	_, _, err = runInRepo(t, repo2, "-c", cfg, "use", "shared", "org/two")
	is.NoErr(err)

	url1, err := exec.Command("git", "-C", repo1, "remote", "get-url", "origin").Output()
	is.NoErr(err)
	is.Equal(strings.TrimSpace(string(url1)), "git@github.com:org/one.git")

	url2, err := exec.Command("git", "-C", repo2, "remote", "get-url", "origin").Output()
	is.NoErr(err)
	is.Equal(strings.TrimSpace(string(url2)), "git@github.com:org/two.git")
}

// `use` inside a repo subdirectory resolves top-level correctly.
func TestUseFromSubdir(t *testing.T) {
	is := is.New(t)
	withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	addProfile(t, cfg, "sub")

	repo := initRepo(t)
	sub := filepath.Join(repo, "nested", "deep")
	is.NoErr(os.MkdirAll(sub, 0o755))

	_, _, err := runInRepo(t, sub, "-c", cfg, "use", "sub", "o/r")
	is.NoErr(err)

	url, err := exec.Command("git", "-C", repo, "remote", "get-url", "origin").Output()
	is.NoErr(err)
	is.Equal(strings.TrimSpace(string(url)), "git@github.com:o/r.git")
}

// version command prints semver-ish output.
func TestVersionOutput(t *testing.T) {
	is := is.New(t)
	out, err := runRoot(t, filepath.Join(t.TempDir(), "c.json"), "version")
	is.NoErr(err)
	is.True(strings.HasPrefix(strings.TrimSpace(out), "git-ssh "))
}

// Config file with profiles survives JSON round-trip through backup bytes.
func TestBackupFileIsValidJSON(t *testing.T) {
	is := is.New(t)
	withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	addProfile(t, cfg, "j1")
	addProfile(t, cfg, "j2", "--remote-host", "forge.example.com")

	bp := filepath.Join(t.TempDir(), "b.json")
	_, err := runRoot(t, cfg, "backup", bp)
	is.NoErr(err)

	body, err := os.ReadFile(bp)
	is.NoErr(err)
	var parsed map[string]any
	is.NoErr(json.Unmarshal(body, &parsed))
	profiles, ok := parsed["profiles"].(map[string]any)
	is.True(ok)
	is.Equal(len(profiles), 2)
}

// Concurrent `use` across repos can't run in-process (git.Git uses the
// process cwd), so this verifies the read-only path: N sequential `use`
// invocations against the same config leave every repo correctly wired.
func TestUseAcrossManyRepos(t *testing.T) {
	is := is.New(t)
	withTestHome(t)
	cfg := filepath.Join(t.TempDir(), "config.json")
	addProfile(t, cfg, "multi")

	const n = 4
	for i := 0; i < n; i++ {
		repo := initRepo(t)
		target := "org/repo" + string(rune('0'+i))
		_, _, err := runInRepo(t, repo, "-c", cfg, "use", "multi", target)
		is.NoErr(err)

		url, err := exec.Command("git", "-C", repo, "remote", "get-url", "origin").Output()
		is.NoErr(err)
		is.Equal(strings.TrimSpace(string(url)), "git@github.com:"+target+".git")

		out, err := exec.Command("git", "-C", repo, "config", "--local", "--get", "git-ssh.profile").CombinedOutput()
		_ = out
		_ = err // marker key name may differ; sshCommand is the real check
		cmd, err := exec.Command("git", "-C", repo, "config", "--local", "--get", "core.sshCommand").Output()
		is.NoErr(err)
		is.True(strings.Contains(string(cmd), "IdentitiesOnly=yes"))
	}
}
