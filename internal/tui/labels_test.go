package tui

import (
	"strings"
	"testing"
)

func labelBoardSpecs() []taskSpec {
	specs := standardSpecs()
	for i := range specs {
		switch specs[i].id {
		case idAC3:
			specs[i].labels = []string{"plan", "spec"}
		case idAD7:
			specs[i].labels = []string{"todo/ui"}
		case idAE2:
			specs[i].labels = []string{"x", "y"}
		case idAF9:
			specs[i].labels = []string{"y"}
		}
	}
	return specs
}

func labelModel(t *testing.T, src *fakeSource, f *fakeEditor) *Model {
	t.Helper()
	m := editorModel(t, src, f)
	m.all = true
	m.rebuild()
	return m
}

func TestTodoKeyTogglesCursorTask(t *testing.T) {
	src := source(board(t, labelBoardSpecs()...))
	m := labelModel(t, src, &fakeEditor{})
	cursorTo(t, m, idCJ5, "")
	send(m, "t")
	wantCalls(t, src, "SetLabels "+idCJ5+" add=[todo] remove=[]")
	if src.summary.Verb != "todo" {
		t.Errorf("verb = %q", src.summary.Verb)
	}
	send(m, "t")
	wantCalls(t, src, "SetLabels "+idCJ5+" add=[todo] remove=[]", "SetLabels "+idCJ5+" add=[] remove=[todo]")
	if src.summary.Verb != "untodo" {
		t.Errorf("verb = %q", src.summary.Verb)
	}
}

func TestTodoKeyOnMarkedMixed(t *testing.T) {
	src := source(board(t, labelBoardSpecs()...))
	m := labelModel(t, src, &fakeEditor{})
	cursorTo(t, m, idAD7, "")
	send(m, "space")
	cursorTo(t, m, idCJ5, "")
	send(m, "space", "t")
	wantCalls(t, src, "SetLabels "+idCJ5+" add=[todo] remove=[]")
	if src.commands != 1 {
		t.Errorf("commands = %d", src.commands)
	}

	specs := labelBoardSpecs()
	for i := range specs {
		if specs[i].id == idCJ5 {
			specs[i].labels = []string{"todo"}
		}
	}
	src = source(board(t, specs...))
	m = labelModel(t, src, &fakeEditor{})
	cursorTo(t, m, idAD7, "")
	send(m, "space")
	cursorTo(t, m, idCJ5, "")
	send(m, "space", "t")
	wantCalls(t, src,
		"SetLabels "+idAD7+" add=[] remove=[todo/ui]",
		"SetLabels "+idCJ5+" add=[] remove=[todo]")
	if src.commands != 1 {
		t.Errorf("commands = %d", src.commands)
	}
}

func TestLabelPromptPrefilledWithCursorLabels(t *testing.T) {
	src := source(board(t, labelBoardSpecs()...))
	m := labelModel(t, src, &fakeEditor{})
	cursorTo(t, m, idAC3, "")
	send(m, "L")
	if got := m.prompt.line.String(); got != "plan spec" {
		t.Fatalf("prefill = %q", got)
	}
	send(m, "ctrl+u")
	if got := m.prompt.line.String(); got != "" {
		t.Fatalf("after ctrl+u = %q", got)
	}
	for _, r := range "spec ui" {
		send(m, string(r))
	}
	send(m, "enter")
	wantCalls(t, src, "SetLabels "+idAC3+" add=[ui] remove=[plan]")
	if src.summary.Verb != "label" {
		t.Errorf("verb = %q", src.summary.Verb)
	}
}

func TestLabelPromptKeepsLabelsNotShared(t *testing.T) {
	src := source(board(t, labelBoardSpecs()...))
	m := labelModel(t, src, &fakeEditor{})
	cursorTo(t, m, idAE2, "")
	send(m, "space")
	cursorTo(t, m, idAF9, "")
	send(m, "space", "L")
	if got := m.prompt.line.String(); got != "y" {
		t.Fatalf("prefill = %q", got)
	}
	send(m, " ", "z", "enter")
	wantCalls(t, src,
		"SetLabels "+idAE2+" add=[z] remove=[]",
		"SetLabels "+idAF9+" add=[z] remove=[]")
	if got := strings.Join(src.Board().Tasks[idAE2].Labels, " "); got != "x y z" {
		t.Errorf("labels = %q", got)
	}
}

func TestLabelPromptBadLabelShowsError(t *testing.T) {
	src := source(board(t, labelBoardSpecs()...))
	m := labelModel(t, src, &fakeEditor{})
	cursorTo(t, m, idCJ5, "")
	send(m, "L")
	for _, r := range "t:bad" {
		send(m, string(r))
	}
	send(m, "enter")
	wantCalls(t, src)
	if !strings.Contains(m.msg, "t:bad") {
		t.Errorf("status = %q", m.msg)
	}
}

func TestLabelPromptRefusesTodoAll(t *testing.T) {
	src := source(board(t, labelBoardSpecs()...))
	m := labelModel(t, src, &fakeEditor{})
	cursorTo(t, m, idCJ5, "")
	send(m, "L")
	for _, r := range "todo/all" {
		send(m, string(r))
	}
	send(m, "enter")
	wantCalls(t, src)
	if !strings.Contains(m.msg, "todo/all") || !strings.Contains(m.msg, "reserved") {
		t.Errorf("status = %q", m.msg)
	}
}

func TestCommentKeyAddsComment(t *testing.T) {
	src := source(board(t, labelBoardSpecs()...))
	f := &fakeEditor{saved: "note"}
	m := labelModel(t, src, f)
	cursorTo(t, m, idAD7, "")
	edited(t, m, send(m, "n"))
	wantCalls(t, src, "AddComment "+idAD7+` "note"`)
	if src.summary.Verb != "comment" {
		t.Errorf("verb = %q", src.summary.Verb)
	}

	src = source(board(t, labelBoardSpecs()...))
	m = labelModel(t, src, &fakeEditor{saved: "  \n\t\n"})
	cursorTo(t, m, idAD7, "")
	edited(t, m, send(m, "n"))
	wantCalls(t, src)
}

func TestCommentKeyOnACategoryHeaderDoesNothing(t *testing.T) {
	src := source(board(t, labelBoardSpecs()...))
	f := &fakeEditor{saved: "note"}
	m := labelModel(t, src, f)
	cursorTo(t, m, "", "legacy:backend")
	if cmd := send(m, "n"); cmd != nil {
		t.Error("n on a header started an editor")
	}
	if m.mode != modeNormal || f.args != nil {
		t.Errorf("mode = %v, editor args = %v", m.mode, f.args)
	}
	wantCalls(t, src)
}

func TestLabelKeysRefuseStubs(t *testing.T) {
	for _, k := range []string{"t", "L", "n"} {
		src := source(newerBoard(t))
		m := sized(New(src, Options{Editor: []string{"false"}}), 80, 20)
		cursorTo(t, m, idNewer, "")
		if cmd := send(m, k); cmd != nil {
			t.Errorf("%s started the editor", k)
		}
		if m.mode == modePrompt {
			t.Errorf("%s opened a prompt", k)
		}
		if want := idNewer[:7] + " needs a newer tasker"; m.msg != want {
			t.Errorf("%s: status = %q, want %q", k, m.msg, want)
		}
		wantCalls(t, src)
	}
}

func TestLabelPromptLeavesUnparsableLabelsAlone(t *testing.T) {
	specs := labelBoardSpecs()
	for i := range specs {
		if specs[i].id == idAE2 {
			specs[i].labels = []string{"good first issue", "x"}
		}
	}
	src := source(board(t, specs...))
	m := labelModel(t, src, &fakeEditor{})
	cursorTo(t, m, idAE2, "")
	send(m, "L")
	if got := m.prompt.line.String(); got != "x" {
		t.Fatalf("prefill = %q, want x", got)
	}
	send(m, " ", "y", "enter")
	wantCalls(t, src, "SetLabels "+idAE2+" add=[y] remove=[]")
	if got := strings.Join(src.Board().Tasks[idAE2].Labels, "|"); got != "good first issue|x|y" {
		t.Errorf("labels = %q", got)
	}
}

func TestPromptPrefillIsFiltered(t *testing.T) {
	specs := labelBoardSpecs()
	for i := range specs {
		if specs[i].id == idAD7 {
			specs[i].title = "Red \x1b[31mtitle"
		}
	}
	src := source(board(t, specs...))
	m := labelModel(t, src, &fakeEditor{})
	cursorTo(t, m, idAD7, "")
	send(m, "e")
	if got := m.edit.line.String(); strings.ContainsRune(got, 0x1b) {
		t.Errorf("e prefill = %q holds ESC", got)
	}
}

// L that changes no label writes nothing and says so.
func TestLabelPromptNothingToWrite(t *testing.T) {
	src := source(board(t, labelBoardSpecs()...))
	m := labelModel(t, src, &fakeEditor{})
	cursorTo(t, m, idAC3, "")
	send(m, "L", "enter")
	wantCalls(t, src)
	if m.msg != "nothing written: no label changed" || m.msgWarn {
		t.Errorf("status = %q (warn %v)", m.msg, m.msgWarn)
	}
}

// A label write whose board cannot be read back lists what landed, as every
// other batch write does.
func TestLabelReadBackFailureListsWhatLanded(t *testing.T) {
	src := source(board(t, labelBoardSpecs()...))
	src.writeErr = errReadBack
	m := labelModel(t, src, &fakeEditor{})
	cursorTo(t, m, idAE2, "")
	send(m, "space")
	cursorTo(t, m, idAF9, "")
	send(m, "space", "L", " ", "z", "enter")
	wantLanded(t, m, src, idAE2)
}

// A read-back failure lists only the tasks whose labels changed.
func TestLabelReadBackFailureListsOnlyChangedTasks(t *testing.T) {
	src := source(board(t, labelBoardSpecs()...))
	src.writeErr = errReadBack
	src.failAfter = 1
	src.noopLabels = map[string]bool{idAE2: true}
	m := labelModel(t, src, &fakeEditor{})
	cursorTo(t, m, idAE2, "")
	send(m, "space")
	cursorTo(t, m, idAF9, "")
	send(m, "space", "L", " ", "z", "enter")
	wantLanded(t, m, src, idAF9)
}

func TestLabelPromptKeepsAnExistingTodoAll(t *testing.T) {
	specs := labelBoardSpecs()
	for i := range specs {
		if specs[i].id == idAE2 {
			specs[i].labels = []string{"todo/all", "x"}
		}
	}
	src := source(board(t, specs...))
	m := labelModel(t, src, &fakeEditor{})
	cursorTo(t, m, idAE2, "")
	send(m, "L", " ", "z", "enter")
	wantCalls(t, src, "SetLabels "+idAE2+" add=[z] remove=[]")
	if strings.Contains(m.msg, "reserved") {
		t.Errorf("status = %q", m.msg)
	}
}

// A label with a joined emoji is in the box like any other, so it can be
// removed there (g7/c8bd1f6).
func TestLabelPromptHoldsAJoinedEmoji(t *testing.T) {
	const emoji = "\U0001F469\u200d\U0001F4BB"
	specs := labelBoardSpecs()
	for i := range specs {
		if specs[i].id == idAE2 {
			specs[i].labels = []string{emoji}
		}
	}
	m := labelModel(t, source(board(t, specs...)), &fakeEditor{})
	cursorTo(t, m, idAE2, "")
	send(m, "L")
	if got := m.prompt.line.String(); got != emoji {
		t.Errorf("prefill = %q, want %q", got, emoji)
	}
}
