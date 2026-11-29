package cli

import (
	"fmt"
	"strings"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

// emptyBoard is what tasker prints in place of a tree that would have no
// rows in it. render.List opens with a blank line, which is right above a
// tree and wrong above nothing — and "I have tasks, you showed me a blank
// line" is the same defect whether the repository is empty or every task in
// it is filtered out.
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

// runList is the pattern every later command follows: open the repository,
// do the work, and let the deferred Close report its own failure. Closing
// persists git-bug's on-disk cache index, so a dropped error here would exit
// 0 over a stale index — harmless to lose for a read, and not for a write.
// The named return is what lets Close speak without displacing a real error.
func runList(e *env, all bool) (err error) {
	a, err := app.Open(e.dir)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()

	fmt.Fprint(e.stdout, listText(a.Board(), all, render.Options{Color: e.color()}))
	return nil
}

// listText is the whole output of one `tasker list`: the tree, or the empty
// notice when the tree holds no rows.
//
// Emptiness is read off the rendering rather than off the board, because
// which tasks reach the screen is the renderer's decision: without --all it
// hides closed tasks, and a board of nothing but closed tasks renders to the
// single leading blank line that render.List always opens with. Every row
// carries a ref, so whitespace-only output means no row at all.
func listText(board *task.Board, all bool, opts render.Options) string {
	// The tree is rendered once. Rendering List and then overwriting it with
	// ListAll drew every row of a --all listing twice, the first time only to
	// throw the result away.
	var out string
	if all {
		out = render.ListAll(board, opts)
	} else {
		out = render.List(board, opts)
	}
	if strings.TrimSpace(out) != "" {
		return out
	}
	// Dimmed, like every other aside tasker prints. The newline stays
	// outside the styling so the line ends with no dangling escape.
	return render.NewStyles(opts.Color).Count(emptyBoard) + "\n"
}
