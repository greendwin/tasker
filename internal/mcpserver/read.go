package mcpserver

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/task"
)

type listArgs struct {
	Todo      bool   `json:"todo,omitempty" jsonschema:"list only the open tasks marked todo, with their ancestors, as an indented tree"`
	TodoScope string `json:"todo_scope,omitempty" jsonschema:"with todo, only the tasks marked todo/<scope>"`
}

type viewArgs struct {
	TaskRefs []string `json:"task_refs" jsonschema:"tasks to show: alias, id, id prefix or alias/id"`
}

const lineFormat = "A task is one line, `<sign> <alias>/<id>  <title>`, with ` (...)` after the title " +
	"when it has a description; the sign is `.` pending, `~` in-progress, `?` in-review, " +
	"`x` done, `-` cancelled."

// registerRead adds list_tasks and view_tasks.
func (s *Server) registerRead() {
	mcp.AddTool(s.srv, &mcp.Tool{
		Name: "list_tasks",
		Description: "List the open stories, grouped under `## <category>` headings in category order " +
			"(`## (no category)` last); `No tasks` when none are open. With todo: true, list the open tasks " +
			"marked todo with their ancestors as a tree, two spaces per level, under the same headings " +
			"(`No todo tasks` when none match); todo_scope narrows it to todo/<scope>. " + lineFormat +
			" The result is text.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in listArgs) (*mcp.CallToolResult, any, error) {
		var text string
		err := s.do(func(a *app.App) error {
			if !in.Todo {
				text = listText(a.Board())
				return nil
			}
			if in.TodoScope != "" {
				if err := task.ValidateLabel(task.TodoScope(in.TodoScope)); err != nil {
					return err
				}
			}
			text = todoText(a.Board(), in.TodoScope)
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
		return textResult(text), nil, nil
	})

	mcp.AddTool(s.srv, &mcp.Tool{
		Name: "view_tasks",
		Description: "Show tasks in full, one block per ref, apart by a `---` line. A block is " +
			"`# <alias>/<id>: <title>`, then `status:`, `parent:` (a subtask), `category:` (a categorised story) " +
			"and `labels:` lines, the description, a `## Subtasks` section of compact lines and a " +
			"`## Comments` section of `<author>, <date>:` and the body; empty sections are left out. " +
			"A ref that names no task gives a block `# <ref>: <reason>`. " + lineFormat + " The result is text.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in viewArgs) (*mcp.CallToolResult, any, error) {
		var text string
		err := s.do(func(a *app.App) error {
			text = viewText(a.Board(), in.TaskRefs)
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
		return textResult(text), nil, nil
	})
}
