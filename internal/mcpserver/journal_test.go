package mcpserver

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestJournalTool(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	x := mk(t, a, "one", "", "", "")
	y := mk(t, a, "two", "", "", "")
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	cs := connect(t, dir)
	call := func(args map[string]any) string {
		t.Helper()
		out, isErr := callText(t, cs, "journal", args)
		if isErr {
			t.Fatalf("journal %v: %s", args, out)
		}
		return out
	}
	if out, isErr := callText(t, cs, "start_task", map[string]any{"task_ref": x.ID}); isErr {
		t.Fatal(out)
	}

	all := call(map[string]any{})
	if !strings.Contains(all, ref(x)+"  one · pending → in-progress") || !strings.Contains(all, ref(y)+"  two · created") {
		t.Errorf("journal =\n%s", all)
	}
	if strings.HasSuffix(all, "\n") || strings.Contains(all, "\x1b") {
		t.Errorf("journal = %q, want plain text", all)
	}
	if out := call(map[string]any{"task_refs": []string{ref(y)}}); strings.Contains(out, "one") || !strings.Contains(out, "two") {
		t.Errorf("of one task =\n%s", out)
	}
	if out := call(map[string]any{"count": 1}); strings.Contains(out, "created") || !strings.Contains(out, "in-progress") {
		t.Errorf("count 1 =\n%s", out)
	}
	if out := call(map[string]any{"since": "2099-01-01"}); out != "No journal entries." {
		t.Errorf("since the future = %q", out)
	}
	for _, args := range []map[string]any{{"since": "soon"}, {"count": 0}, {"task_refs": []string{"zz99"}}} {
		if out, isErr := callText(t, cs, "journal", args); !isErr {
			t.Errorf("journal %v = %q, want a refusal", args, out)
		}
	}
}
