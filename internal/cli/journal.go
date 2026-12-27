package cli

import (
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

func newJournalCmd(e *env) *cobra.Command {
	var (
		count int
		since string
	)
	cmd := &cobra.Command{
		Use:   "journal [<ref>...]",
		Short: "Print what changed on the board, newest first",
		Long: "Print the last commands that changed the board, newest first, each with the\n" +
			"tasks it changed and how: status, title, parent, category, labels, comments.\n\n" +
			"With <ref>, only the commands that touched those tasks or anything below them;\n" +
			"each is still shown whole. A task that tasker upgrade imported also shows its\n" +
			"older changes, with their own dates.\n\n" +
			"--since takes a date, 2026-12-20, or an age: 30m, 12h, 3d, 2w. It shows all\n" +
			"there is since then, unless -n is given too.",
		ValidArgsFunction: e.completeRefs(0),
		RunE: func(cmd *cobra.Command, args []string) error {
			var n *int
			if cmd.Flags().Changed("count") {
				n = &count
			}
			// An empty value is one to refuse, not a flag left out.
			if cmd.Flags().Changed("since") && since == "" {
				_, err := task.ParseSince(since, time.Now())
				return err
			}
			return runJournal(e, args, since, n)
		},
	}
	cmd.Flags().IntVarP(&count, "count", "n", task.JournalCount, "how many entries to print")
	cmd.Flags().StringVar(&since, "since", "", "only what changed since this date or age, like 2026-12-20 or 3d")
	return cmd
}

func runJournal(e *env, refs []string, since string, count *int) (err error) {
	a, err := e.open()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()

	q, err := task.NewJournalQuery(a.Board(), refs, since, count, time.Now())
	if err != nil {
		return err
	}
	entries, err := a.Journal(q)
	if err != nil {
		return err
	}
	fmt.Fprint(e.stdout, render.Journal(a.Board(), entries, false, render.Options{Color: e.color()}))
	return nil
}
