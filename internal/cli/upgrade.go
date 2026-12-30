package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/superpowers"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

func newUpgradeCmd(e *env) *cobra.Command {
	var copyRefs, moveRefs bool
	cmd := &cobra.Command{
		Use:   "upgrade",
		Short: "Import git-bug tickets, .tasker/ and superpowers files onto the board",
		Long: "Import this repository's git-bug tickets (refs/bugs) and identities\n" +
			"(refs/identities) onto the board, refs/tasker/data, with their history and\n" +
			"authors. Each ticket becomes a story.\n\n" +
			"--copy keeps refs/bugs as it is, for git-bug to go on using. --move merges\n" +
			"the tickets fetched from remotes first, then deletes refs/bugs,\n" +
			"refs/identities and their remote-tracking refs, after keeping a backup\n" +
			"bundle of them in <gitdir>/tasker/. With neither, upgrade asks.\n\n" +
			"Then mcp-tasker's .tasker/ tree, when there is one, is imported once: one task per\n" +
			"old task, with its title, description, status, parent and order; open tasks get\n" +
			"aliases, and a table maps each old id to its task. .tasker/ is left as it is; a\n" +
			"later run imports nothing and prints the table again.\n\n" +
			"Then, as a step that asks nothing, unfinished superpowers specs and\n" +
			"plans (docs/superpowers/specs and plans, not their done/ folders) that no\n" +
			"task cites by file name become stories and plan tasks, and open tasks citing\n" +
			"a file get the spec or plan label. No file is changed.\n\n" +
			"Run it again at any time: tickets and files already on the board are skipped.",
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
	// Upgrade is where the tickets get imported, so it never hints at them,
	// whichever step opens the board.
	e.noTicketHint = true
	local, trackingOnly, identities, err := app.CountTickets(e.dir)
	if err != nil {
		return err
	}
	if local+trackingOnly+identities == 0 {
		// Nothing is imported, but a 0.5 staging ref still goes and the
		// outdated refs are still named.
		res, err := app.Import(e.dir, gitbug.ImportCopy)
		printStagingRemoved(e, res)
		if err != nil {
			return err
		}
		fmt.Fprintln(e.stdout, "No git-bug tickets to import.")
		printOutdated(e, res)
		// A rerun after an import whose heal never ran still heals; nothing
		// was imported now, so a failure does not claim a landed import.
		if err := saveAliases(e); err != nil {
			return err
		}
		return runLaterSteps(e)
	}

	mode := gitbug.ImportCopy
	switch {
	case moveRefs:
		mode = gitbug.ImportMove
	case copyRefs:
	case !e.stdinIsTerminal(stdin):
		// An earlier run's import may still lack its heal.
		healErr := saveAliases(e)
		return errors.Join(errCannotAsk, healErr)
	default:
		fmt.Fprint(e.stdout, copyOrMovePrompt(local, trackingOnly, identities))
		answer, _ := bufio.NewReader(stdin).ReadString('\n')
		switch strings.ToLower(strings.TrimSpace(answer)) {
		case "c":
		case "m":
			mode = gitbug.ImportMove
		default:
			fmt.Fprintln(e.stdout, "Nothing imported.")
			// An earlier run's import may still lack its heal.
			if err := saveAliases(e); err != nil {
				return err
			}
			return runLaterSteps(e)
		}
	}

	res, err := app.Import(e.dir, mode)
	if err != nil && !errors.Is(err, gitbug.ErrImportChanged) {
		// What the import did before it failed still happened.
		printStagingRemoved(e, res)
		if res.Tickets+res.Identities > 0 {
			printImported(e, res)
		}
		if res.Tickets > 0 {
			// The tickets are on the board: their aliases still get saved.
			err = errors.Join(err, healAfterImport(e))
		}
		return err
	}
	printImport(e, res)
	healErr := healAfterImport(e)
	if err != nil {
		// printImport listed the changed tickets already.
		err = fmt.Errorf("%w.\n%s", gitbug.ErrImportChanged, gitbug.ImportChangedAdvice)
	}
	if err = errors.Join(err, healErr); err != nil {
		return err
	}
	return runLaterSteps(e)
}

// runLaterSteps runs the steps that follow the git-bug one, which ask
// nothing: the .tasker/ import, then the superpowers import. It stops at the
// first error, so a malformed .tasker/ keeps the superpowers step from running.
// The hint to file the stories they made comes last, once for both.
func runLaterSteps(e *env) error {
	dot, err := runDotTasker(e)
	super := false
	if err == nil {
		super, err = runSuperpowers(e)
	}
	if dot || super {
		fmt.Fprint(e.stdout, howTo(render.NewStyles(e.color()), "file the new stories in a category",
			"tasker move <ref> --cat <category>"))
	}
	return err
}

// runDotTasker is upgrade's .tasker/ step: it imports mcp-tasker's tree onto
// the board in one "tasker: upgrade .tasker" commit and prints the old-id
// table. With no .tasker/ the board is not even opened; on a rerun nothing is
// written, no commit, and the table still prints.
// stories is whether it made any.
func runDotTasker(e *env) (stories bool, err error) {
	root, err := app.RepoRoot(e.dir)
	if err != nil {
		return false, err
	}
	if info, serr := os.Stat(filepath.Join(root, ".tasker")); serr != nil || !info.IsDir() {
		fmt.Fprintln(e.stdout, "No .tasker/ to import.")
		return false, nil
	}
	a, err := e.open()
	if err != nil {
		return false, err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()
	var res app.TaskerResult
	err = e.command(a, func() (render.Summary, error) {
		var err error
		if res, err = a.ImportTasker(root); err != nil {
			return render.Summary{}, err
		}
		if !res.Found || res.Already {
			return render.Summary{}, nil
		}
		return render.Summary{Verb: "upgrade", Words: []string{".tasker"}}, nil
	})
	if err != nil {
		return false, err
	}
	printDotTasker(e, res)
	return len(res.Stories) > 0, nil
}

// printDotTasker is the report of the .tasker/ step: the count line and
// one line per old task with the task it became.
// A rerun that finds old tasks the board lacks names them.
func printDotTasker(e *env, res app.TaskerResult) {
	if !res.Found {
		fmt.Fprintln(e.stdout, "No .tasker/ to import.")
		return
	}
	if len(res.Missing) > 0 {
		verb := "are"
		if len(res.Rows) == 1 {
			verb = "is"
		}
		lacks := "are"
		if len(res.Missing) == 1 {
			lacks = "is"
		}
		fmt.Fprintf(e.stdout, ".tasker: the import is incomplete: %s %s on the board, %d %s not: %s. Nothing changed.\n",
			count(len(res.Rows), "task"), verb, len(res.Missing), lacks, strings.Join(res.Missing, ", "))
		fmt.Fprintln(e.stdout, "  Left out by an interrupted import, or changed in .tasker/ or on the board since.")
		fmt.Fprintln(e.stdout, "  tasker upgrade does not add them: create the ones you need with tasker new.")
	} else if res.Already {
		fmt.Fprintf(e.stdout, ".tasker: already imported (%s), nothing changed.\n", count(len(res.Rows), "task"))
	} else {
		fmt.Fprintf(e.stdout, ".tasker: imported %s (%d open).\n", count(len(res.Rows), "task"), res.Open)
	}
	for _, r := range res.Rows {
		fmt.Fprintf(e.stdout, "  %s%s \u2192 %s %s\n", strings.Repeat("  ", r.Depth), r.OldID, render.Ref(r.Task), render.StripControl(r.Task.Title))
	}
	for _, t := range res.PulledBack {
		fmt.Fprintf(e.stdout, "  %s %s: recorded ahead of its subtasks, now %s\n", render.Ref(t), render.StripControl(t.Title), t.Status)
	}
}

// runSuperpowers is upgrade's last step: it imports the repository's
// unfinished superpowers specs and plans no task cites, labels the open
// tasks citing files, in one "tasker: upgrade superpowers" commit, and
// reports what it did. Nothing written, no commit.
// stories is whether it made any.
func runSuperpowers(e *env) (stories bool, err error) {
	root, err := app.RepoRoot(e.dir)
	if err != nil {
		return false, err
	}
	if docs, err := superpowers.Read(root); err != nil || !docs.Found {
		if err == nil {
			// Without superpowers docs nothing is written: the board is
			// not even opened.
			fmt.Fprintln(e.stdout, "No superpowers specs or plans.")
		}
		return false, err
	}
	a, err := e.open()
	if err != nil {
		return false, err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()
	var res app.SuperpowersResult
	err = e.command(a, func() (render.Summary, error) {
		var err error
		if res, err = a.ImportSuperpowers(root); err != nil {
			return render.Summary{}, err
		}
		created := append(append([]*task.Task{}, res.Stories...), res.Plans...)
		if len(created)+len(res.Labelled) == 0 {
			return render.Summary{}, nil
		}
		var also []render.SummaryGroup
		if len(created) > 0 {
			also = append(also, render.SummaryGroup{Label: "created", Tasks: created})
		}
		if len(res.Labelled) > 0 {
			also = append(also, render.SummaryGroup{Label: "labelled", Tasks: res.Labelled})
		}
		return render.Summary{Verb: "upgrade", Words: []string{"superpowers"}, Also: also}, nil
	})
	if err != nil {
		return false, err
	}
	printSuperpowers(e, a.Board(), res)
	return len(res.Stories) > 0, nil
}

// printSuperpowers is the report of the superpowers step, each line only
// when it applies.
func printSuperpowers(e *env, b *task.Board, res app.SuperpowersResult) {
	if !res.Found {
		fmt.Fprintln(e.stdout, "No superpowers specs or plans.")
		return
	}
	made := len(res.Stories) + len(res.Plans)
	switch {
	case made == 0 && len(res.Labelled) == 0 && res.Cited == 0:
		fmt.Fprintln(e.stdout, "Superpowers: nothing to import.")
	case made == 0 && len(res.Labelled) == 0:
		fmt.Fprintf(e.stdout, "Superpowers: nothing to import (%s already on the board).\n", count(res.Cited, "file"))
	case made == 0:
		fmt.Fprintf(e.stdout, "Superpowers: labelled %s.\n", count(len(res.Labelled), "task"))
	default:
		line := "Superpowers: created " + count(len(res.Stories), "story", "stories") + " and " + count(len(res.Plans), "plan task")
		if len(res.Labelled) > 0 {
			line += ", labelled " + count(len(res.Labelled), "task")
		}
		fmt.Fprintln(e.stdout, line+".")
	}
	for _, t := range res.Stories {
		fmt.Fprintf(e.stdout, "  new story %s %s\n", render.Ref(t), render.StripControl(t.Title))
	}
	for _, t := range res.Plans {
		parent := t.ParentID
		if p := b.Tasks[t.ParentID]; p != nil {
			parent = render.Ref(p)
		}
		fmt.Fprintf(e.stdout, "  new plan task %s %s under %s\n", render.Ref(t), render.StripControl(t.Title), parent)
	}
	for _, t := range res.Labelled {
		var tags []string
		for _, l := range []string{"spec", "plan"} {
			if slices.Contains(t.Labels, l) {
				tags = append(tags, "#"+l)
			}
		}
		fmt.Fprintf(e.stdout, "  labelled %s %s\n", render.Ref(t), strings.Join(tags, " "))
	}
	if len(res.FromDone) > 0 {
		fmt.Fprintf(e.stdout, "Plans whose spec is in done/: %s\n", strings.Join(res.FromDone, ", "))
	}
	if len(res.NoSpec) > 0 {
		fmt.Fprintf(e.stdout, "Plans with no spec file: %s\n", strings.Join(res.NoSpec, ", "))
	}
	if len(res.Skipped) > 0 {
		// Quoted, so a space or an invisible character in a name shows.
		quoted := make([]string, len(res.Skipped))
		for i, name := range res.Skipped {
			quoted[i] = strconv.Quote(name)
		}
		fmt.Fprintf(e.stdout, "Skipped (tasker cannot cite these file names): %s\n", strings.Join(quoted, ", "))
	}
}

// copyOrMovePrompt asks copy or move for what the repository holds. Tickets
// only fetched from a remote are imported by a move alone, so the question
// says so: with nothing else, copy imports nothing.
func copyOrMovePrompt(local, trackingOnly, identities int) string {
	fetched := "them"
	if trackingOnly == 1 {
		fetched = "it"
	}
	if local+identities == 0 {
		return fmt.Sprintf("%s only fetched from a remote: copy imports nothing; move merges %s, imports %s and deletes refs/bugs afterwards. Copy or move? [c/m/q] ", count(trackingOnly, "git-bug ticket"), fetched, fetched)
	}
	pronoun := "them"
	if local+identities == 1 {
		pronoun = "it"
	}
	question := fmt.Sprintf("Copy %s onto the board and keep refs/bugs, or move %s (delete refs/bugs afterwards)? [c/m/q] ", importSubject(local, identities), pronoun)
	if trackingOnly == 0 {
		return question
	}
	return fmt.Sprintf("%s only fetched from a remote: move merges and imports %s; copy leaves %s out.\n", count(trackingOnly, "git-bug ticket"), fetched, fetched) + question
}

// importSubject is what the prompt offers to copy: the tickets and the
// identities, each only when there are some.
func importSubject(tickets, identities int) string {
	switch {
	case identities == 0:
		return count(tickets, "git-bug ticket")
	case tickets == 0:
		return count(identities, "identity", "identities")
	}
	return count(tickets, "git-bug ticket") + " and " + count(identities, "identity", "identities")
}

var errCannotAsk = errors.New("tasker: upgrade cannot ask here; run it with --copy (keep refs/bugs) or --move (delete refs/bugs)")

// healAfterImport is saveAliases for upgrade, which ends every run with a
// heal: a failure says that the import landed and a rerun finishes it.
func healAfterImport(e *env) error {
	if err := saveAliases(e); err != nil {
		return fmt.Errorf("%w\nThe import landed; run tasker upgrade again once this is fixed, to save the new tasks' aliases.", err)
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
	printImported(e, res)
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
		if len(res.EarlierBackups) > 0 {
			fmt.Fprintf(e.stdout, "Earlier backups beside it: %s\n", strings.Join(res.EarlierBackups, ", "))
		}
	}
	printOutdated(e, res)
}

// printImported is the "Imported ..." line of res.
func printImported(e *env, res gitbug.ImportResult) {
	imported := count(res.Tickets, "ticket") + " and " + count(res.Identities, "identity", "identities")
	if res.Already > 0 {
		fmt.Fprintf(e.stdout, "Imported %s (%d already on the board).\n", imported, res.Already)
	} else {
		fmt.Fprintf(e.stdout, "Imported %s.\n", imported)
	}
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
