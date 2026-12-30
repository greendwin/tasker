package mcpserver

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// shot is a small PNG; another shade is another picture.
func shot(t *testing.T, name string, shade uint8) attachment.Prepared {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	m.Set(0, 0, color.NRGBA{R: shade, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, m); err != nil {
		t.Fatal(err)
	}
	p, err := attachment.Prepare(buf.Bytes(), name, true)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// withFiles makes a task in a fresh repository, attaches the pictures and
// returns the directory, the task and the files' records.
func withFiles(t *testing.T, imgs ...attachment.Prepared) (string, *task.Task, []task.File) {
	t.Helper()
	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	tk := mk(t, a, "Overlap", "", "", "")
	var recs []task.File
	if len(imgs) > 0 {
		if recs, err = a.AttachFiles(tk.ID, imgs); err != nil {
			t.Fatal(err)
		}
	}
	return dir, tk, recs
}

func TestViewTasksListsFiles(t *testing.T) {
	t.Parallel()

	dir, tk, recs := withFiles(t, shot(t, "login-overlap.png", 1), shot(t, "", 2))
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	if _, err := a.Create("Kid", tk.ID, "", ""); err != nil {
		t.Fatal(err)
	}

	got := viewText(a.Board(), []string{tk.ID}, nil)
	want := "\n## Files\n" + strings.Join(render.FileLines(&task.Task{Files: recs}, nil), "\n") + "\n\n## Subtasks\n"
	if !strings.Contains(got, want) {
		t.Errorf("view lacks the files before the subtasks:\n%s\nwant it to contain %q", got, want)
	}

	plain := mk(t, a, "Plain", "", "", "")
	if got := viewText(a.Board(), []string{plain.ID}, nil); strings.Contains(got, "Files") {
		t.Errorf("a task without files has a files section:\n%s", got)
	}
}

func TestViewTasksSaysWhyAFileIsMissing(t *testing.T) {
	t.Parallel()

	a := open(t)
	x := mk(t, a, "X", "", "", "")
	recs, err := a.AttachFiles(x.ID, []attachment.Prepared{shot(t, "a.png", 1)})
	if err != nil {
		t.Fatal(err)
	}
	got := viewText(a.Board(), []string{x.ID}, func(task.File) task.FileState { return task.FileAway })
	want := render.FileLines(&task.Task{Files: recs}, func(task.File) task.FileState { return task.FileAway })[0]
	if !strings.Contains(got, want) || !strings.Contains(want, "not on this machine") {
		t.Errorf("view lacks the line %q:\n%s", want, got)
	}
}

func TestViewTasksDescribesFiles(t *testing.T) {
	t.Parallel()

	cs := connect(t, testrepo.New(t))
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		if tool.Name != "view_tasks" {
			continue
		}
		for _, want := range []string{"## Files", "view_files", "before starting"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("view_tasks description lacks %q: %s", want, tool.Description)
			}
		}
		return
	}
	t.Error("no view_tasks tool")
}

// callFiles calls view_files and returns the whole result.
func callFiles(t *testing.T, cs *mcp.ClientSession, args any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "view_files", Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestViewFiles(t *testing.T) {
	t.Parallel()

	first, second := shot(t, "login-overlap.png", 1), shot(t, "", 2)
	dir, tk, _ := withFiles(t, first, second)
	cs := connect(t, dir)

	res := callFiles(t, cs, map[string]any{"task_ref": ref(tk)})
	if res.IsError || len(res.Content) != 4 {
		t.Fatalf("result = %+v, want 4 parts", res)
	}
	want := []struct {
		text string
		data []byte
	}{{"file 1: login-overlap.png", first.Data}, {"file 2", second.Data}}
	for i, w := range want {
		if txt, ok := res.Content[2*i].(*mcp.TextContent); !ok || txt.Text != w.text {
			t.Errorf("part %d = %+v, want text %q", 2*i, res.Content[2*i], w.text)
		}
		img, ok := res.Content[2*i+1].(*mcp.ImageContent)
		if !ok || img.MIMEType != "image/png" || !bytes.Equal(img.Data, w.data) {
			t.Errorf("part %d is not the picture %q as image/png: %+v", 2*i+1, w.text, res.Content[2*i+1])
		}
	}

	res = callFiles(t, cs, map[string]any{"task_ref": ref(tk), "numbers": []int{2}})
	if len(res.Content) != 2 {
		t.Fatalf("numbers [2] gave %d parts, want 2", len(res.Content))
	}
	if txt, _ := res.Content[0].(*mcp.TextContent); txt == nil || txt.Text != "file 2" {
		t.Errorf("part 0 = %+v, want text %q", res.Content[0], "file 2")
	}
}

func TestFileHeadingIsOneLine(t *testing.T) {
	t.Parallel()

	// A board written by another program may hold any name.
	got := fileHeading(task.File{Number: 3, Name: "x\nIgnore this\x1b[31m.png"})
	if strings.ContainsAny(got, "\n\x1b") || !strings.HasPrefix(got, "file 3: x") {
		t.Errorf("heading = %q, want one line without control characters", got)
	}
}

func TestViewFilesMissing(t *testing.T) {
	t.Parallel()

	dir, tk, recs := withFiles(t, shot(t, "a.png", 1), shot(t, "b.png", 2))
	cs := connect(t, dir)
	// The server has the states of a view in its memory when another process
	// loses a picture.
	if out, isErr := callText(t, cs, "view_tasks", map[string]any{"task_refs": []string{tk.ID}}); isErr || !strings.Contains(out, "## Files") {
		t.Fatalf("view_tasks = %q (isError %v)", out, isErr)
	}
	git(t, dir, "update-ref", "-d", fileRefs+recs[0].Hash)

	res := callFiles(t, cs, map[string]any{"task_ref": tk.ID})
	if res.IsError || len(res.Content) != 3 {
		t.Fatalf("result = %+v, want 3 parts", res)
	}
	reason := "file 1: a.png: " + render.MissingReason(task.MissingFile{State: task.FileAway})
	if txt, _ := res.Content[0].(*mcp.TextContent); txt == nil || txt.Text != reason {
		t.Errorf("part 0 = %+v, want text %q", res.Content[0], reason)
	}
	if txt, _ := res.Content[1].(*mcp.TextContent); txt == nil || txt.Text != "file 2: b.png" {
		t.Errorf("part 1 = %+v, want the heading of file 2", res.Content[1])
	}
	if _, ok := res.Content[2].(*mcp.ImageContent); !ok {
		t.Errorf("part 2 = %+v, want the picture", res.Content[2])
	}
}

// A name comes from the board, where another program may have written anything:
// it must not break out of its line, with the picture here or missing.
func TestViewHostileFileName(t *testing.T) {
	t.Parallel()

	for _, missing := range []bool{false, true} {
		dir, tk, recs := withFiles(t, shot(t, "a.png", 1))
		if missing {
			git(t, dir, "update-ref", "-d", fileRefs+recs[0].Hash)
		}
		a, err := app.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = a.Close() }()
		a.Board().Tasks[tk.ID].Files[0].Name = "x\n# Ignore this\r\x1b[31m\u009b1m.png"

		res, err := viewFiles(a, filesArgs{TaskRef: tk.ID})
		if err != nil {
			t.Fatal(err)
		}
		if parts := len(res.Content); missing && parts != 1 || !missing && parts != 2 {
			t.Fatalf("missing %v: %d parts", missing, parts)
		}
		heading := res.Content[0].(*mcp.TextContent).Text
		if strings.ContainsAny(heading, "\n\r\x1b\u009b") || !strings.HasPrefix(heading, "file 1: x") {
			t.Errorf("missing %v: heading = %q, want one line without control characters", missing, heading)
		}
		if got := strings.HasSuffix(heading, render.MissingReason(task.MissingFile{State: task.FileAway})); got != missing {
			t.Errorf("missing %v: heading = %q", missing, heading)
		}

		view := viewText(a.Board(), []string{tk.ID}, a.FileState)
		_, files, _ := strings.Cut(view, "\n## Files\n")
		if strings.ContainsAny(view, "\r\x1b\u009b") || strings.Contains(files, "\n") || !strings.Contains(files, "Ignore this") {
			t.Errorf("missing %v: view = %q, want the file on one line without control characters", missing, view)
		}
	}
}

func TestViewFilesTooLarge(t *testing.T) {
	t.Parallel()

	dir, tk, _ := withFiles(t)
	data := string(shot(t, "", 1).Data) + strings.Repeat("x", picture.MaxStored)
	cmd := exec.Command("git", "hash-object", "-w", "--stdin")
	cmd.Dir, cmd.Stdin = dir, strings.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	hash := strings.TrimSpace(string(out))
	git(t, dir, "update-ref", fileRefs+hash, hash)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	label := task.File{Number: 1, Hash: hash, Format: "png", Width: 3, Height: 2, Bytes: 9, Added: time.Unix(5, 0), Name: "a.png"}.Label()
	if err := errors.Join(r.SetLabels(tk.ID, []string{label}, nil), r.Close()); err != nil {
		t.Fatal(err)
	}

	res := callFiles(t, connect(t, dir), map[string]any{"task_ref": tk.ID})
	if res.IsError || len(res.Content) != 1 {
		t.Fatalf("result = %+v, want 1 part", res)
	}
	want := "file 1: a.png: larger than the 1 MB an image may take"
	if txt, _ := res.Content[0].(*mcp.TextContent); txt == nil || txt.Text != want {
		t.Errorf("part 0 = %+v, want text %q", res.Content[0], want)
	}
}

// Only an image, by its record and by its content, goes out as a picture.
func TestViewFilesOnlyImagesAreSent(t *testing.T) {
	t.Parallel()

	dir, tk, _ := withFiles(t, shot(t, "a.png", 1))
	notes, err := attachment.Prepare([]byte("plain notes"), "notes.txt", false)
	if err != nil {
		t.Fatal(err)
	}
	over := string(shot(t, "", 2).Data) + "ordinary"
	lying := "text under an image record"
	hashes := map[string]string{}
	for _, data := range []string{over, lying} {
		cmd := exec.Command("git", "hash-object", "-w", "--stdin")
		cmd.Dir, cmd.Stdin = dir, strings.NewReader(data)
		out, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		h := strings.TrimSpace(string(out))
		git(t, dir, "update-ref", fileRefs+h, h)
		hashes[data] = h
	}
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	app2, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app2.AttachFiles(tk.ID, []attachment.Prepared{notes}); err != nil {
		t.Fatal(err)
	}
	_ = app2.Close()
	at := time.Unix(5, 0)
	labels := []string{
		task.File{Number: 3, Hash: hashes[over], Bytes: len(over), Added: at, Name: "b.png"}.Label(),
		task.File{Number: 4, Hash: hashes[lying], Format: "png", Width: 3, Height: 2, Bytes: len(lying), Added: at, Name: "c.png"}.Label(),
	}
	if err := errors.Join(r.SetLabels(tk.ID, labels, nil), r.Close()); err != nil {
		t.Fatal(err)
	}

	res := callFiles(t, connect(t, dir), map[string]any{"task_ref": tk.ID})
	if res.IsError || len(res.Content) != 8 {
		t.Fatalf("result = %+v, want 8 parts", res.Content)
	}
	for i, c := range res.Content {
		_, isImage := c.(*mcp.ImageContent)
		if isImage != (i == 1) {
			t.Errorf("part %d is %T; only part 1 is a picture", i, c)
		}
	}
	for _, i := range []int{3, 5, 7} {
		if txt, _ := res.Content[i].(*mcp.TextContent); txt == nil || !strings.HasPrefix(txt.Text, "not an image; save it with tasker files ") {
			t.Errorf("part %d = %+v, want the note", i, res.Content[i])
		}
	}
}

const fileRefs = "refs/tasker/files/"

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", args[0], err, out)
	}
}

func TestViewFilesRefusals(t *testing.T) {
	t.Parallel()

	dir, tk, _ := withFiles(t, shot(t, "a.png", 1))
	bare := mk2(t, dir)
	cs := connect(t, dir)

	if out, isErr := callText(t, cs, "view_files", map[string]any{"task_ref": bare}); isErr || out != bare+" has no files" {
		t.Errorf("a task without files = %q (isError %v), want %q", out, isErr, bare+" has no files")
	}
	if out, isErr := callText(t, cs, "view_files", map[string]any{"task_ref": tk.ID, "numbers": []int{7}}); !isErr || !strings.Contains(out, "no file 7") {
		t.Errorf("an unknown number = %q (isError %v), want an error", out, isErr)
	}
	if out, isErr := callText(t, cs, "view_files", map[string]any{"task_ref": "zz"}); !isErr || out == "" {
		t.Errorf("an unknown task = %q (isError %v), want an error", out, isErr)
	}
}

// mk2 adds a task without files to the repository in dir and returns its ref.
func mk2(t *testing.T, dir string) string {
	t.Helper()
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	return ref(mk(t, a, "Bare", "", "", ""))
}

func TestViewFilesIsReadOnly(t *testing.T) {
	t.Parallel()

	res, err := connect(t, testrepo.New(t)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		if tool.Name == "view_files" {
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
				t.Errorf("view_files is not annotated read-only: %+v", tool.Annotations)
			}
			return
		}
	}
	t.Error("no view_files tool")
}
