package cli

import (
	"fmt"
	"strings"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/spf13/cobra"
)

func newUpgradeCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "upgrade",
		Short: "Move this repository's tasks onto the board",
		Long: "Move this repository's tasks from the old per-task refs (refs/bugs) onto\n" +
			"the board, refs/tasker/data, with their history and authors.\n\n" +
			"A bundle of the old refs is kept in <gitdir>/tasker/ first. If the upgrade\n" +
			"is interrupted, run it again: it resumes.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			res, err := app.Upgrade(e.dir)
			if err != nil {
				return err
			}
			printUpgrade(e, res)
			return nil
		},
	}
}

func printUpgrade(e *env, res gitbug.UpgradeResult) {
	switch res.State {
	case gitbug.NothingToUpgrade:
		fmt.Fprintln(e.stdout, "Nothing to upgrade.")
	case gitbug.AlreadyOnBoard:
		fmt.Fprintln(e.stdout, "Already on the board.")
	case gitbug.Finished:
		fmt.Fprintln(e.stdout, "Finished the upgrade onto the board.")
		fmt.Fprintf(e.stdout, "Backup: %s (from the earlier run)\n", res.BackupDir)
	case gitbug.Upgraded:
		fmt.Fprintf(e.stdout, "Upgraded %s onto the board.\n", summaryCounts(res))
		if len(res.Remotes) > 0 {
			fmt.Fprintf(e.stdout, "Tracking boards: %s\n", strings.Join(res.Remotes, ", "))
		}
		if res.Backup != "" {
			fmt.Fprintf(e.stdout, "Backup: %s\n", res.Backup)
		} else {
			// A rerun that resumes after the backup was taken takes none.
			fmt.Fprintf(e.stdout, "Backup: %s (from the earlier run)\n", res.BackupDir)
		}
	}
	if len(res.Outdated) > 0 {
		fmt.Fprintf(e.stdout, "Left as they are (git-bug's outdated id format): %s\n", strings.Join(res.Outdated, ", "))
	}
}

// summaryCounts is "3 tasks, 1 category and 1 identity": the categories part
// is left out when there are none.
func summaryCounts(res gitbug.UpgradeResult) string {
	parts := []string{count(res.Tasks, "task")}
	if res.Categories > 0 {
		parts = append(parts, count(res.Categories, "category", "categories"))
	}
	return strings.Join(parts, ", ") + " and " + count(res.Identities, "identity", "identities")
}

// count is n and its noun, plural unless n is 1: forms[0] is the singular,
// forms[1] the plural, "s" added to the singular when there is only one form.
func count(n int, forms ...string) string {
	noun := forms[0]
	if n != 1 {
		if len(forms) > 1 {
			noun = forms[1]
		} else {
			noun += "s"
		}
	}
	return fmt.Sprintf("%d %s", n, noun)
}
