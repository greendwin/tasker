package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

var errCleanupCannotAsk = errors.New("tasker: not on a terminal: use --yes to clean these up")

func newCleanupCmd(e *env) *cobra.Command {
	var closed, yes bool
	cmd := &cobra.Command{
		Use:   "cleanup [<hash>...] | --closed [<n>d] --type <types>",
		Short: "Show what takes the space on this machine, and delete files",
		Long: "Alone, show what the board and its files take in git, by type, and the largest\n" +
			"files. That only reports. Sizes are what git takes on disk, compressed; content\n" +
			"on several tasks counts once.\n\n" +
			"With hashes, delete these files, also those on open tasks. 4 characters of a\n" +
			"hash are enough when no other file's starts the same.\n\n" +
			"With --closed and --type, delete the files of these types that only closed tasks\n" +
			"have. An age such as 30d takes only those closed, and attached, more than 30 days\n" +
			"ago.\n\n" +
			"It lists the files and asks before it deletes them. The tasks keep a record that\n" +
			"the files were there. It never contacts a remote: the next tasker sync deletes\n" +
			"the files there.",
		Example: "  tasker cleanup\n" +
			"  tasker cleanup 9523e52\n" +
			"  tasker cleanup --closed 30d --type png,log",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := cleanupChoice(closed, flagValues(cmd, "type"), cmd.Flags().Changed("type"), args)
			if err != nil {
				return err
			}
			if c.Closed || len(c.Hashes) > 0 {
				return runCleanup(e, cmd.InOrStdin(), c, yes)
			}
			if yes {
				return errors.New("tasker: --yes goes with the files to clean up: give hashes, or --closed and --type")
			}
			return withApp(e, func(a *app.App) error {
				r, err := a.CleanupReport()
				if err != nil {
					return err
				}
				fmt.Fprint(e.stdout, render.CleanupReport(r, render.Options{Color: e.color()}))
				return nil
			})
		},
		ValidArgsFunction: func(*cobra.Command, []string, string) ([]cobra.Completion, cobra.ShellCompDirective) {
			return nil, noFileNames
		},
	}
	cmd.Flags().BoolVar(&closed, "closed", false, "delete files that only closed tasks have; an age such as 30d may follow")
	cmd.Flags().StringArray("type", nil, "with --closed, the types to delete: endings such as png,log, none, or all")
	cmd.Flags().BoolVar(&yes, "yes", false, "do not ask")
	completeFlag(cmd, "type", e.completeFileTypes)
	return cmd
}

// cleanupChoice checks the flags; args are hashes, or an age with --closed.
func cleanupChoice(closed bool, types []string, typed bool, args []string) (task.CleanupChoice, error) {
	c := task.CleanupChoice{Closed: closed}
	fail := func(text string) (task.CleanupChoice, error) {
		return task.CleanupChoice{}, errors.New("tasker: " + text)
	}
	if !closed {
		if typed {
			return fail("--type goes with --closed")
		}
		c.Hashes = args
		return c, nil
	}
	if !typed {
		return fail("--closed needs --type: give endings such as png,log, or all")
	}
	var err error
	if c.Types, err = fileTypes(types); err != nil {
		return task.CleanupChoice{}, err
	}
	if len(args) > 1 {
		return fail("--closed takes one age, such as 30d")
	}
	if len(args) == 1 {
		if c.OlderThan, err = parseAge(args[0]); err != nil {
			return task.CleanupChoice{}, err
		}
	}
	return c, nil
}

// fileTypes is the types that --type names, nil for all.
func fileTypes(values []string) ([]string, error) {
	var out []string
	for _, v := range splitLabels(values) {
		v = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(v), "."))
		if v == "all" {
			return nil, nil
		}
		if v != "" {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("tasker: --type needs endings such as png,log, or all")
	}
	return out, nil
}

var ageForm = regexp.MustCompile(`^[0-9]+d$`)

func parseAge(s string) (time.Duration, error) {
	const day = 24 * time.Hour
	days, err := strconv.ParseInt(strings.TrimSuffix(s, "d"), 10, 64)
	if !ageForm.MatchString(s) || err != nil || days > int64(1<<63-1)/int64(day) {
		return 0, fmt.Errorf("tasker: %q is not an age: --closed takes days, such as 30d, and no hashes", s)
	}
	return time.Duration(days) * day, nil
}

// runCleanup lists the files of c, asks, and deletes them. The board is closed
// while it asks, and Cleanup checks the files again.
func runCleanup(e *env, stdin io.Reader, c task.CleanupChoice, yes bool) error {
	var plan task.CleanupPlan
	err := withApp(e, func(a *app.App) (err error) {
		plan, err = a.PlanCleanup(c)
		return err
	})
	if err != nil {
		return err
	}
	o := render.Options{Color: e.color()}
	if len(plan.Files) == 0 {
		text := "Nothing to clean up.\n"
		if plan.Leftover > 0 {
			if _, err := cleanUp(e, plan); err != nil {
				return err
			}
			text = render.CleanupFinished(plan.Leftover)
		}
		fmt.Fprint(e.stdout, text+render.CleanupSkipped(plan.Skipped))
		return nil
	}

	fmt.Fprint(e.stdout, render.CleanupPlan(plan, o)+render.CleanupSkipped(plan.Skipped))
	if !yes {
		if !e.stdinIsTerminal(stdin) || !e.isTerminal(e.stdout) {
			return errCleanupCannotAsk
		}
		fmt.Fprint(e.stdout, "Clean up? [y/N] ")
		answer, err := bufio.NewReader(stdin).ReadString('\n')
		if a := strings.ToLower(strings.TrimSpace(answer)); err != nil || a != "y" && a != "yes" {
			if err != nil {
				fmt.Fprintln(e.stdout) // the answer did not end the line
			}
			fmt.Fprintln(e.stdout, "Nothing was cleaned up.")
			return errRefused
		}
	}
	left, err := cleanUp(e, plan)
	fmt.Fprint(e.stdout, render.CleanupLeft(left))
	if err != nil {
		return err
	}
	done := without(plan.Files, left)
	if len(done) == 0 {
		fmt.Fprintln(e.stdout, "Nothing was cleaned up.")
		return errRefused
	}
	fmt.Fprint(e.stdout, render.CleanupDone(done)+"git gives the space back at a later git gc.\n")
	if plan.HasRemote {
		fmt.Fprint(e.stdout, howTo(render.NewStyles(e.color()), "delete them on the remote too", "tasker sync"))
	}
	return nil
}

// cleanUp cleans up the files of p as one command. When the marks landed and
// the refs stayed, the command is still a step of the journal.
func cleanUp(e *env, p task.CleanupPlan) (left []task.CleanupFile, err error) {
	var kept *app.NotDroppedError
	err = withApp(e, func(a *app.App) error {
		return e.command(a, func() (render.Summary, error) {
			var err error
			if left, err = a.Cleanup(p); err != nil && !errors.As(err, &kept) {
				return render.Summary{}, err
			}
			s := render.Summary{Verb: "cleanup"}
			for _, f := range without(p.Files, left) {
				for _, t := range f.Tickets {
					if !slices.ContainsFunc(s.Named, func(n *task.Task) bool { return n.ID == t.ID }) {
						s.Named = append(s.Named, t)
					}
				}
			}
			return s, nil
		})
	})
	if err == nil && kept != nil {
		err = kept
	}
	return left, err
}

// without is files but for those in left.
func without(files, left []task.CleanupFile) []task.CleanupFile {
	return slices.DeleteFunc(slices.Clone(files), func(f task.CleanupFile) bool {
		return slices.ContainsFunc(left, func(l task.CleanupFile) bool { return l.Hash == f.Hash })
	})
}
