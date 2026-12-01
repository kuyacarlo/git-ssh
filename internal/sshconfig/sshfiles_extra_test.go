package sshconfig

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/matryer/is"
)

func TestClassifyKeyPEMVariants(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()

	cases := map[string]IdentityType{
		"-----BEGIN OPENSSH PRIVATE KEY-----\nAAAA\n-----END OPENSSH PRIVATE KEY-----\n": PrivateKey,
		"-----BEGIN RSA PRIVATE KEY-----\nAAAA\n-----END RSA PRIVATE KEY-----\n":       PrivateKey,
		"-----BEGIN EC PRIVATE KEY-----\nAAAA\n-----END EC PRIVATE KEY-----\n":         PrivateKey,
		"-----BEGIN PRIVATE KEY-----\nAAAA\n-----END PRIVATE KEY-----\n":             PrivateKey,
		"ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFake comment\n":                           PublicKey,
		"ssh-rsa AAAAB3NzaC1yc2EAAAADAQABAAABAQC0 comment\n":                             PublicKey,
		"ecdsa-sha2-nistp256 AAAAE2VjZHNhLXNoYTItbmlzdHAyNTY comment\n":                 PublicKey,
		"sk-ssh-ed25519@openssh.com AAAA comment\n":                                      PublicKey,
		"sk-ecdsa-sha2-nistp256@openssh.com AAAA comment\n":                              PublicKey,
		"ssh-dss AAAAB3NzaC1kc3MAAACB comment\n":                                         PublicKey,
	}
	i := 0
	for content, want := range cases {
		path := filepath.Join(dir, "key"+string(rune('a'+i)))
		i++
		is.NoErr(os.WriteFile(path, []byte(content), 0o600))
		kind, err := ClassifyKey(path)
		is.NoErr(err)
		is.Equal(kind, want)
	}
}

func TestClassifyKeyUnknownContent(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()

	// Random first field — not a known key type.
	junk := filepath.Join(dir, "junk")
	is.NoErr(os.WriteFile(junk, []byte("notakey AAAA comment\n"), 0o644))
	kind, err := ClassifyKey(junk)
	is.NoErr(err)
	is.Equal(kind, Unknown)

	// Empty file.
	empty := filepath.Join(dir, "empty")
	is.NoErr(os.WriteFile(empty, nil, 0o644))
	kind, err = ClassifyKey(empty)
	is.NoErr(err)
	is.Equal(kind, Unknown)

	// Public-key-looking type but only one field.
	one := filepath.Join(dir, "one")
	is.NoErr(os.WriteFile(one, []byte("ssh-ed25519\n"), 0o644))
	kind, err = ClassifyKey(one)
	is.NoErr(err)
	is.Equal(kind, Unknown)
}
