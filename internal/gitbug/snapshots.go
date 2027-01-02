// This file holds snapshotCache, the finished states of the tasks as this
// build last read them. Without it every command would replay every task's
// operations, closed tasks' included.
package gitbug

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/gob"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

	"github.com/greendwin/tasker/internal/task"
)

// snapshotsFile is the cache's file in <gitdir>/tasker: the SHA-256 of the
// rest, then a gob of keptSnapshots. Raise the number when the format changes,
// or what toTaskSnapshot makes of the same history.
const snapshotsFile = "snapshots-v1"

// snapshotCache keeps task snapshots by the head they were read at. A head
// names the task's exact history, so the only thing that can make an entry
// wrong is outside of it: the names of the comments' authors, which are
// entities of their own. The cache therefore serves one state of all authors,
// the one from before anything was read; once they changed it does nothing,
// and the next process starts a new one.
//
// The file only saves time: one that is missing, broken or cannot be written
// is no error.
type snapshotCache struct {
	path    string
	authors string // authorsKey when the repository was opened

	mu      sync.Mutex
	loaded  bool
	tasks   map[repository.Hash]task.Snapshot
	changed bool // tasks is not what the file holds
	// tree is the board tasks was read from. It is not the commit, as a command
	// that ends squashes its commits into one with the same tree.
	tree repository.Hash
}

// keptSnapshots is what the file holds. Authors and the heads are git hashes.
type keptSnapshots struct {
	Authors string
	Tasks   []keptSnapshot // by task id
}

// keptSnapshot is a task.Snapshot with its times in seconds, as git-bug has
// them: a time.Time would come back in another time zone's clothes.
type keptSnapshot struct {
	Head, ID, Title string
	Closed          bool
	Labels          []string
	Description     string
	CreatedAt       int64
	CommentAuthors  []string
	CommentBodies   []string
	CommentTimes    []int64
}

// authorsKey names one state of all identities, given their heads.
func authorsKey(heads map[string]repository.Hash) string {
	var b strings.Builder
	for _, id := range slices.Sorted(maps.Keys(heads)) {
		b.WriteString(id + " " + heads[id].String() + "\n")
	}
	return b.String()
}

// serves reports whether the authors are still those the cache is for.
func (c *snapshotCache) serves(ctx context.Context, board *boardStorage) bool {
	heads, err := board.ListRefs(ctx, "identities")
	return err == nil && authorsKey(heads) == c.authors
}

// at is the snapshot kept for head, the caller's to change.
func (c *snapshotCache) at(head repository.Hash) (task.Snapshot, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.loaded {
		c.loaded = true
		c.load()
	}
	s, ok := c.tasks[head]
	return ownSnapshot(s), ok
}

// keep replaces what is kept by tasks, the board's tasks by head,
// read when its tree was tree.
func (c *snapshotCache) keep(tasks map[repository.Hash]task.Snapshot, tree repository.Hash) {
	c.mu.Lock()
	defer c.mu.Unlock()
	same := len(tasks) == len(c.tasks)
	kept := make(map[repository.Hash]task.Snapshot, len(tasks))
	for head, s := range tasks {
		if _, ok := c.tasks[head]; !ok {
			same = false
		}
		kept[head] = ownSnapshot(s)
	}
	c.tasks, c.tree = kept, tree
	c.changed = c.changed || !same
}

func ownSnapshot(s task.Snapshot) task.Snapshot {
	s.Labels = slices.Clone(s.Labels)
	s.Comments = slices.Clone(s.Comments)
	return s
}

func (c *snapshotCache) load() {
	data, err := os.ReadFile(c.path)
	if err != nil || len(data) < sha256.Size {
		return
	}
	sum, body := data[:sha256.Size], data[sha256.Size:]
	if got := sha256.Sum256(body); !bytes.Equal(got[:], sum) {
		return
	}
	var file keptSnapshots
	if err := gob.NewDecoder(bytes.NewReader(body)).Decode(&file); err != nil || file.Authors != c.authors {
		return
	}
	c.tasks = make(map[repository.Hash]task.Snapshot, len(file.Tasks))
	for _, k := range file.Tasks {
		s := task.Snapshot{
			ID: k.ID, Title: k.Title, Closed: k.Closed, Labels: k.Labels,
			Description: k.Description, CreatedAt: time.Unix(k.CreatedAt, 0),
		}
		for i, body := range k.CommentBodies {
			s.Comments = append(s.Comments, task.Comment{
				Author: k.CommentAuthors[i], Body: body, At: time.Unix(k.CommentTimes[i], 0),
			})
		}
		c.tasks[repository.Hash(k.Head)] = s
	}
}

// save writes the file when it would change, unless the board has moved on from
// what was last read: then another process may have saved newer snapshots. now
// is the board's tree. Processes that save at once each write a whole file; the
// last one stays.
func (c *snapshotCache) save(now repository.Hash) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.changed || now != c.tree {
		return
	}
	c.changed = false

	file := keptSnapshots{Authors: c.authors}
	for head, s := range c.tasks {
		k := keptSnapshot{
			Head: head.String(), ID: s.ID, Title: s.Title, Closed: s.Closed, Labels: s.Labels,
			Description: s.Description, CreatedAt: s.CreatedAt.Unix(),
		}
		for _, comment := range s.Comments {
			k.CommentAuthors = append(k.CommentAuthors, comment.Author)
			k.CommentBodies = append(k.CommentBodies, comment.Body)
			k.CommentTimes = append(k.CommentTimes, comment.At.Unix())
		}
		file.Tasks = append(file.Tasks, k)
	}
	slices.SortFunc(file.Tasks, func(a, b keptSnapshot) int { return strings.Compare(a.ID, b.ID) })

	var body bytes.Buffer
	if err := gob.NewEncoder(&body).Encode(file); err != nil {
		return
	}
	sum := sha256.Sum256(body.Bytes())

	folder, temporary := filepath.Dir(c.path), snapshotsFile+".*"
	_ = removeTemporaries(folder, time.Now().Add(-staleBackupAge), temporary) // of killed processes
	tmp, err := os.CreateTemp(folder, temporary)
	if err != nil {
		return
	}
	_, err = tmp.Write(append(sum[:], body.Bytes()...))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), c.path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
}
