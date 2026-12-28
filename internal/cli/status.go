package cli

import (
	"errors"
	"fmt"
	"strings"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

// errRefused is the error a command returns when it has already printed the
// whole refusal itself. Run recognises it, exits 1 and prints nothing more: the
// one-line "tasker: ..." form cannot carry a list of subtasks, and printing
// both would say the same thing twice.
var errRefused = errors.New("tasker: refused")

// verb is one of the five status commands: the status it sets, and the words it
// reports with. Keeping them in one table is what keeps `tasker done` and
// `tasker cancel` the same command with different vocabulary.
type verb struct {
	name  string
	short string
	// aliases are other names the command answers to, kept out of the
	// command list: reopen is reset's old name.
	aliases []string
	// target is the status the named tasks end up in.
	target task.Status
	// changed is the action word for a task the command moved.
	changed string
	// fromDone is the action word for a task that was done; empty means
	// changed. Restarting finished work is worth saying out loud.
	fromDone string
	// already is the action word for a task found in target already.
	already string
	// forcible is whether the command offers --force: closing a task with
	// open subtasks needs it, and reset uses it to reset the subtasks too.
	forcible bool
	// forceHelp is the --force flag's help line.
	forceHelp string
	// forceLong is what the long help says --force does.
	forceLong string
	// rev is whether the command offers --rev, which adds every task
	// awaiting review to the refs given.
	rev bool
	// reopens is whether the command is mostly given closed tasks, so that
	// Tab offers them too.
	reopens bool
	// refusal words the refusal over those subtasks. Only open work blocks a
	// review; work in review blocks the others too.
	refusal render.Refusal
}

// action is the word the headline reads with for a task that was in from.
func (v verb) action(from task.Status) string {
	switch {
	case from == v.target:
		return v.already
	case from == task.StatusDone && v.fromDone != "":
		return v.fromDone
	default:
		return v.changed
	}
}

var verbs = []verb{
	{
		name: "start", short: "Mark tasks as in progress",
		target: task.StatusInProgress, changed: "started", fromDone: "restarted",
		already: "was already started",
	},
	{
		name: "review", short: "Mark tasks as awaiting review",
		target: task.StatusInReview, changed: "marked for review",
		already: "was already in review", forcible: true, refusal: render.Refusal{Do: "Review", Open: "open"},
		forceHelp: "move the open subtasks to review too",
		forceLong: "A task with open subtasks is refused unless --force is given, which\nmoves those subtasks to review too.",
	},
	{
		name: "reset", aliases: []string{"reopen"}, short: "Reset tasks to pending",
		target: task.StatusPending, changed: "reset to pending", reopens: true,
		already: "was already pending", forcible: true,
		forceHelp: "reset the subtasks to pending too",
		forceLong: "With --force the subtasks are reset to pending too.",
	},
	{
		name: "done", short: "Mark tasks as finished",
		target: task.StatusDone, changed: "finished",
		already: "was already finished", forcible: true, refusal: render.Refusal{Do: "Finish", Open: "unfinished"}, rev: true,
		forceHelp: carryHelp, forceLong: carryLong,
	},
	{
		name: "cancel", short: "Mark tasks as cancelled",
		target: task.StatusCancelled, changed: "cancelled",
		already: "was already cancelled", forcible: true, refusal: render.Refusal{Do: "Cancel", Open: "unfinished"},
		forceHelp: carryHelp, forceLong: carryLong,
	},
}

const (
	carryHelp = "carry the unfinished subtasks with it"
	carryLong = "A task with unfinished subtasks is refused unless --force is given, which\n" +
		"carries those subtasks with it."
)

// newStatusCmds builds the five status commands, which differ only by the row
// of the table above.
func newStatusCmds(e *env) []*cobra.Command {
	out := make([]*cobra.Command, 0, len(verbs))
	for _, v := range verbs {
		var force, rev bool

		long := v.short + ".\n\n" +
			"Each <ref> is an alias, a task id, an unambiguous id prefix, or alias/id\n" +
			"as view prints it. A parent closes only when you close it; work picked\n" +
			"back up beneath a closed or reviewed parent pulls it back to match, and\n" +
			"the parent returns to review once nothing beneath it is open."
		if v.forcible {
			long += "\n\n" + v.forceLong
		}
		args := cobra.MinimumNArgs(1)
		if v.rev {
			long += "\n\nWith --rev every task awaiting review is finished too, and <ref> may be\n" +
				"left out."
			args = func(cmd *cobra.Command, a []string) error {
				if rev {
					return nil
				}
				return cobra.MinimumNArgs(1)(cmd, a)
			}
		}

		use := v.name + " <ref>..."
		if v.rev {
			use = v.name + " [<ref>...] [--rev]"
		}
		cmd := &cobra.Command{
			Use:               use,
			Aliases:           v.aliases,
			Short:             v.short,
			Long:              long,
			Args:              args,
			ValidArgsFunction: e.completeRefs(0),
			RunE: func(cmd *cobra.Command, args []string) error {
				return runStatus(e, v, args, force, rev)
			},
		}
		if v.reopens {
			cmd.ValidArgsFunction = e.completeAnyRefs
		}
		if v.rev {
			cmd.Flags().BoolVar(&rev, "rev", false, "also finish every task awaiting review")
		}
		if v.forcible {
			cmd.Flags().BoolVar(&force, "force", false, v.forceHelp)
		}
		out = append(out, cmd)
	}
	return out
}

// runStatus is the body all five verbs share: validate every reference, apply
// them with one call, and print the headlines (see printHeadlines) followed by a
// single tree covering everything the run touched. With rev, every task in
// review joins the named ones, after them and each once.
func runStatus(e *env, v verb, refs []string, force, rev bool) (err error) {
	a, err := e.open()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()

	return e.command(a, func() (render.Summary, error) {
		return statusRun(e, a, v, refs, force, rev)
	})
}

// statusRun is runStatus inside its command: the summary names what was
// done, the tasks the user named and, apart, the ones written without being
// named.
func statusRun(e *env, a *app.App, v verb, refs []string, force, rev bool) (render.Summary, error) {
	o := render.Options{Color: e.color()}
	none := render.Summary{}

	// Every reference is checked before the first write. A run that is going
	// to be refused has to be refused whole: checking as it went would leave
	// the references before the refusal already written.
	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		t, rerr := resolve(a.Board(), ref)
		if rerr != nil {
			return none, rerr
		}
		ids = append(ids, t.ID)
	}
	if rev {
		given := setOf(ids)
		for _, t := range inReview(a.Board()) {
			if !given[t.ID] {
				ids = append(ids, t.ID)
			}
		}
		if len(ids) == 0 {
			fmt.Fprint(e.stdout, render.NewStyles(o.Color).Count(noReview)+"\n")
			return none, nil
		}
	}
	if cerr := a.CheckStatuses(ids, v.target, force); cerr != nil {
		var needsForce *app.NeedsForceError
		if !errors.As(cerr, &needsForce) {
			return none, cerr
		}
		// The refusal lands on stderr, so it is stderr that decides
		// whether it is painted: the two streams are redirected apart.
		refusal := render.Options{Color: e.colorFor(e.stderr)}
		fmt.Fprint(e.stderr, render.OpenSubtasks(a.Board(), needsForce.Task, needsForce.Open, v.refusal, refusal))
		return none, errRefused
	}

	// What each named task looked like before the call: the headline names
	// the action by where it started, and the board is replaced by the write.
	before := make(map[string]task.Task, len(ids))
	namedTasks := make([]*task.Task, 0, len(ids))
	for _, id := range ids {
		prior := *a.Board().Tasks[id]
		before[id] = prior
		namedTasks = append(namedTasks, &prior)
	}

	written, writeErr := a.SetStatuses(ids, v.target, force)
	changed := make([]string, 0, len(written))
	for _, t := range written {
		changed = append(changed, t.ID)
	}
	wrote := setOf(changed)

	// Each named task is reported once, whether or not it moved. After a
	// failed write only the tasks that were written are reported: the rest
	// are not known to be at the target.
	var named []string
	var lines []headline
	headlined := make(map[string]bool, len(ids))
	for _, id := range ids {
		if headlined[id] || (writeErr != nil && !wrote[id]) {
			continue
		}
		headlined[id] = true
		prior := before[id]
		action := v.action(prior.Status)
		// A forced reset of a task already pending still resets its
		// subtasks; "was already pending" would undersell the run.
		if prior.Status == v.target && writtenBeneath(a.Board(), id, wrote) {
			action = "subtasks " + v.changed
		}
		named = append(named, id)
		lines = append(lines, headline{render.Headline(a.Board(), &prior, action, o), action == v.changed})
	}
	printed := printHeadlines(e, lines, writeErr)
	if readBackFailed(writeErr) {
		printAlsoWritten(e, a.Board(), v, written, named, o)
	}

	// A run that wrote nothing and named nothing has no tree to draw: a tree
	// of no tasks is still a leading blank line, which on an otherwise empty
	// stdout reads as output where there is none. The refusal is on stderr,
	// and stdout stays empty.
	if len(named)+len(changed) > 0 && !readBackFailed(writeErr) {
		o.Highlight = wrote
		printTree(e, a.Board(), tasksOf(a.Board(), named, changed), printed, o)
	}
	summary := render.Summary{Verb: v.name, Named: dedupe(namedTasks)}
	summary.Also = render.AlsoGroups(v.target, v.changed, notNamed(a.Board(), changed, ids))
	return summary, writeErr
}

// headline is one reported task's line. plain is whether it only says that
// the command did what it was asked, which the marked tree shows as well.
type headline struct {
	text  string
	plain bool
}

// printHeadlines prints the lines of the tasks a command named and reports
// whether it printed any. With several tasks a plain one is left out, unless
// the command failed: the lines then say how far it got.
func printHeadlines(e *env, lines []headline, err error) bool {
	printed := false
	for _, l := range lines {
		if len(lines) > 1 && l.plain && err == nil {
			continue
		}
		fmt.Fprint(e.stdout, l.text)
		printed = true
	}
	return printed
}

// printTree prints the tasks in context, set off by a blank line from the
// headlines above it, if there are any.
func printTree(e *env, b *task.Board, affected []*task.Task, below bool, o render.Options) {
	out := render.Context(b, affected, o)
	if !below {
		out = strings.TrimPrefix(out, "\n")
	}
	fmt.Fprint(e.stdout, out)
}

// printAlsoWritten prints a headline for each written task that was not
// named, saying what the write did to it: "pulled back" for an ancestor of a
// named task whose status was lowered, "back in review" for one a review or a
// close returned to review, the verb's own action otherwise (a
// subtask --force carried along, up or down). It stands in for the tree when the board could not be read back, so b is the
// board as it was before the write.
func printAlsoWritten(e *env, b *task.Board, v verb, written []*task.Task, named []string, o render.Options) {
	skip := setOf(named)
	above := map[string]bool{}
	for _, id := range named {
		for _, anc := range b.Ancestors(id) {
			above[anc.ID] = true
		}
	}
	for _, t := range dedupe(written) {
		if skip[t.ID] {
			continue
		}
		action := v.changed
		if prior := b.Tasks[t.ID]; prior != nil {
			action = v.action(prior.Status)
			switch {
			case above[t.ID] && t.Status.Rank() < prior.Status.Rank():
				action = "pulled back"
			case above[t.ID] && t.Status == task.StatusInReview:
				action = "back in review"
			}
		}
		fmt.Fprint(e.stdout, render.Headline(b, t, action, o))
	}
}

// dedupe is ts without a task already listed, by id. A user can name one task
// twice (by alias and by id): the commit subject and the headlines then list
// it once. It stays here, not in render.Summary, because the headlines use it
// too.
func dedupe(ts []*task.Task) []*task.Task {
	seen := make(map[string]bool, len(ts))
	var out []*task.Task
	for _, t := range ts {
		if !seen[t.ID] {
			seen[t.ID] = true
			out = append(out, t)
		}
	}
	return out
}

// notNamed reads the ids in changed that are not in named off the board.
func notNamed(b *task.Board, changed, named []string) []*task.Task {
	skip := setOf(named)
	var rest []string
	for _, id := range changed {
		if !skip[id] {
			rest = append(rest, id)
		}
	}
	return tasksOf(b, rest)
}

// writtenBeneath is whether any task below id was written.
func writtenBeneath(b *task.Board, id string, wrote map[string]bool) bool {
	for _, d := range b.Descendants(id) {
		if wrote[d.ID] {
			return true
		}
	}
	return false
}

// noReview is what --rev prints when no task awaits review.
const noReview = "No tasks awaiting review."

// inReview is every task awaiting review, in tree order.
func inReview(b *task.Board) []*task.Task {
	var out []*task.Task
	for _, r := range b.Roots {
		for _, t := range append([]*task.Task{r}, b.Descendants(r.ID)...) {
			if t.Status == task.StatusInReview {
				out = append(out, t)
			}
		}
	}
	return out
}

// tasksOf reads the given ids off the board once, in order and without
// repeats. The board is the one left after the last write, so a task named by
// two references, or changed as well as named, is one task here.
func tasksOf(b *task.Board, ids ...[]string) []*task.Task {
	seen := make(map[string]bool)

	var out []*task.Task
	for _, group := range ids {
		for _, id := range group {
			if t, ok := b.Tasks[id]; ok && !seen[id] {
				seen[id] = true
				out = append(out, t)
			}
		}
	}
	return out
}

func setOf(ids []string) map[string]bool {
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// readBackFailed reports whether err is a write that landed but whose board
// could not be read back: a command then prints headlines for what it set
// and draws no tree, since the tree would come off a stale board.
func readBackFailed(err error) bool {
	return errors.Is(err, app.ErrReadBack)
}

// writeFailedToo reports whether err, a failed read-back, has a write
// failure joined to it: the command then stopped part way, and only what it
// returns landed.
func writeFailedToo(err error) bool {
	joined, ok := err.(interface{ Unwrap() []error })
	if !ok {
		return false
	}
	for _, e := range joined.Unwrap() {
		if !errors.Is(e, app.ErrReadBack) {
			return true
		}
	}
	return false
}

// printPulledBack prints a headline for each ancestor a write pulled back.
func printPulledBack(e *env, b *task.Board, pulled []*task.Task, o render.Options) {
	for _, p := range dedupe(pulled) {
		fmt.Fprint(e.stdout, render.Headline(b, p, "pulled back", o))
	}
}
