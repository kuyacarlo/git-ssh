package keys

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adrg/xdg"
	"github.com/matryer/is"
)

func withTestHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	xdg.Reload()
	return home
}

func TestProfileDirSanitizesName(t *testing.T) {
	is := is.New(t)
	withTestHome(t)

	dir, err := ProfileDir("team/alice two")
	is.NoErr(err)
	is.Equal(dir, filepath.Join(os.Getenv("HOME"), ".ssh", "git-ssh", "team-alice-two"))
}

func TestPrivateKeyPathAndPublicKeyPath(t *testing.T) {
	is := is.New(t)
	home := withTestHome(t)

	priv, err := PrivateKeyPath("bob")
	is.NoErr(err)
	is.Equal(priv, filepath.Join(home, ".ssh", "git-ssh", "bob", "id_ed25519"))

	pub, err := PublicKeyPath("bob")
	is.NoErr(err)
	is.Equal(pub, priv+".pub")
}

func TestBaseDirRequiresHome(t *testing.T) {
	is := is.New(t)
	orig := xdg.Home
	xdg.Home = ""
	t.Cleanup(func() { xdg.Home = orig })

	_, err := BaseDir()
	is.True(err != nil)
	is.True(strings.Contains(err.Error(), "home"))
}

func TestFingerprintFileRealKey(t *testing.T) {
	is := is.New(t)
	home := t.TempDir()

	priv := filepath.Join(home, "id_ed25519")
	if out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-f", priv, "-N", "", "-q").CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}

	fp, err := FingerprintFile(priv)
	is.NoErr(err)
	is.True(strings.HasPrefix(fp, "SHA256:"))

	pub := priv + ".pub"
	fpPub, err := FingerprintFile(pub)
	is.NoErr(err)
	is.Equal(fpPub, fp)
}

func TestFingerprintFileRejectsGarbage(t *testing.T) {
	is := is.New(t)
	home := t.TempDir()
	bad := filepath.Join(home, "note.txt")
	is.NoErr(os.WriteFile(bad, []byte("hello world"), 0o644))

	_, err := FingerprintFile(bad)
	is.True(err != nil)
}

func TestFingerprintProfilePrefersPublicKey(t *testing.T) {
	is := is.New(t)
	withTestHome(t)

	priv, created, err := EnsureEd25519("alice")
	is.NoErr(err)
	is.True(created)

	fp, err := Fingerprint("alice")
	is.NoErr(err)
	is.True(strings.HasPrefix(fp, "SHA256:"))
	is.True(strings.Contains(priv, "alice"))
}

func TestFingerprintProfileFallsBackToPrivateKey(t *testing.T) {
	is := is.New(t)
	withTestHome(t)

	priv, _, err := EnsureEd25519("bob")
	is.NoErr(err)
	// Remove the .pub so fingerprint must read the private key.
	is.NoErr(os.Remove(priv + ".pub"))

	fp, err := Fingerprint("bob")
	is.NoErr(err)
	is.True(strings.HasPrefix(fp, "SHA256:"))
}

func TestFingerprintProfileMissingReturnsEmpty(t *testing.T) {
	is := is.New(t)
	withTestHome(t)

	fp, err := Fingerprint("nobody")
	is.NoErr(err)
	is.Equal(fp, "")
}

func TestReadPublicKeyMissing(t *testing.T) {
	is := is.New(t)
	withTestHome(t)

	_, err := ReadPublicKey("ghost")
	is.True(err != nil)
}
