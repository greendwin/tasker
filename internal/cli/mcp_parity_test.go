package cli_test

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/mcpserver"
	"github.com/greendwin/tasker/internal/testrepo"
)

// A tool writes the same commit message as the command it stands for. Each
// runs in its own copy of one repository, so the aliases and ids are the same.
func TestMcpToolsCommitAsTheCommands(t *testing.T) {
	t.Parallel()

	seed := testrepo.New(t)
	mustRun(t, seed, "cat", "new", "work")
	story := refOf(t, mustRun(t, seed, "new", "Story"), "created")
	kid := refOf(t, mustRun(t, seed, "add", story, "Kid"), "added")
	reviewed := refOf(t, mustRun(t, seed, "new", "Reviewed"), "created")
	under := refOf(t, mustRun(t, seed, "add", reviewed, "Under"), "added")
	mustRun(t, seed, "review", "--force", reviewed)

	type args = map[string]any
	for _, c := range []struct {
		name string
		cmd  []string
		tool string
		args args
	}{
		{"new", []string{"new", "Fresh"}, "create_task", args{"title": "Fresh"}},
		{"add", []string{"add", reviewed, "Fresh"}, "create_task", args{"title": "Fresh", "parent": reviewed}},
		{"edit", []string{"edit", kid, "--title", "New"}, "edit_task", args{"task_ref": kid, "title": "New"}},
		{"start", []string{"start", under}, "start_task", args{"task_ref": under}},
		{"review", []string{"review", "--force", story}, "review_task", args{"task_ref": story, "force": true}},
		{"reset", []string{"reset", "--force", reviewed}, "reset_task", args{"task_ref": reviewed, "force": true}},
		{"done", []string{"done", "--force", story}, "finish_task", args{"task_ref": story, "force": true}},
		{"cancel", []string{"cancel", kid}, "cancel_task", args{"task_ref": kid}},
		{"move under", []string{"move", kid, "--parent", reviewed}, "move_task", args{"task_ref": kid, "parent": reviewed}},
		{"move to root", []string{"move", kid, "--root"}, "move_task", args{"task_ref": kid}},
		{"move to category", []string{"move", story, "--cat", "work"}, "move_task", args{"task_ref": story, "category": "work"}},
		{"order", []string{"order", reviewed, story}, "order_tasks", args{"task_refs": []string{reviewed, story}}},
		{"comment", []string{"comment", kid, "-m", "hi"}, "comment_task", args{"task_ref": kid, "body": "hi"}},
		{"label", []string{"label", kid, "--add", "ui"}, "label_task", args{"task_ref": kid, "add": []string{"ui"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			byCmd, byTool := t.TempDir(), t.TempDir()
			for _, dir := range []string{byCmd, byTool} {
				if err := os.CopyFS(dir, os.DirFS(seed)); err != nil {
					t.Fatal(err)
				}
			}
			mustRun(t, byCmd, c.cmd...)
			callTool(t, byTool, c.tool, c.args)
			got, want := lastMessage(t, byTool), lastMessage(t, byCmd)
			if got != want {
				t.Errorf("the tool committed\n%s\nthe command\n%s", got, want)
			}
			if want == lastMessage(t, seed) {
				t.Errorf("no commit was made: %s", want)
			}
		})
	}
}

// callTool calls one tool of a server on dir.
func callTool(t *testing.T, dir, tool string, args map[string]any) {
	t.Helper()
	a, err := app.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	ctx, cancel := context.WithCancel(context.Background())
	ct, st := mcp.NewInMemoryTransports()
	done := make(chan error, 1)
	go func() { done <- mcpserver.New(a, "test").Run(ctx, st) }()
	defer func() { cancel(); <-done }()
	cs, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "0"}, nil).Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cs.Close()
	res, err := cs.CallTool(ctx, &mcp.CallToolParams{Name: tool, Arguments: args})
	if err != nil || res.IsError {
		t.Fatalf("%s: %+v, %v", tool, res, err)
	}
}

// lastMessage is the last board commit's message, with the task a create
// made, whose alias and id are random, as NEW.
func lastMessage(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "log", "-1", "--format=%B", "refs/tasker/data").Output()
	if err != nil {
		t.Fatal(err)
	}
	msg := strings.TrimSpace(string(out))
	if rest, ok := strings.CutPrefix(msg, "tasker: new "); ok {
		_, rest, _ = strings.Cut(rest, " ")
		msg = "tasker: new NEW " + rest
	}
	return msg
}
