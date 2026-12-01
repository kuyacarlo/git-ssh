package gitprofile

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Linker with a lookPath stub: Available reflects the stub. Run methods are
// not invoked here — a real git-profile on PATH could block on a tty.
func TestLinkerCustomLookPath(t *testing.T) {
	l := &Linker{lookPath: func(name string) (string, error) {
		if name == "git-profile" {
			return "/fake/git-profile", nil
		}
		return "", os.ErrNotExist
	}}
	if !l.Available() {
		t.Fatal("expected Available() true with stubbed lookPath")
	}
}

// withFakeGitProfileExit writes a git-profile that exits non-zero; run
// methods must propagate the failure.
func withFakeGitProfileExit(t *testing.T, code int) {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "git-profile")
	script := "#!/bin/sh\nexit " + string(rune('0'+code)) + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestLinkerPropagatesExitCode(t *testing.T) {
	withFakeGitProfileExit(t, 3)
	l := New()
	var out, errOut bytes.Buffer
	if err := l.RunUse("x", strings.NewReader(""), &out, &errOut); err == nil {
		t.Fatal("expected error from failing git-profile")
	}
}

// Runner interface is satisfied by both Linker and Skip — compile-time
// assertions already exist; verify Skip behaves under concurrent use.
func TestSkipConcurrentSafe(t *testing.T) {
	s := Skip{}
	done := make(chan bool, 8)
	for i := 0; i < 8; i++ {
		go func() {
			defer func() { done <- true }()
			if s.Available() {
				t.Error("Skip.Available() true")
			}
			_ = s.RunAdd(strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})
			_ = s.RunUse("x", strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{})
		}()
	}
	for i := 0; i < 8; i++ {
		<-done
	}
}
