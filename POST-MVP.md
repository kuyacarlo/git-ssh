# git-ssh (ssh-profile) — Post-MVP Roadmap

## Current state

Go CLI (`git-ssh`) for per-repo SSH identity profiles without `~/.ssh/config`
Host aliases. Manages profile store at `~/.config/git-ssh/config.json`, keys at
`~/.ssh/git-ssh/<profile>/`, writes repo-local markers (`current-profile.ssh`)
and `GIT_SSH_COMMAND`-style config. Commands: add/list/show/del/use/clone/
unuse/current/doctor/export/import/backup/restore/completion/version. Pairs
with `git-profile` for commit identity.

## Already MVP-complete

- Full profile CRUD: add (auto ed25519 key gen), list, show, delete.
- Repo binding: `use` writes SSH config fragment + marker; `unuse` cleans up;
  `clone` applies profile during clone.
- `doctor` health check: keys exist, include line present, fragments valid,
  repo state consistent.
- Export/import JSON, backup/restore sidecar files.
- Shell completion for bash/zsh/fish.
- Git integration: `internal/git`, `internal/gitprofile` for pairing with
  `git-profile`.
- SSH config management: `internal/include`, `internal/sshconfig` write
  fragments without touching user's main config.
- Cross-platform install: `install.sh`, Fedora Copr, GitHub Releases binaries.
- Good test coverage: unit + CLI integration tests.

## Post-MVP roadmap

### P0 — finish this

- **Key type flexibility** — currently ed25519 only; add RSA 4096 and ECDSA
  support for legacy systems (`--key-type` flag on `add`).
- **Passphrase-protected keys** — `keys.go` generates unencrypted keys; users
  on shared machines need passphrase support with `ssh-agent` integration.
- **Windows support** — `install.sh` is Unix-only; add `.ps1` installer or
  document WSL path. `internal/file` and path handling need Windows testing.
- **SSH config include conflict detection** — if user already has
  `Include ~/.ssh/git-ssh/*` or conflicting `Host *` blocks, `doctor` should
  warn before `use` corrupts their setup.
- **Key rotation workflow** — `git-ssh rotate <profile>` to generate new key,
  print new pubkey for GitHub, keep old key until verified. Currently must
  `del` + `add` manually.

### P1 — next

- **Multi-host support** — currently GitHub-only (`remote-host` flag exists but
  `clone`/`use` assume `github.com`). Add GitLab, Bitbucket, self-hosted Forgejo
  presets.
- **SSH agent forwarding awareness** — detect if user relies on agent forwarding
  and warn when `GIT_SSH_COMMAND` bypasses it.
- **Profile inheritance/templating** — common settings (e.g., `IdentitiesOnly`,
  `AddKeysToAgent`) duplicated across profiles; add profile templates or
  `[defaults]` section.
- **Import from existing `~/.ssh/config`** — migrate users who already have
  Host aliases into profile store automatically.
- **CI/CD integration docs** — how to use `git-ssh` in GitHub Actions, GitLab
  CI, Forgejo Actions runners.

### P2 — later

- **Certificate authority support** — SSH certificates (`ssh-keygen -s`) for
  short-lived credentials instead of long-lived keys.
- **FIDO2/hardware key support** — `ed25519-sk` keys for high-security profiles.
- **Profile sync/encryption** — sync `config.json` across machines with age/sops
  encryption, or integrate with password managers.
- **Telemetry-free usage stats** — optional `--stats` to see which profiles are
  actually used (opt-in, local only).
- **GUI companion** — minimal web UI or desktop app for profile management;
  likely out of scope for CLI-first tool.

## Non-goals

- **Not an SSH agent** — does not replace `ssh-agent`, `gpg-agent`, or 1Password
  SSH agent. Manages keys and config only.
- **Not a Git GUI** — no commit/diff/push UI; assumes user uses CLI or IDE.
- **No cloud sync** — profiles stay local; no hosted service, no telemetry.
- **No enterprise SSO** — does not integrate with SAML/OIDC; SSH keys only.
- **Not a secret manager** — does not store passwords, tokens, or API keys;
  only SSH private keys (which it generates, not imports from vaults).
