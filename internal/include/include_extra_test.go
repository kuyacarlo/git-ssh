package include

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adrg/xdg"
	"github.com/kuyacarlo/ssh-profile/internal/config"
	"github.com/matryer/is"
)

func TestHasIncludeLineVariants(t *testing.T) {
	is := is.New(t)

	// Case-insensitive directive, extra whitespace, glob inside a longer path.
	is.True(HasIncludeLine("include /home/u/.ssh/git-ssh.d/*.conf\n"))
	is.True(HasIncludeLine("  Include\t/home/u/.ssh/git-ssh.d/*.conf  \n"))
	is.True(HasIncludeLine("Host x\n  Include /a/git-ssh.d/*.conf\n"))
	is.True(!HasIncludeLine(""))
	is.True(!HasIncludeLine("# Include /a/git-ssh.d/*.conf\n"))
	is.True(!HasIncludeLine("IncludeOnly /a/git-ssh.d/*.conf\n"))
	is.True(!HasIncludeLine("Include /a/other.d/*.conf\n"))
}

func TestEnsureIncludeLineIdempotent(t *testing.T) {
	is := is.New(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	xdg.Reload()

	sshDir := filepath.Join(home, ".ssh")
	is.NoErr(os.MkdirAll(sshDir, 0o700))
	sshConfig := filepath.Join(sshDir, "config")
	is.NoErr(os.WriteFile(sshConfig, []byte("Host bastion\n"), 0o600))

	is.NoErr(EnsureIncludeLine())
	first, err := os.ReadFile(sshConfig)
	is.NoErr(err)
	is.True(strings.Contains(string(first), "git-ssh.d/*.conf"))
	is.True(strings.Contains(string(first), includeMarker))

	// Second call must not duplicate the line.
	is.NoErr(EnsureIncludeLine())
	second, err := os.ReadFile(sshConfig)
	is.NoErr(err)
	is.Equal(string(second), string(first))
}

func TestEnsureIncludeLineCreatesConfig(t *testing.T) {
	is := is.New(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	xdg.Reload()

	// No ~/.ssh at all — EnsureIncludeLine must create dirs + file.
	is.NoErr(EnsureIncludeLine())
	body, err := os.ReadFile(filepath.Join(home, ".ssh", "config"))
	is.NoErr(err)
	is.True(HasIncludeLine(string(body)))
}

func TestFragmentNameSanitizes(t *testing.T) {
	is := is.New(t)
	is.Equal(FragmentName("team/alice"), "team-alice")
	is.Equal(FragmentName("a b"), "a-b")
	is.Equal(FragmentName(".."), ".")
	is.Equal(FragmentName("  spaced  "), "spaced")
}

func TestFragmentPathMissingHome(t *testing.T) {
	is := is.New(t)
	orig := xdg.Home
	xdg.Home = ""
	t.Cleanup(func() { xdg.Home = orig })

	is.Equal(FragmentPath("x"), "")
}

func TestHostAliasForRules(t *testing.T) {
	is := is.New(t)

	// Default alias derives from the sanitized fragment name.
	is.Equal(HostAliasFor("team/alice", config.Profile{}, "github.com"), "git-ssh.team-alice")

	// Explicit alias wins.
	is.Equal(HostAliasFor("x", config.Profile{HostAlias: "myhost"}, "github.com"), "myhost")

	// Alias equal (case-insensitive) to remote host -> no Host block.
	is.Equal(HostAliasFor("x", config.Profile{HostAlias: "GitHub.com"}, "github.com"), "")
	is.Equal(HostAliasFor("x", config.Profile{HostAlias: "github.com"}, "github.com"), "")
}

func TestWriteProfileRemoteHostOverride(t *testing.T) {
	is := is.New(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	xdg.Reload()

	err := WriteProfile("forge", config.Profile{
		IdentityFile: filepath.Join(home, "key"),
		RemoteHost:   "forge.example.com",
	})
	is.NoErr(err)

	frag, err := os.ReadFile(filepath.Join(home, ".ssh", "git-ssh.d", "forge.conf"))
	is.NoErr(err)
	text := string(frag)
	is.True(strings.Contains(text, "HostName forge.example.com"))
	is.True(strings.Contains(text, "git@forge.example.com") || strings.Contains(text, "forge.example.com"))
}

func TestRemoveProfileMissingIsOK(t *testing.T) {
	is := is.New(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	xdg.Reload()

	is.NoErr(os.MkdirAll(filepath.Join(home, ".ssh"), 0o700))
	// Removing a fragment that never existed must not error.
	is.NoErr(RemoveProfile("ghost"))
}
