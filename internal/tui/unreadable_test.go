package tui

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

const (
	idNewer = "9nw0000000000000000000000000000000000nw0"
	idBad   = "8bd0000000000000000000000000000000000bd0"
)

func newerBoard(t *testing.T) *task.Board {
	return stubBoard(t, task.Unreadable{ID: idNewer, Newer: true})
}

func TestStatusBarShowsUnreadableCount(t *testing.T) {
	src := source(newerBoard(t))
	m := sized(New(src, Options{Color: true}), 80, 14)
	right, _ := m.statusRight()
	if want := m.styles().Warn("1 task needs a newer tasker"); right != want {
		t.Errorf("statusRight = %q, want %q", right, want)
	}

	m.msg = "hello"
	if right, _ := m.statusRight(); !strings.Contains(right, "hello") {
		t.Errorf("message does not win: %q", right)
	}
	m.msg, m.status = "", "reload failed: boom"
	if right, _ := m.statusRight(); !strings.Contains(right, "reload failed") {
		t.Errorf("reload error does not win: %q", right)
	}
	m.status = ""

	// It wins over the repairs count.
	src.boards[0].Repairs = []task.Repair{{TaskID: idAB1}}
	if right, _ := m.statusRight(); !strings.Contains(right, "needs a newer tasker") {
		t.Errorf("repairs count wins: %q", right)
	}
}

func TestStatusBarOnlyDamaged(t *testing.T) {
	m := sized(New(source(stubBoard(t, task.Unreadable{ID: idBad})), Options{}), 80, 14)
	if right, _ := m.statusRight(); !strings.Contains(right, "1 cannot be read") {
		t.Errorf("statusRight = %q", right)
	}
}

func TestUnreadableGroupIsNotACategory(t *testing.T) {
	const want = "needs a newer tasker is not a category"
	for _, key := range []string{"e", "J", "K", "c"} {
		src := source(newerBoard(t))
		m := sized(New(src, Options{}), 80, 20)
		cursorTo(t, m, "", task.UnreadableGroup)
		send(m, key)
		if m.mode != modeNormal {
			t.Errorf("%s opened a prompt", key)
		}
		wantCalls(t, src)
		if m.msg != want || !m.msgWarn {
			t.Errorf("%s: status = %q warn=%t", key, m.msg, m.msgWarn)
		}
	}

	// A category's J never swaps it with the group.
	src := source(newerBoard(t))
	m := sized(New(src, Options{}), 80, 20)
	send(m, "home", "J")
	wantCalls(t, src)

	// Moving a story into it is refused before any write.
	src = source(newerBoard(t))
	m = sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, idAB1, "")
	send(m, "#")
	for _, r := range task.UnreadableGroup {
		send(m, string(r))
	}
	send(m, "enter")
	wantCalls(t, src)
	if m.msg != want {
		t.Errorf("move into group: status = %q", m.msg)
	}
}

// Every writing key on a ?? row refuses before it prompts or confirms.
func TestStubRowRefusesActions(t *testing.T) {
	for _, key := range []string{"s", "r", "d", "x", "R", "J", "K", "m", "e", "#", "c", "C", "enter"} {
		src := source(newerBoard(t))
		m := sized(New(src, Options{}), 80, 20)
		cursorTo(t, m, idNewer, "")
		send(m, key)
		wantCalls(t, src)
		if m.mode != modeNormal {
			t.Errorf("%s opened a prompt or question", key)
		}
		if want := idNewer[:7] + " needs a newer tasker"; m.msg != want || !m.msgWarn {
			t.Errorf("%s: status = %q, want %q", key, m.msg, want)
		}
	}
}

// # over a batch holding a stub is refused whole, before the prompt.
func TestSetCategoryBatchWithAStubIsRefused(t *testing.T) {
	src := source(newerBoard(t))
	m := sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, idAB1, "")
	send(m, "space")
	cursorTo(t, m, idNewer, "")
	send(m, "space")
	cursorTo(t, m, idAB1, "")
	send(m, "#")
	if m.mode != modeNormal {
		t.Fatal("# opened a prompt")
	}
	wantCalls(t, src)
	if want := idNewer[:7] + " needs a newer tasker"; m.msg != want {
		t.Errorf("status = %q, want %q", m.msg, want)
	}
}

const idNewer2 = "9nw2000000000000000000000000000000000nw2"

// filedBoard is the standard stories plus stubs N1 and N2, story F1 filed
// under N1 and F2 under N2.
func filedBoard(t *testing.T) *task.Board {
	t.Helper()
	var snaps []task.Snapshot
	for _, s := range standardSpecs() {
		snaps = append(snaps, task.Snapshot{ID: s.id, Title: s.title,
			Labels: []string{task.AliasPrefix + s.alias, task.OrdPrefix + s.ord}})
	}
	snaps = append(snaps,
		task.Snapshot{ID: idAF9[:36] + "f001", Title: "Filed one",
			Labels: []string{task.AliasPrefix + "f1", task.OrdPrefix + "d", task.CatPrefix + idNewer}},
		task.Snapshot{ID: idAF9[:36] + "f002", Title: "Filed two",
			Labels: []string{task.AliasPrefix + "f2", task.OrdPrefix + "e", task.CatPrefix + idNewer2}})
	b := task.NewBoardWith(snaps, []task.Unreadable{{ID: idNewer, Newer: true}, {ID: idNewer2, Newer: true}})
	if len(b.Repairs) != 0 {
		t.Fatalf("fixture board needed repairs: %v", b.Repairs)
	}
	return b
}

// c beside a story filed under a stub would file a new story under it, which
// the source refuses as it refuses the stub: the TUI says so before asking.
func TestCreateBesideAFiledStoryIsRefused(t *testing.T) {
	src := source(filedBoard(t))
	m := sized(New(src, Options{}), 80, 30)
	cursorTo(t, m, idAF9[:36]+"f001", "")
	send(m, "c")
	if m.mode != modeNormal {
		t.Fatal("c opened a prompt")
	}
	wantCalls(t, src)
	if want := idNewer[:7] + " needs a newer tasker"; m.msg != want {
		t.Errorf("status = %q, want %q", m.msg, want)
	}
}

// J and K never treat a stub, or a story filed under another stub, as a
// sibling: at that edge nothing is written and nothing is said.
func TestStubsAreNotSiblings(t *testing.T) {
	for name, c := range map[string]struct {
		id, key string
	}{
		"last uncategorized J": {idZZ1, "J"},
		"filed J":              {idAF9[:36] + "f001", "J"},
		"filed K":              {idAF9[:36] + "f002", "K"},
	} {
		src := source(filedBoard(t))
		m := sized(New(src, Options{}), 80, 30)
		cursorTo(t, m, c.id, "")
		send(m, c.key)
		wantCalls(t, src)
		if m.msg != "" {
			t.Errorf("%s: status = %q, want none", name, m.msg)
		}
	}
}

func TestEditOfStubRowIsRefusedBeforeTheEditor(t *testing.T) {
	src := source(newerBoard(t))
	m := sized(New(src, Options{Editor: []string{"false"}}), 80, 20)
	cursorTo(t, m, idNewer, "")
	if cmd := send(m, "E"); cmd != nil {
		t.Error("E on a stub started the editor")
	}
	if want := idNewer[:7] + " needs a newer tasker"; m.msg != want {
		t.Errorf("status = %q, want %q", m.msg, want)
	}
}

func TestBatchWithAStubIsRefused(t *testing.T) {
	src := source(newerBoard(t))
	m := sized(New(src, Options{}), 80, 20)
	cursorTo(t, m, idAB1, "")
	send(m, "space")
	cursorTo(t, m, idNewer, "")
	send(m, "space", "d")
	wantCalls(t, src)
	if !strings.Contains(m.msg, "needs a newer tasker") {
		t.Errorf("status = %q", m.msg)
	}
	if tk := src.Board().Tasks[idAB1]; tk.Status != task.StatusPending {
		t.Errorf("readable task changed: %v", tk.Status)
	}
}

func TestRootCatOfATaskUnderAStub(t *testing.T) {
	const (
		idChild = "7ch0000000000000000000000000000000000ch0"
		idStory = "6st0000000000000000000000000000000000st0"
		idSub   = "5sb0000000000000000000000000000000000sb0"
	)
	b := task.NewBoardWith([]task.Snapshot{
		{ID: idChild, Title: "child", Labels: []string{task.AliasPrefix + "c1", task.OrdPrefix + "m", task.ParentPrefix + idNewer}},
		{ID: idStory, Title: "story", Labels: []string{task.AliasPrefix + "s1", task.OrdPrefix + "n", task.CatPrefix + idNewer}},
		{ID: idSub, Title: "sub", Labels: []string{task.AliasPrefix + "s2", task.OrdPrefix + "m", task.ParentPrefix + idStory}},
	}, []task.Unreadable{{ID: idNewer, Newer: true}})
	m := sized(New(source(b), Options{}), 80, 20)
	for _, id := range []string{idNewer, idChild, idStory, idSub} {
		if got := m.rootCat(id); got != task.UnreadableGroup {
			t.Errorf("rootCat(%s) = %q, want %q", id[:3], got, task.UnreadableGroup)
		}
	}
}
