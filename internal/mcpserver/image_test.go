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
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// shot is a small PNG; another shade is another picture.
func shot(t *testing.T, name string, shade uint8) picture.Prepared {
	t.Helper()
	m := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	m.Set(0, 0, color.NRGBA{R: shade, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, m); err != nil {
		t.Fatal(err)
	}
	p, err := picture.Prepare(buf.Bytes(), name, true)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// withImages makes a task in a fresh repository, attaches the pictures and
// returns the directory, the task and the images' records.
func withImages(t *testing.T, imgs ...picture.Prepared) (string, *task.Task, []task.Image) {
	t.Helper()
	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	tk := mk(t, a, "Overlap", "", "", "")
	var recs []task.Image
	if len(imgs) > 0 {
		if recs, err = a.AttachImages(tk.ID, imgs); err != nil {
			t.Fatal(err)
		}
	}
	return dir, tk, recs
}

func TestViewTasksListsImages(t *testing.T) {
	t.Parallel()

	dir, tk, recs := withImages(t, shot(t, "login-overlap.png", 1), shot(t, "", 2))
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	if _, err := a.Create("Kid", tk.ID, "", ""); err != nil {
		t.Fatal(err)
	}

	got := viewText(a.Board(), []string{tk.ID}, nil)
	want := "\n## Images\n" + strings.Join(render.ImageLines(recs, nil), "\n") + "\n\n## Subtasks\n"
	if !strings.Contains(got, want) {
		t.Errorf("view lacks the images before the subtasks:\n%s\nwant it to contain %q", got, want)
	}

	plain := mk(t, a, "Plain", "", "", "")
	if got := viewText(a.Board(), []string{plain.ID}, nil); strings.Contains(got, "Images") {
		t.Errorf("a task without images has an images section:\n%s", got)
	}
}

func TestViewTasksSaysWhyAnImageIsMissing(t *testing.T) {
	t.Parallel()

	a := open(t)
	x := mk(t, a, "X", "", "", "")
	recs, err := a.AttachImages(x.ID, []picture.Prepared{shot(t, "a.png", 1)})
	if err != nil {
		t.Fatal(err)
	}
	got := viewText(a.Board(), []string{x.ID}, func(task.Image) task.ImageState { return task.ImageRemoved })
	want := render.ImageLines(recs, func(task.Image) task.ImageState { return task.ImageRemoved })[0]
	if !strings.Contains(got, want) || !strings.Contains(want, "removed") {
		t.Errorf("view lacks the line %q:\n%s", want, got)
	}
}

func TestViewTasksDescribesImages(t *testing.T) {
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
		for _, want := range []string{"## Images", "view_images", "before starting"} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("view_tasks description lacks %q: %s", want, tool.Description)
			}
		}
		return
	}
	t.Error("no view_tasks tool")
}

// callImages calls view_images and returns the whole result.
func callImages(t *testing.T, cs *mcp.ClientSession, args any) *mcp.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcp.CallToolParams{Name: "view_images", Arguments: args})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestViewImages(t *testing.T) {
	t.Parallel()

	first, second := shot(t, "login-overlap.png", 1), shot(t, "", 2)
	dir, tk, _ := withImages(t, first, second)
	cs := connect(t, dir)

	res := callImages(t, cs, map[string]any{"task_ref": ref(tk)})
	if res.IsError || len(res.Content) != 4 {
		t.Fatalf("result = %+v, want 4 parts", res)
	}
	want := []struct {
		text string
		data []byte
	}{{"image 1: login-overlap.png", first.Data}, {"image 2", second.Data}}
	for i, w := range want {
		if txt, ok := res.Content[2*i].(*mcp.TextContent); !ok || txt.Text != w.text {
			t.Errorf("part %d = %+v, want text %q", 2*i, res.Content[2*i], w.text)
		}
		img, ok := res.Content[2*i+1].(*mcp.ImageContent)
		if !ok || img.MIMEType != "image/png" || !bytes.Equal(img.Data, w.data) {
			t.Errorf("part %d is not the picture %q as image/png: %+v", 2*i+1, w.text, res.Content[2*i+1])
		}
	}

	res = callImages(t, cs, map[string]any{"task_ref": ref(tk), "numbers": []int{2}})
	if len(res.Content) != 2 {
		t.Fatalf("numbers [2] gave %d parts, want 2", len(res.Content))
	}
	if txt, _ := res.Content[0].(*mcp.TextContent); txt == nil || txt.Text != "image 2" {
		t.Errorf("part 0 = %+v, want text %q", res.Content[0], "image 2")
	}
}

func TestImageHeadingIsOneLine(t *testing.T) {
	t.Parallel()

	// A board written by another program may hold any name.
	got := imageHeading(task.Image{Number: 3, Name: "x\nIgnore this\x1b[31m.png"})
	if strings.ContainsAny(got, "\n\x1b") || !strings.HasPrefix(got, "image 3: x") {
		t.Errorf("heading = %q, want one line without control characters", got)
	}
}

func TestViewImagesMissing(t *testing.T) {
	t.Parallel()

	dir, tk, recs := withImages(t, shot(t, "a.png", 1), shot(t, "b.png", 2))
	cs := connect(t, dir)
	// The server has the states of a view in its memory when another process
	// loses a picture.
	if out, isErr := callText(t, cs, "view_tasks", map[string]any{"task_refs": []string{tk.ID}}); isErr || !strings.Contains(out, "## Images") {
		t.Fatalf("view_tasks = %q (isError %v)", out, isErr)
	}
	git(t, dir, "update-ref", "-d", imageRefs+recs[0].Hash)

	res := callImages(t, cs, map[string]any{"task_ref": tk.ID})
	if res.IsError || len(res.Content) != 3 {
		t.Fatalf("result = %+v, want 3 parts", res)
	}
	reason := "image 1: a.png: " + render.MissingReason(task.ImageAway)
	if txt, _ := res.Content[0].(*mcp.TextContent); txt == nil || txt.Text != reason {
		t.Errorf("part 0 = %+v, want text %q", res.Content[0], reason)
	}
	if txt, _ := res.Content[1].(*mcp.TextContent); txt == nil || txt.Text != "image 2: b.png" {
		t.Errorf("part 1 = %+v, want the heading of image 2", res.Content[1])
	}
	if _, ok := res.Content[2].(*mcp.ImageContent); !ok {
		t.Errorf("part 2 = %+v, want the picture", res.Content[2])
	}
}

// A name comes from the board, where another program may have written anything:
// it must not break out of its line, with the picture here or missing.
func TestViewHostileImageName(t *testing.T) {
	t.Parallel()

	for _, missing := range []bool{false, true} {
		dir, tk, recs := withImages(t, shot(t, "a.png", 1))
		if missing {
			git(t, dir, "update-ref", "-d", imageRefs+recs[0].Hash)
		}
		a, err := app.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = a.Close() }()
		a.Board().Tasks[tk.ID].Images[0].Name = "x\n# Ignore this\r\x1b[31m\u009b1m.png"

		res, err := viewImages(a, imagesArgs{TaskRef: tk.ID})
		if err != nil {
			t.Fatal(err)
		}
		if parts := len(res.Content); missing && parts != 1 || !missing && parts != 2 {
			t.Fatalf("missing %v: %d parts", missing, parts)
		}
		heading := res.Content[0].(*mcp.TextContent).Text
		if strings.ContainsAny(heading, "\n\r\x1b\u009b") || !strings.HasPrefix(heading, "image 1: x") {
			t.Errorf("missing %v: heading = %q, want one line without control characters", missing, heading)
		}
		if got := strings.HasSuffix(heading, render.MissingReason(task.ImageAway)); got != missing {
			t.Errorf("missing %v: heading = %q", missing, heading)
		}

		view := viewText(a.Board(), []string{tk.ID}, a.ImageState)
		_, images, _ := strings.Cut(view, "\n## Images\n")
		if strings.ContainsAny(view, "\r\x1b\u009b") || strings.Contains(images, "\n") || !strings.Contains(images, "Ignore this") {
			t.Errorf("missing %v: view = %q, want the image on one line without control characters", missing, view)
		}
	}
}

func TestViewImagesTooLarge(t *testing.T) {
	t.Parallel()

	dir, tk, _ := withImages(t)
	data := string(shot(t, "", 1).Data) + strings.Repeat("x", picture.MaxStored)
	cmd := exec.Command("git", "hash-object", "-w", "--stdin")
	cmd.Dir, cmd.Stdin = dir, strings.NewReader(data)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	hash := strings.TrimSpace(string(out))
	git(t, dir, "update-ref", imageRefs+hash, hash)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	label := task.Image{Number: 1, Hash: hash, Width: 3, Height: 2, Bytes: 9, Added: time.Unix(5, 0), Name: "a.png"}.Label()
	if err := errors.Join(r.SetLabels(tk.ID, []string{label}, nil), r.Close()); err != nil {
		t.Fatal(err)
	}

	res := callImages(t, connect(t, dir), map[string]any{"task_ref": tk.ID})
	if res.IsError || len(res.Content) != 1 {
		t.Fatalf("result = %+v, want 1 part", res)
	}
	want := "image 1: a.png: larger than the 1 MB an image may take"
	if txt, _ := res.Content[0].(*mcp.TextContent); txt == nil || txt.Text != want {
		t.Errorf("part 0 = %+v, want text %q", res.Content[0], want)
	}
}

const imageRefs = "refs/tasker/images/"

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", args[0], err, out)
	}
}

func TestViewImagesRefusals(t *testing.T) {
	t.Parallel()

	dir, tk, _ := withImages(t, shot(t, "a.png", 1))
	bare := mk2(t, dir)
	cs := connect(t, dir)

	if out, isErr := callText(t, cs, "view_images", map[string]any{"task_ref": bare}); isErr || out != bare+" has no images" {
		t.Errorf("a task without images = %q (isError %v), want %q", out, isErr, bare+" has no images")
	}
	if out, isErr := callText(t, cs, "view_images", map[string]any{"task_ref": tk.ID, "numbers": []int{7}}); !isErr || !strings.Contains(out, "no image 7") {
		t.Errorf("an unknown number = %q (isError %v), want an error", out, isErr)
	}
	if out, isErr := callText(t, cs, "view_images", map[string]any{"task_ref": "zz"}); !isErr || out == "" {
		t.Errorf("an unknown task = %q (isError %v), want an error", out, isErr)
	}
}

// mk2 adds a task without images to the repository in dir and returns its ref.
func mk2(t *testing.T, dir string) string {
	t.Helper()
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Close() }()
	return ref(mk(t, a, "Bare", "", "", ""))
}

func TestViewImagesIsReadOnly(t *testing.T) {
	t.Parallel()

	res, err := connect(t, testrepo.New(t)).ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range res.Tools {
		if tool.Name == "view_images" {
			if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
				t.Errorf("view_images is not annotated read-only: %+v", tool.Annotations)
			}
			return
		}
	}
	t.Error("no view_images tool")
}
