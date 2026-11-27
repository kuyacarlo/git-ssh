package include

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/adrg/xdg"
	"github.com/kuyacarlo/ssh-profile/internal/config"
	"github.com/kuyacarlo/ssh-profile/internal/file"
)

const (
	includeMarker = "# Managed by git-ssh — do not edit"
	includeGlob   = "git-ssh.d/*.conf"
)

// Dir is ~/.ssh/git-ssh.d
func Dir() (string, error) {
	home := xdg.Home
	if home == "" {
		return "", fmt.Errorf("home directory not found")
	}
	return filepath.Join(home, ".ssh", "git-ssh.d"), nil
}

// SSHConfigPath is ~/.ssh/config
func SSHConfigPath() (string, error) {
	home := xdg.Home
	if home == "" {
		return "", fmt.Errorf("home directory not found")
	}
	return filepath.Join(home, ".ssh", "config"), nil
}

// EnsureIncludeLine appends Include ~/.ssh/git-ssh.d/*.conf if missing.
func EnsureIncludeLine() error {
	sshConfig, err := SSHConfigPath()
	if err != nil {
		return err
	}
	dir, err := Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(sshConfig), 0o700); err != nil {
		return err
	}

	includeLine := "Include " + filepath.Join(filepath.Dir(sshConfig), includeGlob)

	body := ""
	if data, err := os.ReadFile(sshConfig); err == nil { //nolint:gosec
		body = string(data)
	} else if !os.IsNotExist(err) {
		return err
	}

	if hasInclude(body, includeGlob) {
		return nil
	}

	var b strings.Builder
	if strings.TrimSpace(body) != "" {
		b.WriteString(strings.TrimRight(body, "\n"))
		b.WriteString("\n\n")
	}
	b.WriteString(includeMarker)
	b.WriteString("\n")
	b.WriteString(includeLine)
	b.WriteString("\n")

	return os.WriteFile(sshConfig, []byte(b.String()), 0o600) //nolint:gosec
}

// HasIncludeLine reports whether an ~/.ssh/config body already contains the
// managed `Include ~/.ssh/git-ssh.d/*.conf` directive.
func HasIncludeLine(body string) bool {
	return hasInclude(body, includeGlob)
}

func hasInclude(body, glob string) bool {
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") {
			continue
		}
		fields := strings.Fields(trimmed)
		if len(fields) >= 2 && strings.EqualFold(fields[0], "Include") && strings.Contains(fields[1], glob) {
			return true
		}
	}
	return false
}

// WriteProfile writes ~/.ssh/git-ssh.d/<name>.conf for the profile.
// The real remote host is never written as Host (would break multi-account tooling).
// Optional HostAlias becomes Host <alias> HostName <remote_host>.
func WriteProfile(name string, profile config.Profile) error {
	if err := EnsureIncludeLine(); err != nil {
		return err
	}
	dir, err := Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}

	identity, err := file.ParseFilePath(profile.IdentityFile)
	if err != nil {
		return err
	}

	remoteHost := strings.TrimSpace(profile.RemoteHost)
	if remoteHost == "" {
		remoteHost = "github.com"
	}

	var b strings.Builder
	b.WriteString(includeMarker)
	b.WriteString("\n")
	b.WriteString("# Profile: ")
	b.WriteString(name)
	b.WriteString("\n")
	b.WriteString("# Applied per-repo via: git-ssh use ")
	b.WriteString(name)
	b.WriteString("\n")
	b.WriteString("# (core.sshCommand keeps remotes on ")
	b.WriteString(remoteHost)
	b.WriteString(")\n")
	b.WriteString("# IdentityFile ")
	b.WriteString(identity)
	b.WriteString("\n")

	alias := HostAliasFor(name, profile, remoteHost)
	if alias != "" {
		b.WriteString("\n")
		b.WriteString("Host ")
		b.WriteString(alias)
		b.WriteString("\n")
		b.WriteString("  HostName ")
		b.WriteString(remoteHost)
		b.WriteString("\n")
		b.WriteString("  User git\n")
		b.WriteString("  IdentityFile ")
		b.WriteString(identity)
		b.WriteString("\n")
		b.WriteString("  IdentitiesOnly yes\n")

		for key, value := range profile.Config {
			key = strings.TrimSpace(key)
			value = strings.TrimSpace(value)
			if key == "" || value == "" {
				continue
			}
			if strings.EqualFold(key, "HostName") || strings.EqualFold(key, "User") ||
				strings.EqualFold(key, "IdentityFile") || strings.EqualFold(key, "IdentitiesOnly") {
				continue
			}
			b.WriteString("  ")
			b.WriteString(key)
			b.WriteString(" ")
			b.WriteString(value)
			b.WriteString("\n")
		}
	}

	path := FragmentPath(name)
	if path == "" {
		return fmt.Errorf("unable to resolve fragment path for %q", name)
	}
	return os.WriteFile(path, []byte(b.String()), 0o600) //nolint:gosec
}

// RemoveProfile deletes the Include fragment for a profile.
func RemoveProfile(name string) error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	path := filepath.Join(dir, FragmentName(name)+".conf")
	err = os.Remove(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

// FragmentName maps a profile name to its fragment base name.
func FragmentName(name string) string {
	name = strings.TrimSpace(name)
	replacer := strings.NewReplacer("/", "-", "\\", "-", " ", "-", "..", ".")
	return replacer.Replace(name)
}

// FragmentPath returns ~/.ssh/git-ssh.d/<name>.conf, or "" on error.
func FragmentPath(name string) string {
	dir, err := Dir()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, FragmentName(name)+".conf")
}

// HostAliasFor returns the Host alias a profile fragment declares, or "" when
// the profile would not get a Host block (alias equal to the remote host).
// remoteHost must already be resolved (e.g. via Config.EffectiveRemoteHost).
func HostAliasFor(name string, profile config.Profile, remoteHost string) string {
	alias := strings.TrimSpace(profile.HostAlias)
	if alias == "" {
		alias = "git-ssh." + FragmentName(name)
	}
	if strings.EqualFold(alias, remoteHost) {
		return ""
	}
	return alias
}
