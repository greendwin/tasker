package app

import (
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// maxCleanupReads is how often the report reads again when the board moves
// meanwhile.
const maxCleanupReads = 5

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
	var use gitbug.DiskUse
	for read := 1; ; read++ {
		tip, err := a.repo.BoardTip()
		if err != nil {
			return task.CleanupReport{}, err
		}
		if use, err = a.repo.DiskUse(); err != nil {
			return task.CleanupReport{}, err
		}
		if a.cleanupScan != nil {
			a.cleanupScan()
		}
		if err := a.Reload(); err != nil {
			return task.CleanupReport{}, err
		}
		if a.tip == tip {
			break // nothing moved before the board was read
		}
		if read == maxCleanupReads {
			return task.CleanupReport{}, errors.New("tasker: the board keeps changing; try again")
		}
	}
	hasRemote, err := a.repo.HasRemote()
	if err != nil {
		return task.CleanupReport{}, err
	}
	r := task.CleanupReport{History: use.History, HasRemote: hasRemote, Unreadable: len(a.board.Stubs()), Board: a.tip}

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

	byHash := map[string]*task.CleanupFile{}
	var hashes []string
	covered := map[string]bool{} // contents with a record a mark covers
	var broken []string          // records this tasker cannot read
	for _, id := range order {
		s := snaps[id]
		m := task.ParseLabels(s.Labels)
		for _, l := range s.Labels {
			if _, ok := task.ParseFile(l); !ok && strings.HasPrefix(l, task.FilePrefix) {
				broken = append(broken, l)
			}
		}
		t := a.board.Tasks[id]
		if t == nil {
			// Not in the tree: a stand-in that shows it.
			t = &task.Task{ID: s.ID, Alias: m.Alias, Title: s.Title, Status: task.DeriveStatus(s.Closed, m.Status)}
		}
		view := task.Task{Files: slices.Clone(m.Files), Cleaned: m.Cleaned}
		sort.SliceStable(view.Files, func(i, j int) bool { return view.Files[i].Number < view.Files[j].Number })
		for _, f := range view.Files {
			if _, ok := view.CleanedAt(f); ok {
				covered[f.Hash] = true
				continue
			}
			c := byHash[f.Hash]
			if c == nil {
				c = &task.CleanupFile{Hash: f.Hash, Name: f.Name, Type: fileType(f), Closed: true}
				byHash[f.Hash] = c
				hashes = append(hashes, f.Hash)
			}
			if n := len(c.Tickets); n == 0 || c.Tickets[n-1] != t {
				c.Tickets = append(c.Tickets, t)
				c.Closed = c.Closed && t.Status.Closed()
			}
		}
	}

	named := func(hash string) bool {
		if byHash[hash] != nil || covered[hash] {
			return true
		}
		for _, l := range broken {
			if strings.Contains(l, hash) {
				return true
			}
		}
		return false
	}
	for _, hash := range hashes {
		c := byHash[hash]
		c.Size = -1
		if size, ok := use.Files[hash]; ok {
			c.Size, c.Here = size, true
		}
		r.Files = append(r.Files, *c)
	}
	for hash, size := range use.Files {
		switch {
		case !named(hash):
			r.Unused = append(r.Unused, task.CleanupFile{Hash: hash, Type: "none", Size: size, Here: true})
		case byHash[hash] == nil && !brokenNames(broken, hash):
			r.Leftover++
		}
	}
	largestFirst := func(fs []task.CleanupFile) {
		sort.SliceStable(fs, func(i, j int) bool {
			if fs[i].Size != fs[j].Size {
				return fs[i].Size > fs[j].Size
			}
			return fs[i].Hash < fs[j].Hash
		})
	}
	largestFirst(r.Files)
	largestFirst(r.Unused)
	return r, nil
}

func brokenNames(broken []string, hash string) bool {
	for _, l := range broken {
		if strings.Contains(l, hash) {
			return true
		}
	}
	return false
}

// fileType is the ending of the name in lower case, the format of an image
// without one, else "none".
func fileType(f task.File) string {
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
