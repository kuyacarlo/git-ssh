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

// With PATH pointed at an empty dir, LookPath fails for ssh/ssh-keygen/git —
// doctor must report tool:* failures.
func TestRunMissingTools(t *testing.T) {
	is := is.New(t)
	home := withTestHome(t)

	emptyBin := t.TempDir()
	t.Setenv("PATH", emptyBin)

	// Still need profiles to get past the early return.
	key := writeKey(t, t.TempDir())
	cfg := config.New()
	is.NoErr(cfg.Store("a", config.Profile{IdentityFile: key}))

	report := Run(cfg, nil)
	is.True(report.Failed())
	m := findingsByName(report)
	for _, tool := range []string{"ssh", "ssh-keygen", "git"} {
		f, ok := m["tool:"+tool]
		is.True(ok)
		is.Equal(f.Level, Fail)
	}
	_ = home
}

// Host * conflict detection: IdentityFile inside `Host *` warns; a `Match`
// block resets the catch-all context; non-* Host patterns don't trigger.
func TestRunSSHConfigConflictVariants(t *testing.T) {
	is := is.New(t)
	home := withTestHome(t)

	sshDir := filepath.Join(home, ".ssh")
	is.NoErr(os.MkdirAll(filepath.Join(sshDir, "git-ssh.d"), 0o700))

	key := writeKey(t, t.TempDir())
	cfg := config.New()
	is.NoErr(cfg.Store("a", config.Profile{IdentityFile: key}))
	is.NoErr(os.WriteFile(include.FragmentPath("a"), []byte("# f\n"), 0o600))

	writeSSHConfig := func(body string) {
		t.Helper()
		is.NoErr(os.WriteFile(filepath.Join(sshDir, "config"), []byte(body), 0o600))
	}

	// IdentityFile inside Host * -> warn.
	writeSSHConfig("Include " + filepath.Join(sshDir, "git-ssh.d") + "/*.conf\n" +
		"Host *\n  IdentityFile ~/.ssh/default\n")
	report := Run(cfg, nil)
	m := findingsByName(report)
	is.Equal(m["ssh-config"].Level, Warn)
	is.True(strings.Contains(m["ssh-config"].Detail, "Host *"))

	// Match block after Host * resets context -> IdentityFile under Match
	// doesn't count as catch-all conflict.
	writeSSHConfig("Include " + filepath.Join(sshDir, "git-ssh.d") + "/*.conf\n" +
		"Host *\nMatch host bastion\n  IdentityFile ~/.ssh/x\n")
	report = Run(cfg, nil)
	m = findingsByName(report)
	// ssh-config may still warn for `Host *` line itself (the conflict list
	// includes the Host * line); check it's not the IdentityFile one.
	if f, ok := m["ssh-config"]; ok && f.Level == Warn {
		is.True(!strings.Contains(f.Detail, "IdentityFile inside"))
	}

	// Host with specific pattern (not *) -> no conflict warn.
	writeSSHConfig("Include " + filepath.Join(sshDir, "git-ssh.d") + "/*.conf\n" +
		"Host bastion\n  IdentityFile ~/.ssh/x\n")
	report = Run(cfg, nil)
	m = findingsByName(report)
	is.Equal(m["ssh-config"].Level, OK)
}

// Multiple Host patterns on one line: any `*` triggers catch-all.
func TestRunSSHConfigMultiPatternHost(t *testing.T) {
	is := is.New(t)
	home := withTestHome(t)

	sshDir := filepath.Join(home, ".ssh")
	is.NoErr(os.MkdirAll(filepath.Join(sshDir, "git-ssh.d"), 0o700))

	key := writeKey(t, t.TempDir())
	cfg := config.New()
	is.NoErr(cfg.Store("a", config.Profile{IdentityFile: key}))
	is.NoErr(os.WriteFile(include.FragmentPath("a"), []byte("# f\n"), 0o600))

	is.NoErr(os.WriteFile(filepath.Join(sshDir, "config"), []byte(
		"Include "+filepath.Join(sshDir, "git-ssh.d")+"/*.conf\n"+
			"Host bastion *\n  IdentitiesOnly yes\n"), 0o600))

	report := Run(cfg, nil)
	m := findingsByName(report)
	is.Equal(m["ssh-config"].Level, Warn)
	is.True(strings.Contains(m["ssh-config"].Detail, "Host *"))
}

// Alias collision is case-insensitive: profiles "A" and "a" can't both exist
// (map keys), but "Work" and "work " trim... actually Store trims names so
// test two profiles whose computed aliases differ only by case.
func TestRunAliasCollisionCaseInsensitive(t *testing.T) {
	is := is.New(t)
	setupHealthyHome(t)

	key := writeKey(t, t.TempDir())
	cfg := config.New()
	// Two profiles, explicit aliases differing only in case.
	is.NoErr(cfg.Store("one", config.Profile{IdentityFile: key, HostAlias: "Git-SSH.One"}))
	is.NoErr(cfg.Store("two", config.Profile{IdentityFile: key, HostAlias: "git-ssh.one"}))
	is.NoErr(os.WriteFile(include.FragmentPath("one"), []byte("# f\n"), 0o600))
	is.NoErr(os.WriteFile(include.FragmentPath("two"), []byte("# f\n"), 0o600))

	report := Run(cfg, nil)
	m := findingsByName(report)
	f, ok := m["alias:git-ssh.one"]
	if !ok {
		// Finding name uses the alias as passed (first profile's casing).
		for name, f2 := range m {
			if strings.HasPrefix(name, "alias:") {
				f = f2
				ok = true
			}
		}
	}
	is.True(ok)
	is.Equal(f.Level, Warn)
}

// sshIdentityPath handles quoting variants in core.sshCommand.
func TestSSHIdentityPathVariants(t *testing.T) {
	cases := []struct {
		cmd  string
		want string
	}{
		{`ssh -i /plain/key -o IdentitiesOnly=yes`, "/plain/key"},
		{`ssh -i "/path with space/key" -o X`, "/path with space/key"},
		{`ssh -o Foo=bar -i /k`, "/k"},
		{`ssh -i`, ""},                    // missing arg
		{`ssh -o IdentitiesOnly=yes`, ""}, // no -i
		{"", ""},
		{`ssh -i '/single/quoted' -o X`, "'/single/quoted'"}, // single quotes not handled -> keeps quotes
		{`ssh -i "unclosed -o X`, `unclosed -o X`},           // unterminated quote swallows rest of line
	}
	for _, c := range cases {
		got := sshIdentityPath(c.cmd)
		if got != c.want {
			t.Fatalf("sshIdentityPath(%q) = %q, want %q", c.cmd, got, c.want)
		}
	}
}

// splitSSHArgs handles tabs and consecutive spaces.
func TestSplitSSHArgsDeep(t *testing.T) {
	is := is.New(t)
	is.Equal(splitSSHArgs(""), []string(nil))
	is.Equal(splitSSHArgs("  a  b  "), []string{"a", "b"})
	is.Equal(splitSSHArgs("a\tb"), []string{"a", "b"})
	is.Equal(splitSSHArgs(`"a b" c`), []string{"a b", "c"})
	is.Equal(splitSSHArgs(`unclosed "quote`), []string{"unclosed", "quote"}) // quote never closed -> chars accumulate? verify
}

// checkFragments: multiple stale fragments are sorted in the warning.
func TestRunStaleFragmentsSorted(t *testing.T) {
	is := is.New(t)
	home := withTestHome(t)

	sshDir := filepath.Join(home, ".ssh")
	fragDir := filepath.Join(sshDir, "git-ssh.d")
	is.NoErr(os.MkdirAll(fragDir, 0o700))
	is.NoErr(os.WriteFile(filepath.Join(sshDir, "config"),
		[]byte("Include "+fragDir+"/*.conf\n"), 0o600))

	key := writeKey(t, t.TempDir())
	cfg := config.New()
	is.NoErr(cfg.Store("a", config.Profile{IdentityFile: key}))
	is.NoErr(os.WriteFile(filepath.Join(fragDir, "a.conf"), []byte("# f\n"), 0o600))
	// Stale fragments out of alphabetical order on disk.
	is.NoErr(os.WriteFile(filepath.Join(fragDir, "zeta.conf"), []byte("# s\n"), 0o600))
	is.NoErr(os.WriteFile(filepath.Join(fragDir, "alpha.conf"), []byte("# s\n"), 0o600))
	is.NoErr(os.WriteFile(filepath.Join(fragDir, "not-a-conf.txt"), []byte("x"), 0o600))

	report := Run(cfg, nil)
	m := findingsByName(report)
	f, ok := m["fragments"]
	is.True(ok)
	is.Equal(f.Level, Warn)
	is.True(strings.Contains(f.Detail, "alpha.conf, zeta.conf"))
	is.True(!strings.Contains(f.Detail, "not-a-conf.txt"))
}

// checkRepo: repo applied to a profile missing from config -> fail.
func TestRunRepoProfileDeleted(t *testing.T) {
	is := is.New(t)
	setupHealthyHome(t)

	key := writeKey(t, t.TempDir())
	cfg := config.New()
	is.NoErr(cfg.Store("other", config.Profile{IdentityFile: key}))

	vcs := &fakeVCS{
		repo:    true,
		top:     t.TempDir(),
		kv:      map[string]string{apply.ProfileKey: "deleted-profile"},
		remotes: map[string]string{},
	}
	report := Run(cfg, vcs)
	is.True(report.Failed())
	m := findingsByName(report)
	is.Equal(m["repo"].Level, Fail)
	is.True(strings.Contains(m["repo"].Detail, "deleted-profile"))
}

// checkRepo: sshCommand present but unparseable (no -i) -> no repo-ssh-command
// finding at all (sshIdentityPath returns "").
func TestRunRepoSSHCommandNoIdentityFlag(t *testing.T) {
	is := is.New(t)
	setupHealthyHome(t)

	key := writeKey(t, t.TempDir())
	cfg := config.New()
	profile := config.Profile{IdentityFile: key, GithubUser: "a"}
	is.NoErr(cfg.Store("a", profile))
	is.NoErr(os.WriteFile(include.FragmentPath("a"), []byte("# f\n"), 0o600))

	vcs := &fakeVCS{
		repo: true,
		top:  t.TempDir(),
		kv: map[string]string{
			apply.ProfileKey: "a",
			apply.SSHCommand: "ssh -o Foo=bar",
		},
		remotes: map[string]string{},
	}
	report := Run(cfg, vcs)
	m := findingsByName(report)
	_, has := m["repo-ssh-command"]
	is.True(!has)
}

// Empty config vs nil config both fail fast with the profiles finding.
func TestRunNilConfig(t *testing.T) {
	is := is.New(t)
	report := Run(nil, nil)
	is.True(report.Failed())
	is.Equal(len(report.Findings), 1)
	is.Equal(report.Findings[0].Name, "profiles")
}
