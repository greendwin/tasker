package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/render"
	"github.com/spf13/cobra"
)

func newUpgradeCmd(e *env) *cobra.Command {
	var copyRefs, moveRefs bool
	cmd := &cobra.Command{
		Use:   "upgrade",
		Short: "Import git-bug tickets onto the board",
		Long: "Import this repository's git-bug tickets (refs/bugs) and identities\n" +
			"(refs/identities) onto the board, refs/tasker/data, with their history and\n" +
			"authors. Each ticket becomes a story.\n\n" +
			"--copy keeps refs/bugs as it is, for git-bug to go on using. --move merges\n" +
			"the tickets fetched from remotes first, then deletes refs/bugs,\n" +
			"refs/identities and their remote-tracking refs, after keeping a backup\n" +
			"bundle of them in <gitdir>/tasker/. With neither, upgrade asks.\n\n" +
			"Run it again at any time: tickets already on the board are skipped.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runUpgrade(e, cmd.InOrStdin(), copyRefs, moveRefs)
		},
	}
	cmd.Flags().BoolVar(&copyRefs, "copy", false, "import the tickets and keep refs/bugs")
	cmd.Flags().BoolVar(&moveRefs, "move", false, "import the tickets, then delete refs/bugs (a backup is kept)")
	cmd.MarkFlagsMutuallyExclusive("copy", "move")
	return cmd
}

func runUpgrade(e *env, stdin io.Reader, copyRefs, moveRefs bool) error {
	local, trackingOnly, identities, err := app.CountTickets(e.dir)
	if err != nil {
		return err
	}
	if local+trackingOnly+identities == 0 {
		// Nothing is imported, but a 0.5 staging ref still goes and the
		// outdated refs are still named.
		res, err := app.Import(e.dir, gitbug.ImportCopy)
		if err != nil {
			return err
		}
		printStagingRemoved(e, res)
		fmt.Fprintln(e.stdout, "No git-bug tickets to import.")
		printOutdated(e, res)
		return nil
	}

	mode := gitbug.ImportCopy
	switch {
	case moveRefs:
		mode = gitbug.ImportMove
	case copyRefs:
	case !stdinIsTerminal(stdin):
		return errors.New("tasker: upgrade cannot ask here; run it with --copy (keep refs/bugs) or --move (delete refs/bugs)")
	default:
		fmt.Fprintf(e.stdout, "Copy %s onto the board and keep refs/bugs, or move them (delete refs/bugs afterwards)? [c/m/q] ", count(local, "git-bug ticket"))
		answer, _ := bufio.NewReader(stdin).ReadString('\n')
		switch strings.ToLower(strings.TrimSpace(answer)) {
		case "c":
		case "m":
			mode = gitbug.ImportMove
		default:
			fmt.Fprintln(e.stdout, "Nothing imported.")
			return nil
		}
	}

	res, err := app.Import(e.dir, mode)
	if err != nil && !errors.Is(err, gitbug.ErrImportChanged) {
		return err
	}
	printImport(e, res)
	if res.Tickets > 0 {
		if herr := saveAliases(e); herr != nil {
			return herr
		}
	}
	if err != nil {
		// printImport listed the changed tickets already.
		return fmt.Errorf("%w.\n%s", gitbug.ErrImportChanged, gitbug.ImportChangedAdvice)
	}
	return nil
}

// saveAliases opens the board and lets the command's heal write the aliases
// the imported open tickets lack, in one "tasker: heal" commit, so they are
// addressable at once rather than at the next command. The command itself
// changes nothing, so it adds no commit of its own.
func saveAliases(e *env) (err error) {
	a, err := e.open()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()
	return e.command(a, func() (render.Summary, error) { return render.Summary{}, nil })
}

// printImport is the report of an import that ran, each line only when it
// applies.
func printImport(e *env, res gitbug.ImportResult) {
	printStagingRemoved(e, res)
	imported := count(res.Tickets, "ticket") + " and " + count(res.Identities, "identity", "identities")
	if res.Already > 0 {
		fmt.Fprintf(e.stdout, "Imported %s (%d already on the board).\n", imported, res.Already)
	} else {
		fmt.Fprintf(e.stdout, "Imported %s.\n", imported)
	}
	if len(res.Changed) > 0 {
		short := make([]string, len(res.Changed))
		for i, ref := range res.Changed {
			ns, id, _ := strings.Cut(ref, "/")
			short[i] = ns + "/" + id[:min(len(id), 7)]
		}
		fmt.Fprintf(e.stdout, "Kept as the board has them (changed in git-bug since an earlier import): %s\n", strings.Join(short, ", "))
	}
	if res.TrackingOnly > 0 {
		fmt.Fprintf(e.stdout, "Not imported: %s only fetched from a remote; run git bug pull, then tasker upgrade again.\n", count(res.TrackingOnly, "ticket"))
	}
	if res.Deleted {
		fmt.Fprintf(e.stdout, "Deleted refs/bugs and refs/identities; backup in %s.\n", res.Backup)
	}
	printOutdated(e, res)
}

func printStagingRemoved(e *env, res gitbug.ImportResult) {
	if res.StagingRemoved {
		fmt.Fprintln(e.stdout, "Removed refs/tasker/upgrade left by an earlier tasker upgrade.")
	}
}

func printOutdated(e *env, res gitbug.ImportResult) {
	if len(res.Outdated) > 0 {
		fmt.Fprintf(e.stdout, "Left as they are (git-bug's outdated id format): %s\n", strings.Join(res.Outdated, ", "))
	}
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
