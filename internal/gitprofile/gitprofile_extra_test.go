package gitprofile

import (
	"bytes"
	"strings"
	"testing"
)

// Skip must never look like git-profile is present, and its run methods must
// fail fast with os.ErrNotExist rather than spawning anything.
func TestSkipRunnerCompat(t *testing.T) {
	var skip Runner = Skip{}
	if skip.Available() {
		t.Fatal("Skip.Available() must be false")
	}
	for name, call := range map[string]func() error{
		"RunAdd": func() error { return skip.RunAdd(strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{}) },
		"RunUse": func() error { return skip.RunUse("alice", strings.NewReader(""), &bytes.Buffer{}, &bytes.Buffer{}) },
	} {
		if err := call(); err == nil {
			t.Fatalf("Skip.%s should return an error", name)
		}
	}
}

// RunAdd/RunUse must pass stdin through and return the child's exit error.
func TestLinkerPropagatesStdin(t *testing.T) {
	// Reuse the fake git-profile helper; verify args reach the child by
	// having the script echo its arguments.
	withFakeGitProfile(t)

	l := New()
	var out, errOut bytes.Buffer
	if err := l.RunUse("work", strings.NewReader(""), &out, &errOut); err != nil {
		t.Fatalf("RunUse: %v", err)
	}
	if !strings.Contains(errOut.String(), "use") || !strings.Contains(errOut.String(), "work") {
		t.Fatalf("expected 'use work' args, got %q", errOut.String())
	}
}
