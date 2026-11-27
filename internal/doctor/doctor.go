// Package doctor inspects a git-ssh installation for problems that would
// break `use`, `clone`, or SSH alias resolution, and reports them as
// findings. It is read-only: it never mutates config, keys, or fragments.
package doctor

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/kuyacarlo/ssh-profile/internal/apply"
	"github.com/kuyacarlo/ssh-profile/internal/config"
	"github.com/kuyacarlo/ssh-profile/internal/file"
	"github.com/kuyacarlo/ssh-profile/internal/include"
)

// Level is the severity of a finding.
type Level string

const (
	OK   Level = "ok"
	Warn Level = "warn"
	Fail Level = "fail"
)

// Finding is one check result.
type Finding struct {
	Level  Level
	Name   string
	Detail string
}

// Report is the full doctor output.
type Report struct {
	Findings []Finding
}

// Failed reports whether any finding is fail-level.
func (r Report) Failed() bool {
	for _, f := range r.Findings {
		if f.Level == Fail {
			return true
		}
	}
	return false
}

// Counts returns the number of findings per level.
func (r Report) Counts() (ok, warn, fail int) {
	for _, f := range r.Findings {
		switch f.Level {
		case OK:
			ok++
		case Warn:
			warn++
		case Fail:
			fail++
		}
	}
	return ok, warn, fail
}

// Run checks the profile store, managed keys, SSH include wiring, and —
// when vcs is non-nil and inside a repository — the applied repo state.
// vcs may be nil to skip repo checks entirely.
func Run(cfg *config.Config, vcs apply.VCS) Report {
	r := Report{}

	if cfg == nil || cfg.Len() == 0 {
		r.add(Fail, "profiles", "no profiles configured — run `git-ssh add <name>`")
		return r
	}
	r.add(OK, "profiles", fmt.Sprintf("%d profile(s) configured", cfg.Len()))

	r.checkIdentities(cfg)
	r.checkInclude(cfg)
	r.checkFragments(cfg)
	r.checkAliasCollisions(cfg)

	if vcs != nil && vcs.IsRepository() {
		r.checkRepo(cfg, vcs)
	}
	return r
}

func (r *Report) add(level Level, name, detail string) {
	r.Findings = append(r.Findings, Finding{Level: level, Name: name, Detail: detail})
}

// checkIdentities verifies each profile's identity_file resolves and exists.
func (r *Report) checkIdentities(cfg *config.Config) {
	for _, name := range cfg.Names() {
		p, _ := cfg.Lookup(name)
		identity := strings.TrimSpace(p.IdentityFile)
		if identity == "" {
			r.add(Fail, "identity:"+name, "identity_file is empty — re-run `git-ssh add "+name+"`")
			continue
		}
		path, err := file.ParseFilePath(identity)
		if err != nil {
			r.add(Fail, "identity:"+name, fmt.Sprintf("cannot resolve %q: %v", identity, err))
			continue
		}
		if _, err := file.Exists(path); err != nil {
			r.add(Fail, "identity:"+name, fmt.Sprintf("identity file missing: %s", path))
			continue
		}
		r.add(OK, "identity:"+name, path)
	}
}

// checkInclude verifies ~/.ssh/config pulls in the git-ssh.d fragments when
// profiles exist.
func (r *Report) checkInclude(cfg *config.Config) {
	sshConfig, err := include.SSHConfigPath()
	if err != nil {
		r.add(Fail, "ssh-config", err.Error())
		return
	}
	body := ""
	if data, err := os.ReadFile(sshConfig); err == nil { //nolint:gosec
		body = string(data)
	} else if !os.IsNotExist(err) {
		r.add(Fail, "ssh-config", fmt.Sprintf("cannot read %s: %v", sshConfig, err))
		return
	}
	if !include.HasIncludeLine(body) {
		r.add(Fail, "ssh-config",
			fmt.Sprintf("%s has no `Include ~/.ssh/git-ssh.d/*.conf` — Host aliases will not load (run `git-ssh add` or `git-ssh use` to write it)", sshConfig))
		return
	}
	r.add(OK, "ssh-config", "include line present")
}

// checkFragments verifies each profile has a fragment on disk and reports
// fragments left behind by deleted profiles.
func (r *Report) checkFragments(cfg *config.Config) {
	dir, err := include.Dir()
	if err != nil {
		r.add(Fail, "fragments", err.Error())
		return
	}

	expected := map[string]string{} // fragment filename -> profile name
	for _, name := range cfg.Names() {
		expected[include.FragmentName(name)+".conf"] = name
		path := filepath.Join(dir, include.FragmentName(name)+".conf")
		if _, err := os.Stat(path); err != nil {
			r.add(Warn, "fragment:"+name,
				fmt.Sprintf("%s missing — rewritten on next `git-ssh use %s`", path, name))
			continue
		}
		r.add(OK, "fragment:"+name, path)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		if !os.IsNotExist(err) {
			r.add(Warn, "fragments", fmt.Sprintf("cannot list %s: %v", dir, err))
		}
		return
	}
	var stale []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".conf") {
			continue
		}
		if _, ok := expected[e.Name()]; !ok {
			stale = append(stale, e.Name())
		}
	}
	if len(stale) > 0 {
		sort.Strings(stale)
		r.add(Warn, "fragments",
			fmt.Sprintf("stale fragment(s) with no matching profile: %s (remove with `rm` or they keep loading)", strings.Join(stale, ", ")))
	}
}

// checkAliasCollisions warns when two profiles would claim the same Host
// alias — SSH uses the first matching block, so one profile silently loses.
func (r *Report) checkAliasCollisions(cfg *config.Config) {
	owners := map[string]string{} // lowercased alias -> first profile name
	for _, name := range cfg.Names() {
		p, _ := cfg.Lookup(name)
		host := cfg.EffectiveRemoteHost(p)
		alias := include.HostAliasFor(name, p, host)
		if alias == "" {
			continue
		}
		key := strings.ToLower(alias)
		if first, dup := owners[key]; dup {
			r.add(Warn, "alias:"+alias,
				fmt.Sprintf("profiles %q and %q both claim Host %s — set --alias or host_alias to disambiguate", first, name, alias))
			continue
		}
		owners[key] = name
	}
}

// checkRepo validates the applied profile state inside a git repository.
func (r *Report) checkRepo(cfg *config.Config, vcs apply.VCS) {
	name, _ := apply.Current(vcs)
	if name == "" {
		r.add(OK, "repo", "no git-ssh profile applied (`git-ssh use <name>` to set one)")
		return
	}

	if _, ok := cfg.Lookup(name); !ok {
		r.add(Fail, "repo",
			fmt.Sprintf("repo is configured for profile %q which no longer exists — run `git-ssh use <name>` or `git-ssh unuse`", name))
		return
	}
	r.add(OK, "repo", fmt.Sprintf("profile %q applied", name))

	if sshCmd, err := vcs.Get(apply.SSHCommand); err == nil && strings.TrimSpace(sshCmd) != "" {
		if path := sshIdentityPath(sshCmd); path != "" {
			if _, err := file.Exists(path); err != nil {
				r.add(Fail, "repo-ssh-command",
					fmt.Sprintf("core.sshCommand points at missing key %s", path))
			} else {
				r.add(OK, "repo-ssh-command", path)
			}
		}
	} else {
		r.add(Warn, "repo-ssh-command", "core.sshCommand is not set — SSH may use the wrong key")
	}
}

// sshIdentityPath extracts the -i argument from a `ssh -i <path>` command.
// Quoted paths with spaces are handled (apply.shellQuote emits them).
func sshIdentityPath(cmdline string) string {
	fields := splitSSHArgs(cmdline)
	for i, f := range fields {
		if f == "-i" && i+1 < len(fields) {
			return fields[i+1]
		}
	}
	return ""
}

// splitSSHArgs splits a command line on whitespace, honoring double quotes.
func splitSSHArgs(s string) []string {
	var out []string
	var cur strings.Builder
	inQuote := false
	for _, r := range s {
		switch {
		case r == '"':
			inQuote = !inQuote
		case (r == ' ' || r == '\t') && !inQuote:
			if cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
			}
		default:
			cur.WriteRune(r)
		}
	}
	if cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out
}
