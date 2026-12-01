package config

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/matryer/is"
)

// Store trims the name and rejects empty identity_file; whitespace-only
// names and identities are invalid.
func TestStoreValidationDeep(t *testing.T) {
	is := is.New(t)
	cfg := New()

	for _, name := range []string{"", "  ", "\t"} {
		is.True(cfg.Store(name, Profile{IdentityFile: "x"}) != nil)
	}
	for _, ident := range []string{"", "   ", "\n"} {
		is.True(cfg.Store("ok", Profile{IdentityFile: ident}) != nil)
	}

	// Name is trimmed before storage.
	is.NoErr(cfg.Store("  alice  ", Profile{IdentityFile: "k"}))
	_, ok := cfg.Lookup("alice")
	is.True(ok)
	is.Equal(cfg.Len(), 1)
}

// Store upserts: storing the same name twice replaces the profile.
func TestStoreUpsert(t *testing.T) {
	is := is.New(t)
	cfg := New()
	is.NoErr(cfg.Store("a", Profile{IdentityFile: "old", GithubUser: "u1"}))
	is.NoErr(cfg.Store("a", Profile{IdentityFile: "new", GithubUser: "u2"}))
	is.Equal(cfg.Len(), 1)
	p, _ := cfg.Lookup("a")
	is.Equal(p.IdentityFile, "new")
	is.Equal(p.GithubUser, "u2")
}

// Load on a corrupt JSON file returns an error and leaves cfg untouched
// enough that the caller can report it.
func TestLoadCorruptJSON(t *testing.T) {
	is := is.New(t)
	path := filepath.Join(t.TempDir(), "config.json")
	is.NoErr(os.WriteFile(path, []byte("{not json"), 0o600))

	cfg := New()
	err := cfg.Load(path)
	is.True(err != nil)
	is.True(strings.Contains(err.Error(), "invalid character") || strings.Contains(err.Error(), "unexpected"))
}

// Load on a JSON file with wrong types fails unmarshal.
func TestLoadWrongTypes(t *testing.T) {
	is := is.New(t)
	path := filepath.Join(t.TempDir(), "config.json")
	is.NoErr(os.WriteFile(path, []byte(`{"profiles": "nope"}`), 0o600))

	cfg := New()
	is.True(cfg.Load(path) != nil)
}

// LoadExisting on invalid JSON wraps the error with context.
func TestLoadExistingInvalidJSON(t *testing.T) {
	is := is.New(t)
	path := filepath.Join(t.TempDir(), "bad.json")
	is.NoErr(os.WriteFile(path, []byte("[1,2,3]"), 0o600)) // valid JSON, wrong shape -> profiles nil map ok? actually unmarshals into struct fails? array -> error

	cfg := New()
	err := cfg.LoadExisting(path)
	// [1,2,3] cannot unmarshal into Config struct -> error expected
	is.True(err != nil)
}

// ReplaceAll gives the destination an independent copy — mutating other's
// map afterwards must not affect c.
func TestReplaceAllDeepCopies(t *testing.T) {
	is := is.New(t)
	dst := New()
	is.NoErr(dst.Store("old", Profile{IdentityFile: "o"}))

	src := New()
	is.NoErr(src.Store("new", Profile{IdentityFile: "n", Config: map[string]string{"k": "v"}}))
	src.RemoteHost = "forge.example.com"

	dst.ReplaceAll(src)
	is.Equal(dst.Len(), 1)
	is.Equal(dst.RemoteHost, "forge.example.com")

	// Mutating src must not leak into dst.
	src.Profiles["new"] = Profile{IdentityFile: "changed"}
	p, _ := dst.Lookup("new")
	is.Equal(p.IdentityFile, "n")
	is.Equal(p.Config["k"], "v")
}

// ReplaceAll with empty source clears the destination.
func TestReplaceAllClears(t *testing.T) {
	is := is.New(t)
	cfg := New()
	is.NoErr(cfg.Store("a", Profile{IdentityFile: "x"}))
	cfg.ReplaceAll(New())
	is.Equal(cfg.Len(), 0)
	is.Equal(cfg.RemoteHost, "")
}

// Save creates parent directories and writes parseable JSON.
func TestSaveCreatesParents(t *testing.T) {
	is := is.New(t)
	cfg := New()
	is.NoErr(cfg.Store("deep/nested", Profile{IdentityFile: "k"}))

	path := filepath.Join(t.TempDir(), "a", "b", "c", "config.json")
	is.NoErr(cfg.Save(path))

	body, err := os.ReadFile(path)
	is.NoErr(err)
	is.True(strings.Contains(string(body), `"deep/nested"`))

	// Round-trip.
	cfg2 := New()
	is.NoErr(cfg2.Load(path))
	is.Equal(cfg2.Len(), 1)
}

// Names on nil-Profile map returns empty slice, not nil-crash.
func TestNamesEmpty(t *testing.T) {
	is := is.New(t)
	cfg := &Config{}
	is.Equal(len(cfg.Names()), 0)
	is.Equal(cfg.Len(), 0)
	_, ok := cfg.Lookup("x")
	is.True(!ok)
}

// EffectiveRemoteHost lowercases and prefers profile over config.
func TestEffectiveRemoteHostDeep(t *testing.T) {
	is := is.New(t)
	cfg := New()
	cfg.RemoteHost = "Forge.Example.COM"

	p := Profile{RemoteHost: "Other.Host"}
	is.Equal(cfg.EffectiveRemoteHost(p), "other.host")

	p2 := Profile{}
	is.Equal(cfg.EffectiveRemoteHost(p2), "forge.example.com")

	cfg2 := New()
	is.Equal(cfg2.EffectiveRemoteHost(Profile{}), "github.com")
}

// Concurrent Store on the same Config is safe when callers hold a mutex —
// this documents the intended usage: Store itself is not internally locked,
// but parallel CLI invocations each own their Config instance.
func TestConcurrentStoreWithMutex(t *testing.T) {
	is := is.New(t)
	cfg := New()

	const n = 16
	var mu sync.Mutex
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			mu.Lock()
			defer mu.Unlock()
			name := "p" + string(rune('a'+i%26)) + string(rune('0'+i/26))
			is.NoErr(cfg.Store(name, Profile{IdentityFile: "k" + string(rune('0'+i))}))
		}(i)
	}
	wg.Wait()
	is.Equal(cfg.Len(), n)
}

// Save to distinct paths concurrently is safe (no shared state).
func TestConcurrentSaveDistinctFiles(t *testing.T) {
	is := is.New(t)
	dir := t.TempDir()

	const n = 4
	var wg sync.WaitGroup
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			cfg := New()
			_ = cfg.Store("x", Profile{IdentityFile: "k"})
			errs[i] = cfg.Save(filepath.Join(dir, "c"+string(rune('0'+i))+".json"))
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		is.NoErr(err)
	}
}
