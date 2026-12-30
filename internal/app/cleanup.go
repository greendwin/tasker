package app

import (
	"sort"
	"strings"

	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// CleanupReport is what takes the space on this machine. It reads the board
// as loaded and the git repository, and writes nothing.
func (a *App) CleanupReport() (task.CleanupReport, error) {
	use, err := a.repo.DiskUse()
	if err != nil {
		return task.CleanupReport{}, err
	}
	hasRemote, err := a.repo.HasRemote()
	if err != nil {
		return task.CleanupReport{}, err
	}
	r := task.CleanupReport{History: use.History, HasRemote: hasRemote, Unreadable: len(a.board.Stubs())}

	// Walk the tickets in board order: the first one naming a content gives
	// its name and type.
	byHash := map[string]*task.CleanupFile{}
	var order []string
	covered := map[string]bool{} // contents with a record a mark covers
	var broken []string          // records this tasker cannot read
	for _, s := range a.snaps {
		for _, l := range s.Labels {
			if _, ok := task.ParseFile(l); !ok && strings.HasPrefix(l, task.FilePrefix) {
				broken = append(broken, l)
			}
		}
	}
	var walk func(t *task.Task)
	walk = func(t *task.Task) {
		for _, f := range t.Files {
			if _, ok := t.CleanedAt(f); ok {
				covered[f.Hash] = true
				continue
			}
			c := byHash[f.Hash]
			if c == nil {
				c = &task.CleanupFile{Hash: f.Hash, Name: f.Name, Type: fileType(f), Closed: true}
				byHash[f.Hash] = c
				order = append(order, f.Hash)
			}
			if n := len(c.Tickets); n == 0 || c.Tickets[n-1] != t {
				c.Tickets = append(c.Tickets, t)
				c.Closed = c.Closed && t.Status.Closed()
			}
		}
		for _, child := range a.board.Children[t.ID] {
			walk(child)
		}
	}
	for _, t := range a.board.Roots {
		walk(t)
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
	for _, hash := range order {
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
		case byHash[hash] == nil && covered[hash]:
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
