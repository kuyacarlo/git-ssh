package include

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/adrg/xdg"
	"github.com/kuyacarlo/ssh-profile/internal/config"
	"github.com/matryer/is"
)

// hasInclude is the parser behind HasIncludeLine; hammer it with directive
// forms real ssh_config files contain.
func TestHasIncludeParserEdgeCases(t *testing.T) {
	is := is.New(t)

	cases := []struct {
		name string
		body string
		want bool
	}{
		{"bare include", "Include ~/.ssh/git-ssh.d/*.conf\n", true},
		{"uppercase INCLUDE", "INCLUDE /x/git-ssh.d/*.conf\n", true},
		{"mixed case IncLuDe", "IncLuDe /x/git-ssh.d/*.conf\n", true},
		{"tab separated", "Include\t/x/git-ssh.d/*.conf\n", true},
		{"leading whitespace", "   Include /x/git-ssh.d/*.conf\n", true},
		{"commented out", "# Include /x/git-ssh.d/*.conf\n", false},
		{"indented comment", "    # Include /x/git-ssh.d/*.conf\n", false},
		{"comment after directive", "Include /x/git-ssh.d/*.conf # managed\n", true},
		{"uppercase glob", "Include /x/git-ssh.d/*.CONF\n", false}, // Contains is case-sensitive
		{"similar dir", "Include /x/git-ssh.d2/*.conf\n", false},
		{"substring dir", "Include /x/git-ssh.d/*.conf.extra\n", true}, // Contains() substring match
		{"includeonly not include", "IncludeOnly /x/git-ssh.d/*.conf\n", false},
		{"host line mention", "Host git-ssh.d/*.conf\n", false},
		{"match block mention", "Match host git-ssh.d/*.conf\n", false},
		{"quoted path still matches", `Include "/x/git-ssh.d/*.conf"` + "\n", true}, // fields[1] retains quotes but still contains glob
		{"empty", "", false},
		{"only comments", "# nothing\n# here\n", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := hasInclude(c.body, includeGlob)
			is := is.New(t)
			is.Equal(got, c.want)
		})
	}
}

// WriteProfile must skip reserved SSH keywords in profile.Config but keep
// everything else, and must not emit a Host block when the alias equals the
// remote host.
func TestWriteProfileConfigFiltering(t *testing.T) {
	is := is.New(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	xdg.Reload()

	err := WriteProfile("p1", config.Profile{
		IdentityFile: filepath.Join(home, "key"),
		RemoteHost:   "git.example.com",
		HostAlias:    "git-p1", // distinct from remote host -> Host block emitted
		Config: map[string]string{
			"hostname":       "evil.example.com", // case-insensitive skip
			"USER":           "root",             // case-insensitive skip
			"identityfile":   "/other/key",       // case-insensitive skip
			"IdentitiesOnly": "no",               // case-insensitive skip
			"ForwardAgent":   "yes",
			"  ":             "ignored-empty-key",
			"EmptyValue":     "  ",
			"Compression":    "yes",
			"IdentityAgent":  "~/tmp.sock",
			"HostName ":      "trailing-space-key",
		},
	})
	is.NoErr(err)

	frag, err := os.ReadFile(filepath.Join(home, ".ssh", "git-ssh.d", "p1.conf"))
	is.NoErr(err)
	text := string(frag)

	// Host block present with the alias.
	is.True(strings.Contains(text, "Host git-p1"))
	is.True(strings.Contains(text, "HostName git.example.com"))
	// Reserved keys filtered regardless of case.
	is.True(!strings.Contains(text, "evil.example.com"))
	is.True(!strings.Contains(text, "User root"))
	is.True(!strings.Contains(text, "/other/key"))
	is.True(!strings.Contains(text, "IdentitiesOnly no"))
	// Non-reserved keys present.
	is.True(strings.Contains(text, "ForwardAgent yes"))
	is.True(strings.Contains(text, "Compression yes"))
	// Empty key/value pairs skipped.
	is.True(!strings.Contains(text, "ignored-empty-key"))
	is.True(!strings.Contains(text, "EmptyValue"))
}

// Profile.Config entries are emitted inside the Host block only; when there
// is no Host block (alias == remote host) extra config is dropped entirely —
// document that.
func TestWriteProfileConfigWithoutHostBlock(t *testing.T) {
	is := is.New(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	xdg.Reload()

	err := WriteProfile("p2", config.Profile{
		IdentityFile: filepath.Join(home, "key"),
		// No remote host -> github.com default; alias github.com -> no Host block.
		HostAlias: "github.com",
		Config:    map[string]string{"ForwardAgent": "yes"},
	})
	is.NoErr(err)

	frag, err := os.ReadFile(filepath.Join(home, ".ssh", "git-ssh.d", "p2.conf"))
	is.NoErr(err)
	text := string(frag)
	is.True(!strings.Contains(text, "ForwardAgent"))
	is.True(!strings.Contains(text, "\nHost "))
}

// EnsureIncludeLine preserves an existing config body byte-for-byte apart
// from the appended block, including no trailing newline.
func TestEnsureIncludeLineNoTrailingNewline(t *testing.T) {
	is := is.New(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	xdg.Reload()

	sshDir := filepath.Join(home, ".ssh")
	is.NoErr(os.MkdirAll(sshDir, 0o700))
	sshConfig := filepath.Join(sshDir, "config")
	is.NoErr(os.WriteFile(sshConfig, []byte("Host bastion"), 0o600)) // no trailing \n

	is.NoErr(EnsureIncludeLine())
	body, err := os.ReadFile(sshConfig)
	is.NoErr(err)
	text := string(body)
	is.True(strings.HasPrefix(text, "Host bastion\n\n"))
	is.True(strings.HasSuffix(text, "*.conf\n"))
}

// EnsureIncludeLine does not duplicate when an equivalent Include already
// exists under a different absolute spelling that still contains the glob.
func TestEnsureIncludeLineExistingVariant(t *testing.T) {
	is := is.New(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	xdg.Reload()

	sshDir := filepath.Join(home, ".ssh")
	is.NoErr(os.MkdirAll(sshDir, 0o700))
	sshConfig := filepath.Join(sshDir, "config")
	existing := "Include /custom/git-ssh.d/*.conf\n"
	is.NoErr(os.WriteFile(sshConfig, []byte(existing), 0o600))

	is.NoErr(EnsureIncludeLine())
	body, err := os.ReadFile(sshConfig)
	is.NoErr(err)
	is.Equal(string(body), existing) // untouched
}

// FragmentName collisions: distinct profile names can map to the same
// fragment file — document the collision so `add` callers know.
func TestFragmentNameCollision(t *testing.T) {
	is := is.New(t)
	is.Equal(FragmentName("a/b"), FragmentName("a b"))
	is.Equal(FragmentName("a/b"), "a-b")
	is.Equal(FragmentName("a\\b"), "a-b") // backslash also sanitized
	is.Equal(FragmentName("a..b"), "a.b")
}

// Dir() and SSHConfigPath() honor HOME; ~ expansion inside identity paths is
// handled by file.ParseFilePath at WriteProfile time.
func TestDirAndSSHConfigPath(t *testing.T) {
	is := is.New(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	xdg.Reload()

	dir, err := Dir()
	is.NoErr(err)
	is.Equal(dir, filepath.Join(home, ".ssh", "git-ssh.d"))

	cfg, err := SSHConfigPath()
	is.NoErr(err)
	is.Equal(cfg, filepath.Join(home, ".ssh", "config"))
}

// Concurrent WriteProfile for distinct profiles: fragment files are
// independent, and with the include line already present EnsureIncludeLine
// is a read-only no-op — all fragments must land.
func TestWriteProfileConcurrent(t *testing.T) {
	is := is.New(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	xdg.Reload()

	// Pre-create include line so concurrent calls skip the shared config write.
	is.NoErr(EnsureIncludeLine())

	const n = 8
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := "par" + string(rune('a'+i))
			errs[i] = WriteProfile(name, config.Profile{
				IdentityFile: filepath.Join(home, "key"+string(rune('0'+i))),
			})
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		is.NoErr(err)
	}

	fragDir := filepath.Join(home, ".ssh", "git-ssh.d")
	for i := 0; i < n; i++ {
		name := "par" + string(rune('a'+i))
		_, err := os.Stat(filepath.Join(fragDir, name+".conf"))
		is.NoErr(err)
	}
}
