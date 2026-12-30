package app

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// maxCleanupReads is how often the board is read again when it moves
// meanwhile.
const maxCleanupReads = 5

var errBoardBusy = errors.New("tasker: the board keeps changing; try again")

// CleanupReport is what takes the space on this machine. It writes nothing,
// and reads the board again: the board it counts by is the one the report's
// Board names, read after the files held here, so that a file attached by
// another process meanwhile is never called unused. A caller that deletes by
// it verifies that Board is still the board's tip.
//
// What tickets name comes from every snapshot, as task.UsesOf reads them, also
// those the board has no place for, a category's for one; the tree gives the
// order and what is shown.
func (a *App) CleanupReport() (task.CleanupReport, error) {
	use, hasRemote, err := a.readForCleanup()
	if err != nil {
		return task.CleanupReport{}, err
	}
	r := task.CleanupReport{History: use.History, HasRemote: hasRemote, Unreadable: len(a.board.Stubs()), Board: a.tip}
	n := a.namedFiles()
	for _, c := range n.files {
		c.Size = -1
		if size, ok := use.Files[c.Hash]; ok {
			c.Size, c.Here = size, true
		}
		r.Files = append(r.Files, *c)
	}
	for hash, size := range use.Files {
		if !n.names(hash) {
			r.Unused = append(r.Unused, task.CleanupFile{Hash: hash, Type: "none", Size: size, Here: true})
		}
	}
	r.Leftover = n.leftover(use)
	largestFirst(r.Files)
	largestFirst(r.Unused)
	return r, nil
}

// readForCleanup reads the files held here and then the board, which stays
// loaded.
func (a *App) readForCleanup() (use gitbug.DiskUse, hasRemote bool, err error) {
	for read := 1; ; read++ {
		tip, err := a.repo.BoardTip()
		if err != nil {
			return use, false, err
		}
		if use, err = a.repo.DiskUse(); err != nil {
			return use, false, err
		}
		if a.cleanupScan != nil {
			a.cleanupScan()
		}
		if err := a.Reload(); err != nil {
			return use, false, err
		}
		if a.tip == tip {
			break // nothing moved before the board was read
		}
		if read == maxCleanupReads {
			return use, false, errBoardBusy
		}
	}
	hasRemote, err = a.repo.HasRemote()
	return use, hasRemote, err
}

// namedFiles is what the tickets of a board say about files.
type namedFiles struct {
	files   []*task.CleanupFile // with a record that no mark covers, in board order; no size
	byHash  map[string]*task.CleanupFile
	covered map[string]bool // contents with a record that a mark covers
	broken  []string        // records this tasker cannot read
}

// namedFiles reads the loaded board.
func (a *App) namedFiles() namedFiles {
	// Tickets in board order, then those the tree does not reach.
	snaps := make(map[string]task.Snapshot, len(a.snaps))
	for _, s := range a.snaps {
		snaps[s.ID] = s
	}
	var order []string
	seen := map[string]bool{}
	var walk func(t *task.Task)
	walk = func(t *task.Task) {
		if _, ok := snaps[t.ID]; ok && !seen[t.ID] {
			seen[t.ID] = true
			order = append(order, t.ID)
		}
		for _, child := range a.board.Children[t.ID] {
			walk(child)
		}
	}
	for _, t := range a.board.Roots {
		walk(t)
	}
	for _, s := range a.snaps {
		if !seen[s.ID] {
			seen[s.ID] = true
			order = append(order, s.ID)
		}
	}

	n := namedFiles{byHash: map[string]*task.CleanupFile{}, covered: map[string]bool{}}
	for _, id := range order {
		s := snaps[id]
		for _, l := range s.Labels {
			if _, ok := task.ParseFile(l); !ok && strings.HasPrefix(l, task.FilePrefix) {
				n.broken = append(n.broken, l)
			}
		}
		t := a.board.Tasks[id]
		if t == nil {
			t = hiddenTask(s)
		}
		for _, f := range t.Files {
			if _, ok := t.CleanedAt(f); ok {
				n.covered[f.Hash] = true
				continue
			}
			c := n.byHash[f.Hash]
			if c == nil {
				c = &task.CleanupFile{Hash: f.Hash, Name: f.Name, Type: FileType(f), Closed: true}
				n.byHash[f.Hash] = c
				n.files = append(n.files, c)
			}
			if k := len(c.Tickets); k == 0 || c.Tickets[k-1] != t {
				c.Tickets = append(c.Tickets, t)
				c.Closed = c.Closed && t.Status.Closed()
			}
		}
	}
	return n
}

// hiddenTask shows a ticket that the tree has no place for.
func hiddenTask(s task.Snapshot) *task.Task {
	m := task.ParseLabels(s.Labels)
	t := &task.Task{ID: s.ID, Alias: m.Alias, Title: s.Title, Status: task.DeriveStatus(s.Closed, m.Status),
		Files: slices.Clone(m.Files), Cleaned: m.Cleaned}
	sort.SliceStable(t.Files, func(i, j int) bool { return t.Files[i].Number < t.Files[j].Number })
	return t
}

// names reports whether a ticket names the file, also one that was cleaned up.
func (n namedFiles) names(hash string) bool {
	return n.byHash[hash] != nil || n.covered[hash] || n.isBroken(hash)
}

// isBroken reports whether a record this tasker cannot read names the file.
func (n namedFiles) isBroken(hash string) bool {
	return slices.ContainsFunc(n.broken, func(l string) bool { return strings.Contains(l, hash) })
}

// leftover is how many files are here that the board says are cleaned up,
// those whose data is lost too: their refs are.
func (n namedFiles) leftover(use gitbug.DiskUse) int {
	count := 0
	for _, hash := range slices.AppendSeq(slices.Clone(use.Lost), maps.Keys(use.Files)) {
		if n.covered[hash] && n.byHash[hash] == nil && !n.isBroken(hash) {
			count++
		}
	}
	return count
}

func largestFirst(fs []task.CleanupFile) {
	sort.SliceStable(fs, func(i, j int) bool {
		if fs[i].Size != fs[j].Size {
			return fs[i].Size > fs[j].Size
		}
		return fs[i].Hash < fs[j].Hash
	})
}

// PlanCleanup finds the files that c asks for. It writes nothing. A board with
// a ticket this tasker cannot read is refused: it might name any of them.
// remote is what the remote holds, nil while it was not asked: see
// PlanCleanupAsking, which asks when c needs it.
func (a *App) PlanCleanup(c task.CleanupChoice, remote *gitbug.RemoteFiles) (task.CleanupPlan, error) {
	fail := func(err error) (task.CleanupPlan, error) { return task.CleanupPlan{}, err }
	use, hasRemote, err := a.readForCleanup()
	if err != nil {
		return fail(err)
	}
	if err := a.refuseUnreadable(); err != nil {
		return fail(err)
	}
	n := a.namedFiles()
	p := task.CleanupPlan{Choice: c, HasRemote: hasRemote, Leftover: n.leftover(use)}
	var files []*task.CleanupFile
	var unused []string
	switch {
	case c.Closed:
		files, p.Skipped, err = a.closedFiles(n, c)
	case c.Unused && remote == nil:
		err = errAskRemote
	case c.Unused:
		unused = unusedFiles(n, use, *remote)
	default:
		files, unused, err = filesByHash(n, use, c.Hashes, remote)
	}
	if err == nil && (c.Unused || len(unused) > 0) {
		err = a.planUnused(&p, unused, use, *remote)
	}
	if err != nil {
		return fail(err)
	}
	for _, f := range files {
		got := *f
		if got.Size, got.Here = use.Files[f.Hash]; !got.Here {
			got.Size = int64(f.Tickets[0].Uncleaned(f.Hash)[0].Bytes)
		}
		got.Tickets = nil
		for _, t := range f.Tickets {
			kept := *t
			kept.Files = slices.Clone(t.Files)
			got.Tickets = append(got.Tickets, &kept)
		}
		p.Files = append(p.Files, got)
	}
	largestFirst(p.Files)
	return p, nil
}

func (a *App) refuseUnreadable() error {
	if stubs := a.board.Stubs(); len(stubs) > 0 {
		return fmt.Errorf("%w, and might name any file; nothing was cleaned up", &task.UnreadableError{Task: stubs[0]})
	}
	return nil
}

// filesByHash is the files that the prefixes name, each once: those that
// tickets name, and the hashes of the others. Without the remote's files it is
// errAskRemote for one that no ticket names or that is not known here.
func filesByHash(n namedFiles, use gitbug.DiskUse, prefixes []string, remote *gitbug.RemoteFiles) (out []*task.CleanupFile, unused []string, err error) {
	known := map[string]bool{}
	for hash := range use.Files {
		known[hash] = true
	}
	for hash := range n.byHash {
		known[hash] = true
	}
	for hash := range n.covered {
		known[hash] = true
	}
	if remote != nil {
		for hash := range remote.Hashes {
			known[hash] = true
		}
	}
	ask := false
	for _, given := range prefixes {
		prefix := strings.ToLower(given)
		if len(prefix) < 4 || len(prefix) > 40 || strings.Trim(prefix, "0123456789abcdef") != "" {
			return nil, nil, fmt.Errorf("tasker: %q is not a hash: give 4 to 40 of its characters, 0-9 and a-f", given)
		}
		var hash string
		for h := range known {
			if !strings.HasPrefix(h, prefix) {
				continue
			}
			if hash != "" {
				return nil, nil, fmt.Errorf("tasker: %q is the start of more than one file's hash; give more of it", given)
			}
			hash = h
		}
		f := n.byHash[hash]
		switch {
		case hash == "" && remote == nil:
			ask = true
		case hash == "" && remote.Remote != "":
			return nil, nil, fmt.Errorf("tasker: no file here or on %s has a hash that starts with %q", remote.Remote, given)
		case hash == "":
			return nil, nil, fmt.Errorf("tasker: no file has a hash that starts with %q", given)
		case n.isBroken(hash):
			return nil, nil, fmt.Errorf("tasker: file %s is also in a record that this tasker cannot read; it stays", given)
		case f == nil && n.covered[hash]:
			if _, here := use.Files[hash]; here || slices.Contains(use.Lost, hash) {
				return nil, nil, fmt.Errorf("tasker: file %s was already cleaned up, but is still here: the next cleanup or sync frees it", given)
			}
			return nil, nil, fmt.Errorf("tasker: file %s was already cleaned up", given)
		case f == nil && remote == nil:
			ask = true
		case f == nil:
			if !slices.Contains(unused, hash) {
				unused = append(unused, hash)
			}
		case !slices.Contains(out, f):
			out = append(out, f)
		}
	}
	if ask {
		return nil, nil, errAskRemote
	}
	return out, unused, nil
}

// closedFiles is the files that --closed selects, and how many files on closed
// tickets it leaves for another reason than their type.
func (a *App) closedFiles(n namedFiles, c task.CleanupChoice) (out []*task.CleanupFile, skipped task.CleanupSkipped, err error) {
	now := a.now()
	for _, f := range n.files {
		selected, all := false, true
		for _, t := range f.Tickets {
			for _, r := range t.Uncleaned(f.Hash) {
				in := t.Status.Closed() && (c.Types == nil || slices.Contains(c.Types, FileType(r)))
				selected, all = selected || in, all && in
			}
		}
		if !selected {
			continue
		}
		if n.isBroken(f.Hash) {
			skipped.Unparsed++
			continue
		}
		if !all {
			skipped.Shared++
			continue
		}
		age, err := a.closedFor(f, c.OlderThan, now)
		switch {
		case err != nil:
			return nil, skipped, err
		case age == ageUnknown:
			skipped.Unknown++
		case age == ageTooLate:
			skipped.TooLate++
		default:
			out = append(out, f)
		}
	}
	return out, skipped, nil
}

type closedAge int

const (
	ageReached closedAge = iota
	ageTooLate
	ageUnknown
)

// closedFor compares the age of f, whose tickets are closed, with olderThan. It
// counts from the last closing of its tickets, or the last time it was attached
// if that is later. A time ahead of now is no age at all.
func (a *App) closedFor(f *task.CleanupFile, olderThan time.Duration, now time.Time) (closedAge, error) {
	if olderThan <= 0 {
		return ageReached, nil
	}
	closedAt := a.closedAt
	if closedAt == nil {
		closedAt = a.repo.ClosedAt
	}
	var latest time.Time
	for _, t := range f.Tickets {
		at, ok, err := closedAt(t.ID)
		if err != nil {
			return ageUnknown, err
		}
		if !ok {
			return ageUnknown, nil
		}
		if at.After(latest) {
			latest = at
		}
		for _, r := range t.Uncleaned(f.Hash) {
			if r.Added.After(latest) {
				latest = r.Added
			}
		}
	}
	if now.Sub(latest) <= olderThan {
		return ageTooLate, nil
	}
	return ageReached, nil
}

// Cleanup marks the files of p that are still as p has them, all in one board
// commit, and then deletes the refs here of all that the board says is cleaned
// up, also by an earlier cleanup that did not get that far. It returns the
// files of p that it left because their tickets changed, also beside a
// NotDroppedError: then the marks landed, and the refs here stayed.
//
// The marks land only on the board that the files were checked on, and the
// refs go only while the board is the one read after the marks; each time it
// moved, it is read and checked again.
func (a *App) Cleanup(p task.CleanupPlan) (left []task.CleanupFile, err error) {
	for try := 1; ; try++ {
		if err := a.Reload(); err != nil {
			return nil, err
		}
		if err := a.refuseUnreadable(); err != nil {
			return nil, err
		}
		var marks []gitbug.Change
		if marks, left, err = a.cleanupMarks(p); err != nil {
			return nil, err
		}
		if a.cleanupWrite != nil {
			a.cleanupWrite()
		}
		err := a.repo.ChangeManyAt(a.tip, marks)
		if errors.Is(err, gitbug.ErrBoardMoved) {
			if try == maxCleanupReads {
				return nil, errBoardBusy
			}
			continue
		}
		if err != nil {
			return nil, err
		}
		if len(marks) > 0 {
			if err := a.reloadAfterWrite(); err != nil {
				return left, &NotDroppedError{Err: err, Marked: true}
			}
		}
		return a.dropCleaned(p, left, len(marks) > 0)
	}
}

// cleanupMarks is the marks for the files of p that the loaded board has as p
// does: one for each time the content was added to each ticket.
func (a *App) cleanupMarks(p task.CleanupPlan) (marks []gitbug.Change, left []task.CleanupFile, err error) {
	now, n := a.now(), a.namedFiles()
	add := map[string][]string{}
	var ids []string
	for _, f := range p.Files {
		cur, broken := n.byHash[f.Hash], n.isBroken(f.Hash)
		if cur == nil && n.covered[f.Hash] && !broken {
			continue // someone else cleaned it up
		}
		if cur == nil || broken || !sameUse(f, *cur) {
			left = append(left, f)
			continue
		}
		if p.Choice.Closed {
			age, err := a.closedFor(cur, p.Choice.OlderThan, now)
			if err != nil {
				return nil, nil, err
			}
			if age != ageReached {
				left = append(left, f)
				continue
			}
		}
		for _, t := range cur.Tickets {
			if add[t.ID] == nil {
				ids = append(ids, t.ID)
			}
			for _, r := range t.Uncleaned(f.Hash) {
				l := task.CleanedMark{Hash: r.Hash, Added: r.Added, When: now}.Label()
				if !slices.Contains(add[t.ID], l) {
					add[t.ID] = append(add[t.ID], l)
				}
			}
		}
	}
	for _, id := range ids {
		marks = append(marks, gitbug.Change{ID: id, Add: add[id]})
	}
	return marks, left, nil
}

// sameUse reports whether the same tickets name the file, each closed or open
// as before, with the same records.
func sameUse(was, now task.CleanupFile) bool {
	if len(was.Tickets) != len(now.Tickets) {
		return false
	}
	before := map[string]*task.Task{}
	for _, t := range was.Tickets {
		before[t.ID] = t
	}
	for _, t := range now.Tickets {
		b := before[t.ID]
		if b == nil || b.Status.Closed() != t.Status.Closed() ||
			!slices.EqualFunc(b.Uncleaned(was.Hash), t.Uncleaned(was.Hash), func(x, y task.File) bool {
				return x.Number == y.Number && x.Added.Equal(y.Added)
			}) {
			return false
		}
	}
	return true
}

// dropCleaned deletes the refs here of what the board says is cleaned up. When
// the board moved, it is read and decided by again. It returns the files of p
// that stay: left, and those that are wanted again since the marks. marked is
// that p put some on the board.
func (a *App) dropCleaned(p task.CleanupPlan, left []task.CleanupFile, marked bool) (stay []task.CleanupFile, err error) {
	defer a.RefreshFiles()
	for try := 1; ; try++ {
		if stubs := a.board.Stubs(); len(stubs) > 0 {
			return left, &NotDroppedError{&task.UnreadableError{Task: stubs[0]}, marked}
		}
		uses := task.UsesOf(a.snaps, 0)
		stay = slices.Clone(left)
		for _, f := range p.Files {
			if !uses.Cleaned[f.Hash] && !slices.ContainsFunc(left, func(l task.CleanupFile) bool { return l.Hash == f.Hash }) {
				stay = append(stay, f)
			}
		}
		err := a.repo.DropFiles(slices.Sorted(maps.Keys(uses.Cleaned)), a.tip)
		if err == nil {
			return stay, nil
		}
		if !errors.Is(err, gitbug.ErrBoardMoved) {
			return stay, &NotDroppedError{err, marked}
		}
		if try == maxCleanupReads {
			return stay, &NotDroppedError{errors.New("tasker: the board keeps changing"), marked}
		}
		if err := a.reloadAfterWrite(); err != nil {
			return stay, &NotDroppedError{err, marked}
		}
	}
}

// NotDroppedError is a cleanup that could not delete the refs here of files
// that are marked as cleaned up on the board: by it when Marked, else only by
// an earlier one.
type NotDroppedError struct {
	Err    error
	Marked bool
}

func (e *NotDroppedError) Error() string {
	what := "; files of an earlier cleanup are still here"
	if e.Marked {
		what = "; the files are marked as cleaned up, but still here"
	}
	if errors.Is(e.Err, task.ErrUnreadable) {
		return e.Err.Error() + what + ", and stay while a task cannot be read"
	}
	return e.Err.Error() + what + ": the next cleanup or sync frees them"
}

func (e *NotDroppedError) Unwrap() error { return e.Err }

// FileType is the ending of the name in lower case, the format of an image
// without one, else "none".
func FileType(f task.File) string {
	if t := strings.ToLower(strings.TrimPrefix(attachment.Ending(render.StripControl(f.Name)), ".")); t != "" {
		return t
	}
	if f.IsImage() {
		if e := strings.TrimPrefix(picture.Format(f.Format).Ending(), "."); e != "" {
			return e
		}
		return f.Format
	}
	return "none"
}
