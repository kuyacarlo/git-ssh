package keys

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/adrg/xdg"
	"github.com/matryer/is"
)

func withHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	xdg.Reload()
	return home
}

// RSA with explicit bit sizes and ECDSA with explicit curves produce keys
// whose public halves advertise the right algorithm family.
func TestEnsureKeyBitsAndCurves(t *testing.T) {
	is := is.New(t)
	withHome(t)

	priv, created, err := EnsureKey("rsa4096", KeyTypeRSA, "", 4096)
	is.NoErr(err)
	is.True(created)
	is.True(strings.HasSuffix(priv, filepath.Join(".ssh", "git-ssh", "rsa4096", "id_rsa")))

	pub, err := ReadPublicKeyFor("rsa4096", KeyTypeRSA)
	is.NoErr(err)
	is.True(strings.HasPrefix(pub, "ssh-rsa "))

	// 4096-bit RSA modulus is ~512 bytes base64-ish; sanity check size.
	is.True(len(pub) > 500)

	ec, created, err := EnsureKey("ec384", KeyTypeECDSA, "", 384)
	is.NoErr(err)
	is.True(created)
	is.True(strings.HasSuffix(ec, "id_ecdsa"))
	pub384, err := ReadPublicKeyFor("ec384", KeyTypeECDSA)
	is.NoErr(err)
	is.True(strings.HasPrefix(pub384, "ecdsa-sha2-nistp384 "))
}

// Generated keys land with restrictive permissions: private 0600, public 0644.
func TestEnsureKeyFilePermissions(t *testing.T) {
	is := is.New(t)
	home := withHome(t)

	priv, _, err := EnsureKey("perm", KeyTypeEd25519, "", 0)
	is.NoErr(err)

	fi, err := os.Stat(priv)
	is.NoErr(err)
	is.Equal(fi.Mode().Perm(), os.FileMode(0o600))

	pub := priv + ".pub"
	fi, err = os.Stat(pub)
	is.NoErr(err)
	is.Equal(fi.Mode().Perm(), os.FileMode(0o644))

	// Profile dir itself is 0700.
	dir := filepath.Dir(priv)
	fi, err = os.Stat(dir)
	is.NoErr(err)
	is.Equal(fi.Mode().Perm(), os.FileMode(0o700))

	_ = home
}

// A passphrase-protected key can be re-ensured (created=false) and its
// .pub is still readable without the passphrase.
func TestEnsureKeyPassphraseReuse(t *testing.T) {
	is := is.New(t)
	withHome(t)

	priv, created, err := EnsureKey("pw2", KeyTypeEd25519, "hunter2", 0)
	is.NoErr(err)
	is.True(created)

	priv2, created2, err := EnsureKey("pw2", KeyTypeEd25519, "different-pass", 0)
	is.NoErr(err)
	is.True(!created2)
	is.Equal(priv2, priv)

	pub, err := ReadPublicKey("pw2")
	is.NoErr(err)
	is.True(strings.HasPrefix(pub, "ssh-ed25519 "))

	// Private key is encrypted: ssh-keygen -y without passphrase fails.
	if out, err := exec.Command("ssh-keygen", "-y", "-P", "", "-f", priv).CombinedOutput(); err == nil {
		t.Fatalf("expected failure without passphrase:\n%s", out)
	}
}

// sanitize() maps different profile names onto the same directory — the
// second EnsureKey must reuse the first key rather than error or duplicate.
func TestEnsureKeySanitizeCollision(t *testing.T) {
	is := is.New(t)
	withHome(t)

	p1, c1, err := EnsureKey("team/alice", KeyTypeEd25519, "", 0)
	is.NoErr(err)
	is.True(c1)

	p2, c2, err := EnsureKey("team alice", KeyTypeEd25519, "", 0)
	is.NoErr(err)
	is.True(!c2) // same sanitized dir -> key already exists
	is.Equal(p1, p2)
}

// Concurrent EnsureKey calls for the same profile must converge on one key.
// ssh-keygen may race; the loser sees the file appear and reports created=false,
// or errors — either way exactly one valid key must remain.
func TestEnsureKeyConcurrent(t *testing.T) {
	is := is.New(t)
	home := withHome(t)

	const n = 4
	var wg sync.WaitGroup
	paths := make([]string, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			p, _, err := EnsureKey("race", KeyTypeEd25519, "", 0)
			paths[i] = p
			errs[i] = err
		}(i)
	}
	wg.Wait()

	want := ""
	for i := 0; i < n; i++ {
		if errs[i] != nil {
			// ssh-keygen race can fail the loser; acceptable, but the winner
			// must have produced a key.
			continue
		}
		is.True(paths[i] != "")
		if want == "" {
			want = paths[i]
			continue
		}
		is.Equal(paths[i], want)
	}
	is.True(want != "") // at least one goroutine must have succeeded

	priv := filepath.Join(home, ".ssh", "git-ssh", "race", "id_ed25519")
	if _, err := os.Stat(priv); err != nil {
		t.Fatalf("expected key at %s: %v", priv, err)
	}
}

// EnsureKey with an explicit --identity-style path already present is reused
// even across key types living in the same dir.
func TestEnsureKeyTypesCoexist(t *testing.T) {
	is := is.New(t)
	withHome(t)

	ed, _, err := EnsureKey("multi", KeyTypeEd25519, "", 0)
	is.NoErr(err)
	rsa, _, err := EnsureKey("multi", KeyTypeRSA, "", 0)
	is.NoErr(err)
	ec, _, err := EnsureKey("multi", KeyTypeECDSA, "", 0)
	is.NoErr(err)

	is.True(ed != rsa && rsa != ec && ed != ec)
	for _, p := range []string{ed, rsa, ec} {
		_, err := os.Stat(p)
		is.NoErr(err)
	}
}

// Fingerprint accepts a .pub path and a private path interchangeably.
func TestFingerprintFilePublicVsPrivate(t *testing.T) {
	is := is.New(t)
	home := t.TempDir()

	priv := filepath.Join(home, "id_ed25519")
	if out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-f", priv, "-N", "", "-q").CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}

	fpPriv, err := FingerprintFile(priv)
	is.NoErr(err)
	is.True(strings.HasPrefix(fpPriv, "SHA256:"))

	fpPub, err := FingerprintFile(priv + ".pub")
	is.NoErr(err)
	is.Equal(fpPub, fpPriv)
}

// ReadPublicKeyFor on missing key returns an error, not empty string.
func TestReadPublicKeyForMissing(t *testing.T) {
	is := is.New(t)
	withHome(t)
	_, err := ReadPublicKeyFor("ghost", KeyTypeRSA)
	is.True(err != nil)
}

// PrivateKeyPathFor/PublicKeyPathFor map types to the right filenames.
func TestTypedKeyPaths(t *testing.T) {
	is := is.New(t)
	home := withHome(t)

	for keyType, file := range map[string]string{
		KeyTypeEd25519: "id_ed25519",
		KeyTypeRSA:     "id_rsa",
		KeyTypeECDSA:   "id_ecdsa",
	} {
		p, err := PrivateKeyPathFor("p", keyType)
		is.NoErr(err)
		is.True(strings.HasSuffix(p, filepath.Join(home, ".ssh", "git-ssh", "p", file)))
		pub, err := PublicKeyPathFor("p", keyType)
		is.NoErr(err)
		is.Equal(pub, p+".pub")
	}
}

// EnsureKey rejects empty/whitespace profile names and bad key types before
// touching the filesystem.
func TestEnsureKeyValidation(t *testing.T) {
	is := is.New(t)
	withHome(t)

	for _, name := range []string{"", "   ", "\t\n"} {
		_, _, err := EnsureKey(name, KeyTypeEd25519, "", 0)
		is.True(err != nil)
	}
	_, _, err := EnsureKey("ok", "dsa", "", 0)
	is.True(err != nil)
	_, _, err = EnsureKey("ok", " ED25519 ", "", 0) // case-insensitive + trim
	is.NoErr(err)
}
