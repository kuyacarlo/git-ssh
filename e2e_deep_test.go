package main_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// e2e for backup/restore/export/import/rotate at the binary level with a
// fully isolated HOME.

func TestE2EBackupRestoreLifecycle(t *testing.T) {
	e := newE2E(t)

	e.mustRun(t, t.TempDir(), "add", "one", "--github-user", "u1")
	e.mustRun(t, t.TempDir(), "add", "two", "--github-user", "u2", "--remote-host", "forge.example.com")

	backup := filepath.Join(t.TempDir(), "backup.json")
	out := e.mustRun(t, t.TempDir(), "backup", backup)
	if !strings.Contains(out, "Backed up 2 profile(s)") {
		t.Fatalf("backup output:\n%s", out)
	}

	// Delete both, restore.
	e.mustRun(t, t.TempDir(), "del", "one")
	e.mustRun(t, t.TempDir(), "del", "two")

	out = e.mustRun(t, t.TempDir(), "restore", backup)
	if !strings.Contains(out, "Restored 2 profile(s)") {
		t.Fatalf("restore output:\n%s", out)
	}

	out = e.mustRun(t, t.TempDir(), "list")
	for _, name := range []string{"one", "two"} {
		if !strings.Contains(out, name) {
			t.Fatalf("list missing %s:\n%s", name, out)
		}
	}

	// Fragments restored on disk.
	for _, name := range []string{"one", "two"} {
		p := filepath.Join(e.home, ".ssh", "git-ssh.d", name+".conf")
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("fragment %s missing after restore: %v", name, err)
		}
	}
}

func TestE2EExportImport(t *testing.T) {
	e := newE2E(t)

	e.mustRun(t, t.TempDir(), "add", "src", "--github-user", "gh", "--alias", "git-src")

	out := e.mustRun(t, t.TempDir(), "export", "src")
	if !strings.Contains(out, `"identity_file"`) {
		t.Fatalf("export output:\n%s", out)
	}
	// Export is single-line JSON.
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected single-line JSON, got %d lines", len(lines))
	}

	e.mustRun(t, t.TempDir(), "import", "dst", lines[0])
	out = e.mustRun(t, t.TempDir(), "show", "dst")
	for _, want := range []string{"profile: dst", "github_user: gh", "host_alias: git-src"} {
		if !strings.Contains(out, want) {
			t.Fatalf("show dst missing %q:\n%s", want, out)
		}
	}
}

func TestE2ERotateManagedKey(t *testing.T) {
	e := newE2E(t)

	e.mustRun(t, t.TempDir(), "add", "rot")
	keyPath := filepath.Join(e.home, ".ssh", "git-ssh", "rot", "id_ed25519")
	oldPub, err := os.ReadFile(keyPath + ".pub")
	if err != nil {
		t.Fatal(err)
	}

	out := e.mustRun(t, t.TempDir(), "rotate", "rot")
	if !strings.Contains(out, "Rotated `rot`") {
		t.Fatalf("rotate output:\n%s", out)
	}
	if !strings.Contains(out, ".old-") {
		t.Fatalf("expected .old- mention:\n%s", out)
	}

	// Old key preserved.
	matches, _ := filepath.Glob(keyPath + ".old-*")
	if len(matches) == 0 {
		t.Fatal("no .old-* backup found")
	}

	// New pub differs.
	newPub, err := os.ReadFile(keyPath + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	if string(newPub) == string(oldPub) {
		t.Fatal("public key unchanged after rotate")
	}

	// Second rotate keeps working. Stamps are second-resolution, so sleep to
	// avoid the .old-<ts> collision overwrite.
	time.Sleep(1100 * time.Millisecond)
	e.mustRun(t, t.TempDir(), "rotate", "rot")
	matches2, _ := filepath.Glob(keyPath + ".old-*")
	if len(matches2) < 2 {
		t.Fatalf("expected >=2 .old files, got %d", len(matches2))
	}
}

func TestE2ERotateExternalIdentityRefused(t *testing.T) {
	e := newE2E(t)

	// Create external key.
	extDir := t.TempDir()
	extKey := filepath.Join(extDir, "id_ed25519")
	if out, err := exec.Command("ssh-keygen", "-t", "ed25519", "-f", extKey, "-N", "", "-q").CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, out)
	}
	e.mustRun(t, t.TempDir(), "add", "ext", "--identity", extKey)

	out, err := e.run(t, t.TempDir(), "rotate", "ext")
	if err == nil {
		t.Fatalf("expected refusal:\n%s", out)
	}
	if !strings.Contains(out, "outside the managed key dir") {
		t.Fatalf("unexpected output:\n%s", out)
	}

	// --force proceeds; the external key is moved aside to <key>.old-<ts>
	// (rotate preserves the old pair wherever it lives).
	e.mustRun(t, t.TempDir(), "rotate", "ext", "--force")
	oldMatches, _ := filepath.Glob(extKey + ".old-*")
	if len(oldMatches) == 0 {
		t.Fatal("expected external key moved to .old-*")
	}
}

func TestE2EAddKeyTypeECDSA(t *testing.T) {
	e := newE2E(t)

	out := e.mustRun(t, t.TempDir(), "add", "ec", "--key-type", "ecdsa")
	if !strings.Contains(out, "key: created (ecdsa") {
		t.Fatalf("add output:\n%s", out)
	}
	pub := filepath.Join(e.home, ".ssh", "git-ssh", "ec", "id_ecdsa.pub")
	body, err := os.ReadFile(pub)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(body), "ecdsa-sha2-") {
		t.Fatalf("unexpected pubkey type:\n%s", body)
	}
}

func TestE2EDelFlow(t *testing.T) {
	e := newE2E(t)

	e.mustRun(t, t.TempDir(), "add", "gone")
	frag := filepath.Join(e.home, ".ssh", "git-ssh.d", "gone.conf")
	if _, err := os.Stat(frag); err != nil {
		t.Fatal(err)
	}

	out := e.mustRun(t, t.TempDir(), "del", "gone")
	if !strings.Contains(out, "Successfully deleted") {
		t.Fatalf("del output:\n%s", out)
	}
	if _, err := os.Stat(frag); !os.IsNotExist(err) {
		t.Fatalf("fragment should be gone, err=%v", err)
	}

	// Profile config gone too.
	out = e.mustRun(t, t.TempDir(), "list")
	if strings.Contains(out, "gone") {
		t.Fatalf("list still shows gone:\n%s", out)
	}
}

func TestE2EDoctorAfterLifecycle(t *testing.T) {
	e := newE2E(t)

	e.mustRun(t, t.TempDir(), "add", "life")
	e.mustRun(t, t.TempDir(), "add", "life2", "--key-type", "rsa", "--key-bits", "2048")

	// doctor should pass with managed keys + fragments + include.
	out := e.mustRun(t, t.TempDir(), "doctor")
	if !strings.Contains(out, "0 failure") {
		t.Fatalf("doctor:\n%s", out)
	}
	if !strings.Contains(out, "fingerprint:life") {
		t.Fatalf("expected fingerprint finding:\n%s", out)
	}
}
