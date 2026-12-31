package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/interrupt"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

var errCleanupCannotAsk = errors.New("tasker: not on a terminal: use --yes to clean these up")

func newCleanupCmd(e *env) *cobra.Command {
	var closed, unused, yes bool
	cmd := &cobra.Command{
		Use:   "cleanup [<hash>...] | --closed [<n>d] --type <types> | --unused [--type <types>]",
		Short: "Show what takes the space on this machine, and delete files",
		Long: "Alone, show what the board and its files take in git, by type, and the largest\n" +
			"files. That only reports. Sizes are what git takes on disk, compressed; content\n" +
			"on several tasks counts once.\n\n" +
			"With hashes, delete these files, also those on open tasks. 4 characters of a\n" +
			"hash are enough when no other file's starts the same. Files on no task go as\n" +
			"with --unused.\n\n" +
			"With --closed and --type, delete the files of these types that only closed tasks\n" +
			"have. An age such as 30d takes only those closed, and attached, more than 30 days\n" +
			"ago. The tasks keep a record that the files were there, and the next tasker sync\n" +
			"deletes them on the remote.\n\n" +
			"With --unused, delete the files that no task has, such as those taken off a task\n" +
			"or of a removed task: here, and at once on the remote that tasker sync uses. The\n" +
			"board must be the same there and here, so run tasker sync first. --type takes\n" +
			"only these types.\n\n" +
			"It lists the files and asks before it deletes them. Only files on no task, or a\n" +
			"hash not known here, make it contact the remote.",
		Example: "  tasker cleanup\n" +
			"  tasker cleanup 9523e52\n" +
			"  tasker cleanup --closed 30d --type png,log\n" +
			"  tasker cleanup --unused",
		Args: cobra.ArbitraryArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := cleanupChoice(closed, unused, flagValues(cmd, "type"), cmd.Flags().Changed("type"), args)
			if err != nil {
				return err
			}
			if c.Closed || c.Unused || len(c.Hashes) > 0 {
				return runCleanup(e, cmd.InOrStdin(), c, yes)
			}
			if yes {
				return errors.New("tasker: --yes goes with the files to clean up: give hashes, --closed and --type, or --unused")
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
	cmd.Flags().BoolVar(&unused, "unused", false, "delete files that no task has, on the remote too")
	cmd.Flags().StringArray("type", nil, "with --closed or --unused, the types to delete: endings such as png,log, none, or all")
	cmd.Flags().BoolVar(&yes, "yes", false, "do not ask")
	completeFlag(cmd, "type", e.completeFileTypes)
	return cmd
}

// cleanupChoice checks the flags; args are hashes, or an age with --closed.
func cleanupChoice(closed, unused bool, types []string, typed bool, args []string) (task.CleanupChoice, error) {
	c := task.CleanupChoice{Closed: closed, Unused: unused}
	fail := func(text string) (task.CleanupChoice, error) {
		return task.CleanupChoice{}, errors.New("tasker: " + text)
	}
	switch {
	case closed && unused:
		return fail("--closed and --unused do not go together")
	case unused && len(args) > 0:
		return fail("--unused takes no hashes and no age")
	case !closed && !unused && typed:
		return fail("--type goes with --closed or --unused")
	case !closed && !unused:
		c.Hashes = args
		return c, nil
	case unused && !typed:
		return c, nil
	case !typed:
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

// runCleanup lists the files of c, asks, and deletes them. No board is open
// while it asks or waits for a remote, and the files are checked again.
func runCleanup(e *env, stdin io.Reader, c task.CleanupChoice, yes bool) error {
	var plan task.CleanupPlan
	sig, err := withRemote(e, stdin, func(o gitbug.SyncOptions) (err error) {
		plan, err = app.PlanCleanupAsking(e.dir, e.open, c, o)
		return err
	})
	if sig != nil || errors.Is(err, gitbug.ErrSyncInterrupted) {
		return &exitStatusError{code: interrupt.ExitStatus(sig), err: gitbug.ErrSyncInterrupted}
	}
	if err != nil {
		return err
	}
	o := render.Options{Color: e.color()}
	stay := render.CleanupSkipped(plan.Skipped) + render.CleanupKept(plan)
	if len(plan.Files)+len(plan.Unused) == 0 {
		text := "Nothing to clean up.\n"
		if plan.Leftover > 0 {
			if _, err := cleanUp(e, plan); err != nil {
				return err
			}
			text = render.CleanupFinished(plan.Leftover)
		}
		fmt.Fprint(e.stdout, text+stay)
		return nil
	}

	fmt.Fprint(e.stdout, render.CleanupPlan(plan, o)+stay)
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

	// The files on no task go first: the marks of the others move the board,
	// which must still be the one of the remote.
	gone := 0
	if len(plan.Unused) > 0 {
		if gone, err = deleteUnused(e, stdin, plan); err != nil {
			return err
		}
	}
	var done []task.CleanupFile
	if len(plan.Files) > 0 || plan.Leftover > 0 {
		left, err := cleanUp(e, plan)
		fmt.Fprint(e.stdout, render.CleanupLeft(left))
		if err != nil {
			return err
		}
		if done = without(plan.Files, left); len(done) > 0 {
			fmt.Fprint(e.stdout, render.CleanupDone(done))
		}
	}
	if len(done)+gone == 0 {
		fmt.Fprintln(e.stdout, "Nothing was cleaned up.")
		return errRefused
	}
	fmt.Fprint(e.stdout, "git gives the space back at a later git gc.\n")
	if plan.HasRemote && len(done) > 0 {
		what := "delete them on the remote too"
		if gone > 0 {
			what = "delete the files of tasks on the remote too"
		}
		fmt.Fprint(e.stdout, howTo(render.NewStyles(e.color()), what, "tasker sync"))
	}
	return nil
}

// deleteUnused deletes the files of p that no task has, and says what went: n
// of them, there or here.
func deleteUnused(e *env, stdin io.Reader, p task.CleanupPlan) (n int, err error) {
	var gone app.UnusedGone
	sig, err := withRemote(e, stdin, func(o gitbug.SyncOptions) (err error) {
		gone, err = app.DeleteUnused(e.dir, e.open, p, o)
		return err
	})
	// Without a file gone here the error says what went on the remote.
	if err == nil || len(gone.Here) > 0 {
		fmt.Fprint(e.stdout, render.UnusedDone(p.Remote, gone.Remote, gone.Here, gone.Left))
	}
	if err == nil && sig != nil {
		err = errors.New("tasker: interrupted after the files on no task were deleted")
	}
	if sig != nil {
		err = &exitStatusError{code: interrupt.ExitStatus(sig), err: err}
	}
	return len(gone.Remote) + len(gone.Here), err
}

// withRemote calls fn with what it needs to contact a remote as tasker sync
// does: Ctrl+C stops it, and git may ask for a password. sig is the signal
// that came meanwhile.
func withRemote(e *env, stdin io.Reader, fn func(gitbug.SyncOptions) error) (sig os.Signal, err error) {
	defer interrupt.CallerExits()()
	ctx, got, stop := syncSignals()
	o := gitbug.SyncOptions{Stderr: e.stderr, Progress: e.isTerminal(e.stderr), Context: ctx}
	// Only a file goes to git as it is. Any other reader would be read ahead,
	// past the answer to the question.
	if f, ok := stdin.(*os.File); ok {
		o.Stdin = f
	}
	err = fn(o)
	stop()
	return got(), err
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
	if kept != nil {
		err = errors.Join(kept, err)
	}
	return left, err
}

// without is files but for those in left.
func without(files, left []task.CleanupFile) []task.CleanupFile {
	return slices.DeleteFunc(slices.Clone(files), func(f task.CleanupFile) bool {
		return slices.ContainsFunc(left, func(l task.CleanupFile) bool { return l.Hash == f.Hash })
	})
}
