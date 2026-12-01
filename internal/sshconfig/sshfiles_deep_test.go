package sshconfig

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/matryer/is"
)

func writeFile(t *testing.T, dir, name, body string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// ClassifyKey edge cases: malformed PEM blocks, CRLF line endings, empty
// files, authorized_keys option prefixes, and exotic-but-real key types.
func TestClassifyKeyEdgeCases(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()

	cases := []struct {
		name string
		body string
		want IdentityType
	}{
		{"empty", "", Unknown},
		{"whitespace only", "  \n\t\n", Unknown},
		{"malformed pem header", "-----BEGIN FROB PRIVATE KEY-----\nAAAA\n-----END FROB PRIVATE KEY-----\n", PrivateKey},
		{"pem bad base64 body", "-----BEGIN RSA PRIVATE KEY-----\nnot-base64!!!\n-----END RSA PRIVATE KEY-----\n", Unknown}, // pem.Decode rejects undecodable body
		{"pem trailing garbage still pem", "-----BEGIN OPENSSH PRIVATE KEY-----\nAAAA\n-----END OPENSSH PRIVATE KEY-----\ntrailing", PrivateKey},
		{"pubkey crlf", "ssh-ed25519 AAAA comment\r\n", PublicKey},
		{"pubkey no comment", "ssh-rsa AAAA", PublicKey},
		{"pubkey ecdsa nistp256", "ecdsa-sha2-nistp256 AAAA comment", PublicKey},
		{"pubkey ecdsa nistp384", "ecdsa-sha2-nistp384 AAAA comment", PublicKey},
		{"pubkey ecdsa nistp521", "ecdsa-sha2-nistp521 AAAA comment", PublicKey},
		{"pubkey sk-ssh ed25519", "sk-ssh-ed25519@openssh.com AAAA comment", PublicKey},
		{"pubkey sk-ecdsa", "sk-ecdsa-sha2-nistp256@openssh.com AAAA comment", PublicKey},
		{"pubkey dsa legacy", "ssh-dss AAAA comment", PublicKey},
		{"single field", "ssh-ed25519", Unknown}, // needs >=2 fields
		{"unknown type", "x9x9-fake AAAA comment", Unknown},
		{"random text", "hello world this is not a key", Unknown},
		{"binary junk", "\x00\x01\x02\x03\xff\xfe", Unknown},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			p := writeFile(t, dir, strings.ReplaceAll(c.name, " ", "_")+".key", c.body)
			got, err := ClassifyKey(p)
			is := is.New(t)
			is.NoErr(err)
			is.Equal(got, c.want)
		})
	}
}

// authorized_keys lines can carry options before the key type; the file
// itself is still a public key blob when the first whitespace-separated
// token happens to be an option. Document current behavior: it is Unknown.
func TestClassifyKeyAuthorizedKeysOptions(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()

	p := writeFile(t, dir, "ak.pub",
		`command="echo hi",no-pty ssh-ed25519 AAAA comment`+"\n")
	got, err := ClassifyKey(p)
	is.NoErr(err)
	is.Equal(got, Unknown)
}

// A file with a PEM block is a private key even when its body is garbage —
// pem.Decode only needs the armor.
func TestClassifyKeyPemBodyIrrelevant(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()

	p := writeFile(t, dir, "bad.pem",
		"-----BEGIN FROB PRIVATE KEY-----\nAAAA\n-----END FROB PRIVATE KEY-----\n")
	got, err := ClassifyKey(p)
	is.NoErr(err)
	is.Equal(got, PrivateKey)
}

// Public key with leading whitespace and tabs still parses via Fields.
func TestClassifyKeyLeadingWhitespace(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()

	p := writeFile(t, dir, "ws.pub", "\t  ssh-ed25519 AAAA comment  \n")
	got, err := ClassifyKey(p)
	is.NoErr(err)
	is.Equal(got, PublicKey)
}

func TestClassifyKeyMissingFile(t *testing.T) {
	is := is.New(t)
	_, err := ClassifyKey(filepath.Join(t.TempDir(), "nope"))
	is.True(err != nil)
}
