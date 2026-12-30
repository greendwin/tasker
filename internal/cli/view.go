package cli

import (
	"fmt"

	"github.com/greendwin/tasker/internal/render"
	"github.com/spf13/cobra"
)

func newViewCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "view <ref>",
		Short: "Print one task in full",
		Long: "Print one task with its description, labels, images, subtasks\n" +
			"and comments.\n\n" +
			"<ref> is an alias, a task id, an unambiguous id prefix, or alias/id as\n" +
			"view prints it.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: e.completeRefs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runView(e, args[0])
		},
	}
}

// runView follows runList: the deferred Close reports its own failure through
// the named return, so a stale cache index never exits 0.
func runView(e *env, ref string) (err error) {
	a, err := e.open()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()

	t, err := lookup(a.Board(), ref)
	if err != nil {
		return err
	}

	fmt.Fprint(e.stdout, render.View(a.Board(), t, render.Options{Color: e.color(), ImageState: a.ImageState}))
	return nil
}
