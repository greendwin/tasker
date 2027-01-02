package gitbug

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/gitbug/engine/entity"

	"github.com/greendwin/tasker/internal/testrepo"
)

// closeAt closes or reopens a task as if at the time at.
func closeAt(t *testing.T, r *Repo, id string, closed bool, at time.Time) {
	t.Helper()
	ctx := context.Background()
	author, err := r.author()
	ok(t, err)
	cached, err := r.cache.Bugs().Resolve(ctx, entity.Id(id))
	ok(t, err)
	if closed {
		_, err = cached.CloseRaw(author, at.Unix(), nil)
	} else {
		_, err = cached.OpenRaw(author, at.Unix(), nil)
	}
	ok(t, err)
	ok(t, cached.Commit(ctx))
}

// labelAt changes the labels of a task as if at the time at.
func labelAt(t *testing.T, r *Repo, id string, at time.Time, add, remove []string) {
	t.Helper()
	ctx := context.Background()
	author, err := r.author()
	ok(t, err)
	cached, err := r.cache.Bugs().Resolve(ctx, entity.Id(id))
	ok(t, err)
	_, _, err = cached.ChangeLabelsRaw(author, at.Unix(), add, remove, nil)
	ok(t, err)
	ok(t, cached.Commit(ctx))
}

func TestClosedAt(t *testing.T) {
	t.Parallel()

	const cancelled = "t:status:cancelled"
	at := func(day int64) time.Time { return time.Unix(1700000000+day*86400, 0) }
	r := openJournal(t, testrepo.New(t))
	for _, tc := range []struct {
		name string
		do   func(id string)
		want int64 // the day, -1 for none
	}{
		{"open", func(string) {}, -1},
		{"done", func(id string) { closeAt(t, r, id, true, at(3)) }, 3},
		{"reopened", func(id string) { closeAt(t, r, id, true, at(3)); closeAt(t, r, id, false, at(4)) }, -1},
		{"closed again", func(id string) {
			closeAt(t, r, id, true, at(3))
			closeAt(t, r, id, false, at(4))
			closeAt(t, r, id, true, at(5))
		}, 5},
		{"done, then cancelled", func(id string) {
			closeAt(t, r, id, true, at(3))
			labelAt(t, r, id, at(7), []string{cancelled}, nil)
		}, 7},
		{"cancelled, then done", func(id string) {
			labelAt(t, r, id, at(2), []string{cancelled}, nil)
			closeAt(t, r, id, true, at(3))
			labelAt(t, r, id, at(8), nil, []string{cancelled})
		}, 8},
		{"other labels since", func(id string) {
			closeAt(t, r, id, true, at(3))
			labelAt(t, r, id, at(9), []string{"plain"}, nil)
		}, 3},
		{"closed in two clones", func(id string) { closeAt(t, r, id, true, at(3)); closeAt(t, r, id, true, at(6)) }, 6},
		{"a clock that went back", func(id string) {
			closeAt(t, r, id, true, at(6))
			closeAt(t, r, id, false, at(6))
			closeAt(t, r, id, true, at(1))
		}, 6},
	} {
		id := create(t, r, tc.name)
		tc.do(id)
		got, found, err := r.ClosedAt(id)
		ok(t, err)
		if found != (tc.want >= 0) || found && !got.Equal(at(tc.want)) {
			t.Errorf("%s: %v, %v; want day %d", tc.name, got, found, tc.want)
		}
	}
	if _, _, err := r.ClosedAt("0123456789012345678901234567890123456789012345678901234567890123"); err == nil {
		t.Error("a task that is not there gave no error")
	}
}

func TestChangeManyAtWritesOnlyOnThatBoard(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openBulk(t, dir)
	ids := createTasks(t, r, 2)
	seen, err := r.BoardTip()
	ok(t, err)
	other := openBulk(t, dir)
	ok(t, other.SetTitle(ids[1], "renamed meanwhile"))
	moved, err := r.BoardTip()
	ok(t, err)

	add := []Change{{ID: ids[0], Add: []string{"new"}}}
	if err := r.ChangeManyAt(seen, add); !errors.Is(err, ErrBoardMoved) {
		t.Errorf("on a board that moved: %v, want ErrBoardMoved", err)
	}
	if tip, _ := r.BoardTip(); tip != moved {
		t.Error("the board was written")
	}
	ok(t, r.ChangeManyAt(moved, add))
	if got := bulkLabels(t, r)[ids[0]]; !slices.Equal(got, []string{"old", "new"}) {
		t.Errorf("labels = %v", got)
	}
}

func TestDropFilesNeedsTheBoard(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	create(t, r, "A")
	hash := storeFile(t, r, "a")
	seen, err := r.BoardTip()
	ok(t, err)
	create(t, r, "B")
	if err := r.DropFiles([]string{hash}, seen); !errors.Is(err, ErrBoardMoved) {
		t.Errorf("on a board that moved: %v, want ErrBoardMoved", err)
	}
	if err := r.DropFiles([]string{hash}, ""); err == nil {
		t.Error("without a board commit nothing may go")
	}
	if held := filesHeld(t, r); !slices.Equal(held, []string{hash}) {
		t.Errorf("held = %v, want the file", held)
	}
}

// Two clones that each cancel the same done ticket: the later time counts,
// whichever of the two the merge puts last.
func TestClosedAtCancelledInTwoClones(t *testing.T) {
	t.Parallel()

	inBothOrders(t, func(t *testing.T, s fileRepos, syncAll func()) {
		at := func(day int64) time.Time { return time.Unix(1700000000+day*86400, 0) }
		var ids []string
		change(t, s.a, func(r *Repo) {
			for _, title := range []string{"X", "Y"} {
				id := create(t, r, title)
				closeAt(t, r, id, true, at(3))
				ids = append(ids, id)
			}
		})
		syncAll()
		for dir, days := range map[string][2]int64{s.a: {5, 9}, s.b: {9, 5}} {
			change(t, dir, func(r *Repo) {
				for i, id := range ids {
					labelAt(t, r, id, at(days[i]), []string{"t:status:cancelled"}, nil)
				}
			})
		}
		syncAll()
		for where, dir := range map[string]string{"A": s.a, "B": s.b} {
			change(t, dir, func(r *Repo) {
				for i, id := range ids {
					if got, found, err := r.ClosedAt(id); err != nil || !found || !got.Equal(at(9)) {
						t.Errorf("%s, ticket %d: %v, %v, %v; want day 9", where, i, got, found, err)
					}
				}
			})
		}
	})
}

// A ref whose object git lost keeps no other from going, and can go itself.
// A ref that is named for something else than a blob is not a file's.
func TestDropFilesPastALostOne(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	r := openJournal(t, dir)
	create(t, r, "A")
	lost, good := storeFile(t, r, "lost"), storeFile(t, r, "good")
	board, err := r.BoardTip()
	ok(t, err)
	runGit(t, dir, "update-ref", fileRefPrefix+board, board)
	loseFile(t, dir, lost)

	ok(t, r.DropFiles([]string{good, board}, board))
	if refOf(t, dir, fileRefPrefix+good) != "" || refOf(t, dir, fileRefPrefix+lost) == "" {
		t.Error("the good file is still here, or the lost one went with it")
	}
	ok(t, r.DropFiles([]string{lost, board}, board))
	if refOf(t, dir, fileRefPrefix+lost) != "" {
		t.Error("the ref of the lost file is still here")
	}
	if refOf(t, dir, fileRefPrefix+board) != board {
		t.Error("a ref that is no file's went")
	}
}

func TestFileHistory(t *testing.T) {
	t.Parallel()

	h := func(c string) string { return strings.Repeat(c, 40) }
	at := func(s int64) time.Time { return time.Unix(addedAt+s, 0) }
	dir := testrepo.New(t)
	r := openJournal(t, dir)
	if got, err := r.FileHistory([]string{h("a")}); err != nil || len(got) != 0 {
		t.Errorf("no board: %v, %v", got, err)
	}
	const name = "a & \"b\" 画\u2028<.log"
	id := create(t, r, "A", fileLabel(1, h("a"), addedAt, name), fileLabel(2, h("b"), addedAt, "old.log"), fileLabel(3, h("f"), addedAt, "still.png"))
	ok(t, r.SetLabels(id, nil, []string{fileLabel(1, h("a"), addedAt, name)}))
	// A rename keeps the time the file was added at. A clock may be behind.
	labelAt(t, r, id, at(-500), []string{fileLabel(2, h("b"), addedAt, "new.md")}, []string{fileLabel(2, h("b"), addedAt, "old.log")})
	ok(t, r.SetLabels(id, nil, []string{fileLabel(2, h("b"), addedAt, "new.md")}))
	gone := create(t, r, "gone", fileLabel(1, h("c"), addedAt, "old.png"))
	ok(t, r.SetLabels(gone, []string{fileLabel(1, h("c"), addedAt, "c.png")}, []string{fileLabel(1, h("c"), addedAt, "old.png")}))
	ok(t, r.Remove(gone))
	broken := "t:file:9:" + h("d") + ":a newer form"
	ok(t, r.SetLabels(id, []string{broken}, nil))
	// Only a text that looks like a record.
	create(t, r, "t:file:1:"+h("e")+":1:1:-:e.log")

	// None of this changes what is found.
	for key, value := range map[string]string{
		"color.ui": "always", "color.diff": "always", "diff.external": "false", "diff.renames": "copies", "log.showSignature": "true",
		"core.pager": "false", "log.mailmap": "true", "log.diffMerges": "off", "log.showRoot": "false", "diff.relative": "true",
		"diff.x.textconv": "false", "diff.x.binary": "true", "diff.noprefix": "true", "diff.context": "0", "format.pretty": "oneline", "log.follow": "true",
		"diff.orderFile": filepath.Join(t.TempDir(), "missing"),
	} {
		runGit(t, dir, "config", key, value)
	}
	attributes := filepath.Join(t.TempDir(), "attributes")
	ok(t, os.WriteFile(attributes, []byte("* diff=x\nops -diff\n"), 0o644))
	runGit(t, dir, "config", "core.attributesFile", attributes)

	got, err := r.FileHistory([]string{h("a"), h("b"), h("c"), h("d"), h("e"), h("9")})
	ok(t, err)
	names := map[string]string{}
	for hash, f := range got {
		if f.Hash != hash {
			t.Errorf("%s has the record of %s", hash, f.Hash)
		}
		names[hash] = f.Name
	}
	if want := map[string]string{h("a"): name, h("b"): "new.md", h("c"): "c.png", h("d"): ""}; !maps.Equal(names, want) {
		t.Errorf("names = %q, want %q", names, want)
	}
	if f := got[h("a")]; f.Bytes != 4 || f.Format != "png" || got[h("d")].Bytes != 0 {
		t.Errorf("records = %+v", got)
	}
}

// What another clone wrote is found as well, its merge included.
func TestFileHistoryPastAMerge(t *testing.T) {
	t.Parallel()

	remote := newRemote(t)
	a, b := newClone(t, remote), newClone(t, remote)
	writeTask(t, a, "A")
	syncFilesOK(t, a, nil)
	syncFilesOK(t, b, nil)
	hash := strings.Repeat("a", 40)
	rb := openJournal(t, b)
	id := create(t, rb, "B", fileLabel(1, hash, addedAt, "old.log"))
	ok(t, rb.SetLabels(id, []string{fileLabel(1, hash, addedAt, "new.log")}, []string{fileLabel(1, hash, addedAt, "old.log")}))
	ok(t, rb.SetLabels(id, nil, []string{fileLabel(1, hash, addedAt, "new.log")}))
	writeTask(t, a, "A2")
	syncFilesOK(t, b, nil)
	syncFilesOK(t, a, nil)
	got, err := openJournal(t, a).FileHistory([]string{hash})
	ok(t, err)
	if got[hash].Name != "new.log" {
		t.Errorf("found %+v, want new.log", got)
	}
}
