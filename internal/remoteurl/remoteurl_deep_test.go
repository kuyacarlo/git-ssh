package remoteurl

import (
	"testing"

	"github.com/matryer/is"
)

// ParseRemote handles the long tail of remote URL shapes.
func TestParseRemoteShapes(t *testing.T) {
	is := is.New(t)

	cases := []struct {
		in                string
		host, owner, repo string
		ok                bool
	}{
		{"", "", "", "", false},
		{"   ", "", "", "", false},
		{"git@github.com:alice/repo.git", "github.com", "alice", "repo", true},
		{"git@github.com:alice/repo", "github.com", "alice", "repo", true},     // no .git suffix ok
		{"GIT@GITHUB.COM:ALICE/Repo.git", "github.com", "ALICE", "Repo", true}, // host lowercased, owner/repo preserved
		{"ssh://git@github.com/alice/repo.git", "github.com", "alice", "repo", true},
		{"ssh://git@github.com:22/alice/repo.git", "github.com", "alice", "repo", true}, // port stripped
		{"https://github.com/alice/repo.git", "github.com", "alice", "repo", true},
		{"https://github.com/alice/repo", "github.com", "alice", "repo", true},
		{"https://user:pass@github.com/alice/repo.git", "github.com", "alice", "repo", true},
		{"https://github.com/alice", "", "", "", false}, // missing repo segment
		{"https://github.com/", "", "", "", false},
		{"git@github.com:alice", "", "", "", false}, // scp needs owner/repo
		{"not a url at all", "", "", "", false},
		{"git@github.com:alice/repo/extra.git", "", "", "", false}, // scp regex rejects extra path segment
	}
	for _, c := range cases {
		host, owner, repo, ok := ParseRemote(c.in)
		if ok != c.ok {
			t.Fatalf("ParseRemote(%q) ok=%v want %v", c.in, ok, c.ok)
		}
		if !ok {
			continue
		}
		is.Equal(host, c.host)
		is.Equal(owner, c.owner)
		is.Equal(repo, c.repo)
	}
}

// NormalizeHost trims, lowercases, defaults.
func TestNormalizeHostDeep(t *testing.T) {
	is := is.New(t)
	is.Equal(NormalizeHost("  GitHub.COM  "), "github.com")
	is.Equal(NormalizeHost(""), "github.com")
	is.Equal(NormalizeHost("   "), "github.com")
	is.Equal(NormalizeHost("Forge.Example.com"), "forge.example.com")
}

// CompatibleHost: github family collapses; other hosts exact-match only.
func TestCompatibleHostDeep(t *testing.T) {
	is := is.New(t)
	is.True(CompatibleHost("github.com", "github.com"))
	is.True(CompatibleHost("www.github.com", "github.com"))
	is.True(CompatibleHost("GITHUB.COM", "github.com"))
	is.True(!CompatibleHost("notgithub.com", "github.com"))
	is.True(!CompatibleHost("github.com.evil.com", "github.com"))
	is.True(CompatibleHost("forge.example.com", "forge.example.com"))
	is.True(!CompatibleHost("Forge.Example.com", "github.com"))
	is.True(!CompatibleHost("github.com", "forge.example.com"))
}

// ResolveTarget edge cases: whitespace, .git suffix, multi-slash, empty owner.
func TestResolveTargetDeep(t *testing.T) {
	is := is.New(t)

	u, err := ResolveTarget("github.com", "alice", "  repo.git  ")
	is.NoErr(err)
	is.Equal(u, "git@github.com:alice/repo.git")

	_, err = ResolveTarget("github.com", "alice", "  ")
	is.True(err != nil)

	_, err = ResolveTarget("github.com", "alice", "/repo")
	is.True(err != nil)

	_, err = ResolveTarget("github.com", "alice", "owner/")
	is.True(err != nil)

	u, err = ResolveTarget("github.com", "alice", "owner/repo.git")
	is.NoErr(err)
	is.Equal(u, "git@github.com:owner/repo.git")

	// defaultOwner unused when target has owner — pass empty owner.
	u, err = ResolveTarget("github.com", "", "owner/repo")
	is.NoErr(err)
	is.Equal(u, "git@github.com:owner/repo.git")
}

// OriginURL validation: empty owner/repo rejected; host normalized.
func TestOriginURLDeep(t *testing.T) {
	is := is.New(t)

	_, err := OriginURL("github.com", "", "repo")
	is.True(err != nil)
	_, err = OriginURL("github.com", "owner", "")
	is.True(err != nil)
	_, err = OriginURL("github.com", "  ", "repo")
	is.True(err != nil)

	u, err := OriginURL(" GitHub.COM ", "alice", "repo.git")
	is.NoErr(err)
	is.Equal(u, "git@github.com:alice/repo.git")
}

// ParseOwnerRepo: only succeeds when host is compatible with preferred.
func TestParseOwnerRepoDeep(t *testing.T) {
	is := is.New(t)

	owner, repo, ok := ParseOwnerRepo("git@gitlab.com:a/b.git", "github.com")
	is.True(!ok)
	is.Equal(owner, "")
	is.Equal(repo, "")

	owner, repo, ok = ParseOwnerRepo("git@gitlab.com:a/b.git", "gitlab.com")
	is.True(ok)
	is.Equal(owner, "a")
	is.Equal(repo, "b")

	// No preferred arg defaults to github.com.
	_, _, ok = ParseOwnerRepo("git@github.com:a/b.git")
	is.True(ok)
}

// Normalize returns input unchanged when incompatible.
func TestNormalizeUnchanged(t *testing.T) {
	is := is.New(t)
	in := "git@gitlab.com:a/b.git"
	out, ok := Normalize(in, "github.com")
	is.True(!ok)
	is.Equal(out, in)
}

// RepoNameFromPath: trailing slashes, root, dots.
func TestRepoNameFromPathDeep(t *testing.T) {
	is := is.New(t)
	is.Equal(RepoNameFromPath("/home/u/repo"), "repo")
	is.Equal(RepoNameFromPath("/home/u/repo/"), "repo")
	is.Equal(RepoNameFromPath("/home/u/repo//"), "repo")
	is.Equal(RepoNameFromPath("repo"), "repo")
	is.Equal(RepoNameFromPath("/"), ".") // path.Base("/") == "."
}
