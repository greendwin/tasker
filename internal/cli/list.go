package cli

import (
	"fmt"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/spf13/cobra"
)

// emptyBoard is what tasker prints instead of a tree when the repository
// holds no tasks at all. render.List opens with a blank line, which is right
// above a tree and wrong above nothing, so this case never reaches it.
const emptyBoard = "No tasks to show."

func newListCmd(e *env) *cobra.Command {
	var all bool

	cmd := &cobra.Command{
		Use:   "list",
		Short: "Print the task tree",
		Long: "Print every open task as a tree, grouped by category.\n\n" +
			"Closed tasks are hidden unless --all is given.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runList(e, all)
		},
	}
	cmd.Flags().BoolVar(&all, "all", false, "include closed tasks, and mark pending ones")

	return cmd
}

func runList(e *env, all bool) error {
	a, err := app.Open(e.dir)
	if err != nil {
		return err
	}
	defer a.Close()

	board := a.Board()
	opts := render.Options{Color: e.color()}

	if len(board.Tasks) == 0 {
		// Dimmed, like every other aside tasker prints.
		fmt.Fprintln(e.stdout, render.NewStyles(opts.Color).Count(emptyBoard))
		return nil
	}

	if all {
		fmt.Fprint(e.stdout, render.ListAll(board, opts))
	} else {
		fmt.Fprint(e.stdout, render.List(board, opts))
	}
	return nil
}
