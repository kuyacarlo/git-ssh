package cmd

import (
	"fmt"

	"github.com/kuyacarlo/ssh-profile/internal/apply"
	"github.com/kuyacarlo/ssh-profile/internal/doctor"
	"github.com/spf13/cobra"
)

func (r *Root) doctorCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "doctor",
		Short: "Check the git-ssh installation for problems",
		Long: multiline(
			"Verifies the profile store, managed keys, ~/.ssh/config include",
			"line, fragment files, Host alias collisions, and — inside a git",
			"repository — the applied profile state.",
			"",
			"Read-only. Exits non-zero when any check fails.",
		),
		Example: `git-ssh doctor`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			var vcs apply.VCS
			if r.git.IsRepository() {
				vcs = r.git
			}
			report := doctor.Run(r.cfg, vcs)

			out := cmd.OutOrStdout()
			for _, f := range report.Findings {
				marker := "  "
				switch f.Level {
				case doctor.OK:
					marker = "✓ "
				case doctor.Warn:
					marker = "! "
				case doctor.Fail:
					marker = "✗ "
				}
				fmt.Fprintf(out, "%s%-22s %s\n", marker, f.Name, f.Detail)
			}

			ok, warn, fail := report.Counts()
			fmt.Fprintf(out, "\n%d ok, %d warning(s), %d failure(s)\n", ok, warn, fail)
			if report.Failed() {
				return fmt.Errorf("git-ssh doctor found %d problem(s)", fail)
			}
			return nil
		},
	}
}
