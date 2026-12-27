package cli

import (
	"fmt"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/spf13/cobra"
)

func newCatCmd(e *env) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "cat",
		Short: "Create, rename, remove and list categories",
		Long: "Manage the categories that group root stories.\n\n" +
			"A <cat> is a category's name, any unambiguous prefix of it of three or\n" +
			"more characters, or its id. Assign stories with `tasker new --cat`,\n" +
			"`tasker add <cat> <title>` or `tasker move --cat`, and order categories\n" +
			"with `tasker order`.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}

	cmd.AddCommand(&cobra.Command{
		Use:   "new <name>",
		Short: "Create a category",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return withApp(e, func(a *app.App) error {
				return e.command(a, func() (render.Summary, error) {
					c, err := a.NewCategory(args[0])
					if readBackFailed(err) {
						// The category landed but cannot be read back: c is the
						// stand-in app made, named as stored.
						fmt.Fprintf(e.stdout, "Category %s created\n", c.Name)
						return render.Summary{Verb: "cat new", Words: []string{c.Name}}, err
					}
					if err != nil {
						return render.Summary{}, err
					}
					fmt.Fprintf(e.stdout, "Category %s created\n", c.Name)
					return render.Summary{Verb: "cat new", Words: []string{c.Name}}, nil
				})
			})
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:               "rename <cat> <name>",
		Short:             "Rename a category",
		Args:              cobra.ExactArgs(2),
		ValidArgsFunction: e.completeCategoryArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			return withApp(e, func(a *app.App) error {
				return e.command(a, func() (render.Summary, error) {
					none := render.Summary{}
					c, err := resolveCategory(a.Board(), args[0])
					if err != nil {
						return none, err
					}
					old := c.Name
					changed, err := a.RenameCategory(c.ID, args[1])
					if readBackFailed(err) {
						// The error is dropped on purpose: RenameCategory ran
						// this same check before writing, so it cannot fail
						// here; this is the name as stored.
						now, _ := app.CheckCategoryName(args[1])
						fmt.Fprintf(e.stdout, "Category %s renamed to %s\n", old, now)
						return render.Summary{Verb: "cat rename", Words: []string{old, now}}, err
					}
					if err != nil {
						return none, err
					}
					if !changed {
						fmt.Fprintf(e.stdout, "Category %s was already named that\n", old)
						return none, nil
					}
					now := a.Board().CategoryByID[c.ID].Name
					fmt.Fprintf(e.stdout, "Category %s renamed to %s\n", old, now)
					return render.Summary{Verb: "cat rename", Words: []string{old, now}}, nil
				})
			})
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "rm <cat>",
		Short: "Remove a category no story uses",
		Long: "Remove a category. It is refused while any story, open or closed, still\n" +
			"uses the category.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: e.completeCategoryArg,
		RunE: func(cmd *cobra.Command, args []string) error {
			return withApp(e, func(a *app.App) error {
				return e.command(a, func() (render.Summary, error) {
					none := render.Summary{}
					c, err := resolveCategory(a.Board(), args[0])
					if err != nil {
						return none, err
					}
					err = a.RemoveCategory(c.ID)
					if err != nil && !readBackFailed(err) {
						return none, err
					}
					fmt.Fprintf(e.stdout, "Category %s removed\n", c.Name)
					return render.Summary{Verb: "cat rm", Words: []string{c.Name}}, err
				})
			})
		},
	})

	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List categories in order with their story counts",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return withApp(e, func(a *app.App) error {
				fmt.Fprint(e.stdout, render.Categories(a.Board(), render.Options{Color: e.color()}))
				return nil
			})
		},
	})

	return cmd
}

// withApp opens the repository, runs fn against it and closes it again,
// keeping the first error.
func withApp(e *env, fn func(a *app.App) error) (err error) {
	a, err := e.open()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()
	return fn(a)
}
