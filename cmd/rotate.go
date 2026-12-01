package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kuyacarlo/ssh-profile/internal/file"
	"github.com/kuyacarlo/ssh-profile/internal/keys"
	"github.com/spf13/cobra"
)

// rotateCmd replaces a profile's managed key with a fresh keypair. The old
// keypair is moved aside (not deleted) so it keeps working until the new
// public key is verified on the git host.
func (r *Root) rotateCmd() *cobra.Command {
	var keyType string
	var keyBits int
	var passphrase string
	var passphraseStdin bool
	var force bool

	cmd := &cobra.Command{
		Use:   "rotate [profile]",
		Short: "Rotate a profile's SSH key (old key kept as <name>.old)",
		Long: multiline(
			"Generates a fresh keypair for the profile, moves the old one aside",
			"to <key>.old, and prints the new public key to add to your git host.",
			"Remove the .old files only after the new key is verified:",
			"  rm ~/.ssh/git-ssh/<profile>/id_*.*.old",
			"",
			"Only managed keys (under ~/.ssh/git-ssh/) can be rotated; profiles",
			"pointing at external identity files are refused unless --force.",
		),
		Example: multiline(
			`git-ssh rotate alice`,
			`git-ssh rotate work --key-type rsa --key-bits 4096`,
		),
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if !r.checkProfiles(cmd) {
				return nil
			}
			name := ""
			if len(args) == 1 {
				name = args[0]
			} else {
				return fmt.Errorf("profile name required: git-ssh rotate <profile>")
			}
			profile, ok := r.cfg.Lookup(name)
			if !ok {
				return missingProfileError(name)
			}

			// Resolve the current key path; default to the managed ed25519
			// location for profiles that predate typed keys.
			curPath := ""
			if strings.TrimSpace(profile.IdentityFile) != "" {
				if p, err := file.ParseFilePath(profile.IdentityFile); err == nil {
					curPath = p
				}
			}
			if curPath == "" {
				if p, err := keys.PrivateKeyPath(name); err == nil {
					curPath = p
				}
			}

			managed, err := keys.BaseDir()
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(managed, curPath)
			isManaged := rel != "" && !strings.HasPrefix(rel, "..")
			if !isManaged && !force {
				return fmt.Errorf("identity file %s is outside the managed key dir %s — pass --force to rotate anyway (the file itself is not moved; only the profile record changes if the new key lands in the managed dir)", curPath, managed)
			}

			// Preserve key type across rotation unless --key-type given.
			kt := keyType
			if kt == "" {
				kt = detectKeyType(curPath)
			}
			kt, err = keys.NormalizeKeyType(kt)
			if err != nil {
				return err
			}
			if passphraseStdin {
				passphrase, err = readPassphraseStdin(cmd.InOrStdin())
				if err != nil {
					return err
				}
			}

			// Move the old pair aside before generating, so EnsureKey sees a
			// missing file and creates a fresh one.
			stamp := time.Now().Format("20060102-150405")
			type movedPair struct{ old, new string }
			var moved []movedPair
			for _, suffix := range []string{"", ".pub"} {
				old := curPath + suffix
				if _, err := os.Stat(old); err != nil {
					continue
				}
				// id_ed25519 -> id_ed25519.old-<ts>; id_ed25519.pub -> id_ed25519.pub.old-<ts>
				newPath := old + ".old-" + stamp
				if err := os.Rename(old, newPath); err != nil {
					return fmt.Errorf("backing up %s: %w", old, err)
				}
				moved = append(moved, movedPair{old, newPath})
			}

			newPath, _, err := keys.EnsureKey(name, kt, passphrase, keyBits)
			if err != nil {
				// Restore the old key on failure.
				for _, p := range moved {
					_ = os.Rename(p.new, p.old)
				}
				return fmt.Errorf("key generation failed (old key restored): %w", err)
			}

			if newPath != curPath {
				profile.IdentityFile = newPath
				if err := r.cfg.Store(name, profile); err != nil {
					return err
				}
				if err := r.saveConfig(); err != nil {
					return err
				}
				if err := r.writeInclude(name, profile); err != nil {
					return fmt.Errorf("profile updated but include write failed: %w", err)
				}
			}

			fmt.Fprintf(cmd.OutOrStdout(), "Rotated `%s` — new %s key at %s\n", name, kt, newPath)
			if len(moved) > 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "  old key kept as:")
				for _, p := range moved {
					fmt.Fprintf(cmd.OutOrStdout(), "    %s\n", p.new)
				}
				fmt.Fprintln(cmd.OutOrStdout(), "  delete the .old-* files after verifying the new key works")
			}
			if pub := publicKeyLine(name, newPath); pub != "" {
				fmt.Fprintln(cmd.OutOrStdout(), "  new public key (add to your git host):")
				fmt.Fprintf(cmd.OutOrStdout(), "  %s\n", pub)
			}
			if fp, err := keys.FingerprintFile(newPath); err == nil {
				fmt.Fprintf(cmd.OutOrStdout(), "  fingerprint: %s\n", fp)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&keyType, "key-type", "", "new key type: ed25519, rsa, ecdsa (default: same as current key)")
	cmd.Flags().IntVar(&keyBits, "key-bits", 0, "key size in bits for rsa/ecdsa")
	cmd.Flags().StringVar(&passphrase, "passphrase", "", "passphrase for the new key")
	cmd.Flags().BoolVar(&passphraseStdin, "passphrase-stdin", false, "read passphrase from stdin")
	cmd.Flags().BoolVar(&force, "force", false, "allow rotating a profile whose identity file is outside the managed dir")
	return cmd
}

// detectKeyType guesses the key type from a private key filename
// (id_rsa → rsa, id_ecdsa → ecdsa, anything else → ed25519 default).
func detectKeyType(path string) string {
	base := strings.ToLower(filepath.Base(path))
	switch {
	case strings.Contains(base, "ecdsa"):
		return keys.KeyTypeECDSA
	case strings.Contains(base, "rsa"):
		return keys.KeyTypeRSA
	default:
		return keys.KeyTypeEd25519
	}
}
