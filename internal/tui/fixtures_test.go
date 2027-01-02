package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// fakeSource is a Source over hand-built boards: Board returns the current
// one, and each Reload moves on to the next of boards, or fails with err.
type fakeSource struct {
	boards  []*task.Board
	err     error
	ch      chan struct{}
	reloads int

	// calls logs every write, one line each. writeErr fails the write
	// numbered failAfter+1 (the first, by default). Each successful write
	// advances boards as Reload does.
	calls     []string
	writeErr  error
	failAfter int
	// noopLabels are tasks whose labels a write finds as asked, though the
	// board the TUI filtered by showed otherwise (another writer got there).
	noopLabels map[string]bool
	writeCount int
	// landedOnFail makes the failing write still advance boards: part of a
	// batch landed before the error, and the next board shows that part.
	landedOnFail bool

	// shown is what each SetStatusesOver was given. arrived is the board another
	// writer makes just before the next one.
	shown   [][]string
	arrived *task.Board

	// createdID is the task Create returns: it is looked up on the board the
	// write advances to, so it exists there as after a real write.
	createdID string

	// pulled is the ancestors Create and Move report as pulled back.
	pulled []*task.Task
	// landed is what SetStatuses, Order and OrderFront return, error or not.
	// createdOnFail is the task a failing Create still reports as made, as
	// the App's does when only the read-back failed.
	landed        []*task.Task
	createdOnFail *task.Task

	// newCategory is what NewCategory returns; it should exist on the board
	// the write advances to.
	newCategory *task.Category

	// checkMoveErr makes CheckMove refuse, keyed by the ref as passed.
	checkMoveErr map[string]error
	// unchanged makes Move and MoveToCategory report no change and Order
	// and OrderFront return no tasks; the calls are still logged.
	unchanged bool

	// commands counts the Command calls; summary is what the last one's fn
	// returned. commandWarning is the warning Command reports. outside logs
	// every write or check made while no Command was open.
	commands       int
	summary        render.Summary
	commandWarning string
	open           bool
	outside        []string
	// heal runs first in Command, as the real heal that may reload the board.
	heal func()
	// commandErr fails Command before its fn runs, as a failed heal does.
	commandErr error

	// step is what LastStep returns: the commits c1, c2, ... of the last
	// Command, one per write that landed. landedCommits counts them all.
	step          task.Step
	landedCommits int
	// reverts is what the next calls of Revert do, in order; with none left
	// each writes zz1. reverted logs the calls.
	reverts  []fakeRevert
	reverted []string

	// away is where files that are not here stand, by hash; every other one is
	// here. stateAsks counts the calls of FileState.
	away      map[string]task.FileState
	stateAsks int
	refreshes int
}

// cleanedOn is when every file of the fake that is cleaned up was.
var cleanedOn = time.Date(2026, 12, 31, 9, 0, 0, 0, time.Local)

// fakeRevert is one answer of Revert: what it returns and how many commits it
// makes.
type fakeRevert struct {
	rev     task.Reverted
	err     error
	commits int
}

// land adds n commits to the running command's step.
func (s *fakeSource) land(n int) {
	for range n {
		s.landedCommits++
		s.step.Commits = append(s.step.Commits, fmt.Sprintf("c%d", s.landedCommits))
	}
}

func (s *fakeSource) LastStep() task.Step { return s.step }

func (s *fakeSource) Revert(step task.Step, over int) (*task.Reverted, error) {
	line := strings.Join(step.Commits, " ")
	if over > 0 {
		line += fmt.Sprintf(" over %d", over)
	}
	s.reverted = append(s.reverted, line)
	if !s.open {
		s.outside = append(s.outside, "Revert "+line)
	}
	r := fakeRevert{rev: task.Reverted{Written: []string{idZZ1}}, commits: 1}
	if len(s.reverts) > 0 {
		r, s.reverts = s.reverts[0], s.reverts[1:]
	}
	s.land(r.commits)
	return &r.rev, r.err
}

// Command runs fn as the real source does, minus the board: it counts the
// call, keeps the summary, and reports commandWarning.
func (s *fakeSource) Command(fn func() (render.Summary, error)) (string, error) {
	s.commands++
	s.step = task.Step{}
	if s.commandErr != nil {
		return "", s.commandErr
	}
	if s.heal != nil {
		s.heal()
	}
	s.open = true
	defer func() { s.open = false }()
	summary, err := fn()
	s.summary = summary
	s.step.Subject = strings.TrimPrefix(firstLine(summary.Message()), "tasker: ")
	return s.commandWarning, err
}

// write logs line and applies the failure and board-advance rules.
func (s *fakeSource) write(line string) error {
	s.calls = append(s.calls, line)
	if !s.open {
		s.outside = append(s.outside, line)
	}
	s.writeCount++
	if s.writeErr != nil && s.writeCount == s.failAfter+1 {
		if s.landedOnFail || errors.Is(s.writeErr, task.ErrReadBack) {
			s.land(1)
		}
		if s.landedOnFail && len(s.boards) > 1 {
			s.boards = s.boards[1:]
		}
		return s.writeErr
	}
	s.land(1)
	if len(s.boards) > 1 {
		s.boards = s.boards[1:]
	}
	return nil
}

// refuseStub is the App's refusal of a write that names a stub: the same
// error, before anything is logged or written.
func (s *fakeSource) refuseStub(refs ...string) error {
	for _, ref := range refs {
		if t := s.Board().Tasks[ref]; t != nil && t.Unreadable != nil {
			return &task.UnreadableError{Task: t}
		}
	}
	return nil
}

func (s *fakeSource) Create(title, parentRef, description, cat string) (*task.Task, []*task.Task, error) {
	err := s.write(fmt.Sprintf("Create %q parent=%q cat=%q desc=%q", title, parentRef, cat, description))
	if err != nil {
		return s.createdOnFail, s.pulled, err
	}
	return s.Board().Tasks[s.createdID], s.pulled, nil
}

// SetStatuses refuses as app does: without force, a target with a descendant
// behind the target rank that is not itself a target is refused. A refusal is
// logged but is not a write.
func (s *fakeSource) SetStatuses(refs []string, st task.Status, force bool) ([]*task.Task, error) {
	if err := s.refuseStub(refs...); err != nil {
		return nil, err
	}
	line := fmt.Sprintf("SetStatuses %v %s force=%t", refs, st, force)
	if !force {
		isTarget := map[string]bool{}
		for _, r := range refs {
			isTarget[r] = true
		}
		for _, r := range refs {
			for _, d := range s.Board().Descendants(r) {
				if d.Status.Rank() < st.Rank() && !isTarget[d.ID] {
					s.calls = append(s.calls, line)
					if !s.open {
						s.outside = append(s.outside, line)
					}
					noun := "unfinished"
					if st == task.StatusInReview {
						noun = "open"
					}
					return nil, fmt.Errorf("tasker: task %s has %s subtasks; use --force", r, noun)
				}
			}
		}
	}
	return s.landed, s.write(line)
}

// SetStatusesOver logs a forced SetStatuses, and what was shown in s.shown. It
// refuses as app does, by the board in s.arrived if there is one, which is then
// the current one.
func (s *fakeSource) SetStatusesOver(refs []string, st task.Status, shown []string) ([]*task.Task, error) {
	s.shown = append(s.shown, shown)
	if b := s.arrived; b != nil {
		s.arrived = nil
		s.boards = append([]*task.Board{b}, s.boards[1:]...)
	}
	for _, r := range refs {
		for _, d := range s.Board().Descendants(r) {
			if d.Status.Rank() < st.Rank() && !slices.Contains(refs, d.ID) && !slices.Contains(shown, d.ID) {
				return nil, task.ErrMoreSubtasks
			}
		}
	}
	return s.SetStatuses(refs, st, true)
}

func (s *fakeSource) Edit(ref string, title, description *string) (bool, error) {
	if err := s.refuseStub(ref); err != nil {
		return false, err
	}
	line := "Edit " + ref
	if title != nil {
		line += fmt.Sprintf(" title=%q", *title)
	}
	if description != nil {
		line += fmt.Sprintf(" desc=%q", *description)
	}
	err := s.write(line)
	return err == nil, err
}

// SetLabels applies the change to the current board's task, as a write does.
func (s *fakeSource) SetLabels(ref string, add, remove []string) (bool, error) {
	if err := s.refuseStub(ref); err != nil {
		return false, err
	}
	// A read-back failure (task.ErrReadBack) means the write landed: it is
	// applied below and werr is handed back with it, as the real source does.
	werr := s.write(fmt.Sprintf("SetLabels %s add=%v remove=%v", ref, add, remove))
	if werr != nil && !errors.Is(werr, task.ErrReadBack) {
		return false, werr
	}
	if s.noopLabels[ref] {
		return false, werr
	}
	t := s.Board().Tasks[ref]
	before := t.Labels
	var out []string
	for _, l := range before {
		if !slices.Contains(remove, l) {
			out = append(out, l)
		}
	}
	for _, l := range add {
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	slices.Sort(out)
	t.Labels = out
	return !slices.Equal(before, out), werr
}

// CheckLabels is the App's validation, without a write.
func (s *fakeSource) CheckLabels(add, remove []string) error {
	return (&app.App{}).CheckLabels(add, remove)
}

func (s *fakeSource) AddComment(ref, body string) error {
	if err := s.refuseStub(ref); err != nil {
		return err
	}
	err := s.write(fmt.Sprintf("AddComment %s %q", ref, body))
	s.step.Commits = nil // a comment is not a step to undo
	return err
}

// AttachFiles gives the files the next free numbers and puts them on the
// current board's task, as a write does.
func (s *fakeSource) AttachFiles(ref string, imgs []attachment.Prepared) ([]task.File, error) {
	if err := s.refuseStub(ref); err != nil {
		return nil, err
	}
	names := make([]string, len(imgs))
	for i, img := range imgs {
		names[i] = img.Name
	}
	err := s.write(fmt.Sprintf("AttachFiles %s %v", ref, names))
	if err != nil && !errors.Is(err, task.ErrReadBack) {
		return nil, err
	}
	t := s.Board().Tasks[ref]
	var records []task.File
	for _, name := range names {
		im := task.File{Number: len(t.Files) + 1, Name: name}
		if strings.HasSuffix(name, ".png") {
			im.Format = "png"
		}
		records, t.Files = append(records, im), append(t.Files, im)
	}
	return records, err
}

func (s *fakeSource) Files(ref string, numbers []int) ([]task.FileContent, []task.MissingFile, error) {
	if len(numbers) > 0 {
		panic("the TUI asks for all images")
	}
	if s.err != nil {
		return nil, nil, s.err
	}
	var files []task.FileContent
	var missing []task.MissingFile
	for _, im := range s.Board().Tasks[ref].Files {
		if state, ok := s.away[im.Hash]; ok {
			missing = append(missing, task.MissingFile{File: im, State: state, Cleaned: cleanedOn})
		} else {
			files = append(files, task.FileContent{File: im, Name: im.Name, Format: im.Format})
		}
	}
	return files, missing, nil
}

func (s *fakeSource) FileState(img task.File) task.FileState {
	s.stateAsks++
	return s.away[img.Hash]
}

func (s *fakeSource) RefreshFiles() { s.refreshes++ }

func (s *fakeSource) MoveToCategory(ref, catRef string) (bool, error) {
	if err := s.refuseStub(ref); err != nil {
		return false, err
	}
	err := s.write(fmt.Sprintf("MoveToCategory %s %q", ref, catRef))
	return !s.unchanged && (err == nil || errors.Is(err, task.ErrReadBack)), err
}

func (s *fakeSource) NewCategory(name string) (*task.Category, error) {
	if err := s.write(fmt.Sprintf("NewCategory %q", name)); err != nil {
		return nil, err
	}
	return s.newCategory, nil
}

func (s *fakeSource) RenameCategory(ref, name string) (bool, error) {
	err := s.write(fmt.Sprintf("RenameCategory %s %q", ref, name))
	return err == nil, err
}

func (s *fakeSource) OrderCategories(anchorRef string, refs []string) ([]*task.Category, error) {
	return nil, s.write(fmt.Sprintf("OrderCategories %s %v", anchorRef, refs))
}

func (s *fakeSource) OrderCategoriesFront(refs []string) ([]*task.Category, error) {
	return nil, s.write(fmt.Sprintf("OrderCategoriesFront %v", refs))
}

func (s *fakeSource) CheckMove(ref, parentRef string) error {
	if err := s.refuseStub(ref, parentRef); err != nil {
		return err
	}
	line := fmt.Sprintf("CheckMove %s %s", ref, parentRef)
	s.calls = append(s.calls, line)
	if !s.open {
		s.outside = append(s.outside, line)
	}
	return s.checkMoveErr[ref]
}

func (s *fakeSource) Move(ref, parentRef string) (bool, []*task.Task, error) {
	if err := s.refuseStub(ref, parentRef); err != nil {
		return false, nil, err
	}
	err := s.write(fmt.Sprintf("Move %s %q", ref, parentRef))
	// A move whose only failure is the read-back landed, as the App's does.
	return !s.unchanged && (err == nil || errors.Is(err, task.ErrReadBack)), s.pulled, err
}

func (s *fakeSource) Order(anchorRef string, movedRefs []string) ([]*task.Task, error) {
	if err := s.refuseStub(append([]string{anchorRef}, movedRefs...)...); err != nil {
		return nil, err
	}
	return s.landed, s.write(fmt.Sprintf("Order %s %v", anchorRef, movedRefs))
}

func (s *fakeSource) OrderFront(refs []string) ([]*task.Task, error) {
	if err := s.refuseStub(refs...); err != nil {
		return nil, err
	}
	return s.landed, s.write(fmt.Sprintf("OrderFront %v", refs))
}

func (s *fakeSource) Board() *task.Board { return s.boards[0] }

func (s *fakeSource) Reload() error {
	s.reloads++
	if s.err != nil {
		return s.err
	}
	if len(s.boards) > 1 {
		s.boards = s.boards[1:]
	}
	return nil
}

func (s *fakeSource) Changed() <-chan struct{} {
	if s.ch == nil {
		return nil
	}
	return s.ch
}

func source(boards ...*task.Board) *fakeSource { return &fakeSource{boards: boards} }

// Entity ids: readable 40-character stand-ins with distinct 7-char prefixes.
const (
	idAB1 = "1ab1000000000000000000000000000000000ab1"
	idAC3 = "2ac3000000000000000000000000000000000ac3"
	idAD7 = "3ad7000000000000000000000000000000000ad7"
	idAE2 = "4ae2000000000000000000000000000000000ae2"
	idAF9 = "5af9000000000000000000000000000000000af9"
	idCJ5 = "6cj5000000000000000000000000000000000cj5"
	idZZ1 = "7zz1000000000000000000000000000000000zz1"
)

type taskSpec struct {
	id, alias, title, parent, ord, cat, desc string
	status                                   task.Status
	labels                                   []string
}

// board builds a Board as internal/gitbug would; it fails the test if the
// fixture needed repairs unless allowRepairs.
func board(t *testing.T, specs ...taskSpec) *task.Board {
	t.Helper()
	b := boardWithRepairs(specs...)
	if len(b.Repairs) != 0 {
		t.Fatalf("fixture board needed repairs: %v", b.Repairs)
	}
	return b
}

func boardWithRepairs(specs ...taskSpec) *task.Board {
	snaps := make([]task.Snapshot, 0, len(specs))
	for _, s := range specs {
		closed, statusLabel := task.StatusLabel(s.status)
		var labels []string
		if s.alias != "" {
			labels = append(labels, task.AliasPrefix+s.alias)
		}
		if s.parent != "" {
			labels = append(labels, task.ParentPrefix+s.parent)
		}
		if s.ord != "" {
			labels = append(labels, task.OrdPrefix+s.ord)
		}
		if s.cat != "" {
			labels = append(labels, task.CatPrefix+s.cat)
		}
		labels = append(labels, s.labels...)
		if statusLabel != "" {
			labels = append(labels, task.StatusPrefix+statusLabel)
		}
		snap := task.Snapshot{ID: s.id, Title: s.title, Closed: closed, Labels: labels, Description: s.desc}
		snaps = append(snaps, snap)
	}
	return task.NewBoard(snaps)
}

// standardSpecs: backend story ab1 with ac3 (done), ad7 (in-review) and ae2
// (pending) holding subtask af9; tooling story cj5; uncategorised story zz1.
func standardSpecs() []taskSpec {
	return []taskSpec{
		{id: idAB1, alias: "ab1", title: "Build authentication", ord: "a", cat: "backend", status: task.StatusInProgress},
		{id: idAC3, alias: "ac3", title: "Design login flow", parent: idAB1, ord: "a", status: task.StatusDone},
		{id: idAD7, alias: "ad7", title: "Implement JWT tokens", parent: idAB1, ord: "b", status: task.StatusInReview, desc: "Sign with RS256 and rotate keys."},
		{id: idAE2, alias: "ae2", title: "Refresh tokens", parent: idAB1, ord: "c", status: task.StatusPending},
		{id: idAF9, alias: "af9", title: "Revoke on logout", parent: idAE2, ord: "a", status: task.StatusPending},
		{id: idCJ5, alias: "cj5", title: "Lint config", ord: "b", cat: "tooling", status: task.StatusPending},
		{id: idZZ1, alias: "zz1", title: "Loose ends", ord: "c", status: task.StatusPending},
	}
}

// stubBoard is standardBoard plus the entities in unreadable, as stubs.
func stubBoard(t *testing.T, unreadable ...task.Unreadable) *task.Board {
	t.Helper()
	var snaps []task.Snapshot
	for _, s := range standardSpecs() {
		snaps = append(snaps, task.Snapshot{ID: s.id, Title: s.title,
			Labels: []string{task.AliasPrefix + s.alias, task.OrdPrefix + s.ord}})
	}
	b := task.NewBoardWith(snaps, unreadable)
	if len(b.Repairs) != 0 {
		t.Fatalf("fixture board needed repairs: %v", b.Repairs)
	}
	return b
}

func standardBoard(t *testing.T) *task.Board { return board(t, standardSpecs()...) }

// press builds the key message Bubble Tea delivers for k.
func press(k string) tea.KeyPressMsg {
	switch k {
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "home":
		return tea.KeyPressMsg{Code: tea.KeyHome}
	case "end":
		return tea.KeyPressMsg{Code: tea.KeyEnd}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "ctrl+up":
		return tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModCtrl}
	case "ctrl+down":
		return tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModCtrl}
	case "shift+up":
		return tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift}
	case "shift+down":
		return tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "shift+tab":
		return tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "f2":
		return tea.KeyPressMsg{Code: tea.KeyF2}
	case "f3":
		return tea.KeyPressMsg{Code: tea.KeyF3}
	case "f4":
		return tea.KeyPressMsg{Code: tea.KeyF4}
	case "f5":
		return tea.KeyPressMsg{Code: tea.KeyF5}
	case "delete":
		return tea.KeyPressMsg{Code: tea.KeyDelete}
	}
	if l, ok := strings.CutPrefix(k, "ctrl+"); ok && len(l) == 1 {
		return tea.KeyPressMsg{Code: rune(l[0]), Mod: tea.ModCtrl}
	}
	if l, ok := strings.CutPrefix(k, "alt+"); ok && len(l) == 1 {
		return tea.KeyPressMsg{Code: rune(l[0]), Mod: tea.ModAlt}
	}
	r := []rune(k)
	if len(r) != 1 {
		panic("press: unknown key " + k)
	}
	return tea.KeyPressMsg{Code: r[0], Text: k}
}

// send delivers each key in turn and returns the last command.
func send(m *Model, keys ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, k := range keys {
		_, cmd = m.Update(press(k))
	}
	return cmd
}

// shiftDown and shiftUp are Shift alone going down and up, as a terminal with
// the kitty keyboard protocol reports it; sendShifted is a key typed between.
func shiftDown(m *Model) {
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeftShift, Mod: tea.ModShift})
}

func shiftUp(m *Model) { m.Update(tea.KeyReleaseMsg{Code: tea.KeyLeftShift}) }

func sendShifted(m *Model, k string) tea.Cmd {
	msg := press(k)
	msg.Mod |= tea.ModShift
	if len(k) == 1 && k[0] >= 'A' && k[0] <= 'Z' {
		msg.Code, msg.ShiftedCode = rune(k[0]-'A'+'a'), rune(k[0])
	}
	_, cmd := m.Update(msg)
	return cmd
}

func sized(m *Model, w, h int) *Model {
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return m
}

func plainScreen(m *Model) []string { return strings.Split(ansi.Strip(m.screen()), "\n") }

// cursorTo moves the cursor to the line whose task is id ("" with cat for a
// header), failing the test if there is none.
func cursorTo(t *testing.T, m *Model, id, cat string) {
	t.Helper()
	send(m, "home")
	for i := 0; i < 200; i++ {
		l := m.cursorLine()
		if l.TaskID == id && (id != "" || l.Cat == cat) {
			return
		}
		send(m, "down")
	}
	t.Fatalf("no line for task %q cat %q", id, cat)
}
