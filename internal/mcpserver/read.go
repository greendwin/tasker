package mcpserver

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

type listArgs struct {
	Todo      bool   `json:"todo,omitempty" jsonschema:"list only the open tasks marked todo, with their ancestors, as an indented tree"`
	TodoScope string `json:"todo_scope,omitempty" jsonschema:"only the tasks marked todo/<scope>; implies todo; all means every scope"`

	Text     string   `json:"text,omitempty" jsonschema:"only the tasks with every word of this in the title, alias or description, in any case and order; a word may be alias/id; #tag is a label that starts with tag; !word and !#tag leave out the tasks that have it, and !# those with any label"`
	Status   []string `json:"status,omitempty" jsonschema:"only the tasks in one of these statuses: pending, in-progress, in-review, done, cancelled"`
	Label    []string `json:"label,omitempty" jsonschema:"only the tasks with all of these labels, spelled exactly"`
	Category string   `json:"category,omitempty" jsonschema:"only the tasks of the stories in this category"`
	Parent   string   `json:"parent,omitempty" jsonschema:"only the tasks below this one, at any depth: alias, id, id prefix or alias/id"`
	All      bool     `json:"all,omitempty" jsonschema:"include closed tasks; asking for a closed status does so by itself"`
}

type viewArgs struct {
	TaskRefs []string `json:"task_refs" jsonschema:"tasks to show: alias, id, id prefix or alias/id"`
}

type journalArgs struct {
	TaskRefs []string `json:"task_refs,omitempty" jsonschema:"only the commands that touched these tasks or anything below them: alias, id, id prefix or alias/id"`
	Count    *int     `json:"count,omitempty" jsonschema:"how many entries, the newest first; at least 1; the default is 20, or all of them with since"`
	Since    string   `json:"since,omitempty" jsonschema:"only what changed since this date (2026-12-20, midnight local time) or age (30m, 12h, 3d, 2w)"`
}

const lineFormat = "A task is one line, `<sign> <alias>/<id>  <title>`, with ` (...)` after the title " +
	"when it has a description; the sign is `.` pending, `~` in-progress, `?` in-review, " +
	"`x` done, `-` cancelled. A task this tasker cannot read is `! <id>  (<why>)`."

// errNoRefs refuses a view_tasks that names no task.
var errNoRefs = errors.New("tasker: name at least one task in task_refs")

// registerRead adds list_tasks, view_tasks and journal.
func (s *Server) registerRead() {
	mcp.AddTool(s.srv, &mcp.Tool{
		Name: "list_tasks",
		Description: "List the open stories, grouped under `## <category>` headings in category order " +
			"(`## (no category)` last); `No tasks` when none are open. With todo: true, list the open tasks " +
			"marked todo with their ancestors as a tree, two spaces per level, under the same headings " +
			"(`No todo tasks` when none match); todo_scope narrows it to todo/<scope> and implies todo " +
			"(todo_scope all is every scope). text, status, label, category and parent search the open tasks: " +
			"they narrow each other and todo, and give the matches with their ancestors as the same tree " +
			"(`No tasks match` when there are none). all: true brings in closed tasks. A `warning: ` line at the end names each task the board " +
			"could not read. " + lineFormat + " The result is text.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in listArgs) (*mcp.CallToolResult, any, error) {
		var text string
		err := s.do(func(a *app.App) error {
			var err error
			text, err = listTasks(a.Board(), in)
			return err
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
			"and `labels:` lines, the description, a `## Files` section with a line for each file of the task, " +
			"a `## Subtasks` section of compact lines and a `## Comments` section of `<author>, <date>:` and the body; empty sections are left out. " +
			"A ref that names no task gives a block `# <ref>: <reason>`, and a task that cannot be read " +
			"`# <id>: <why>`. When a task has files, look at them with view_files before starting on it. " +
			"task_refs must name at least one task. " + lineFormat + " The result is text.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in viewArgs) (*mcp.CallToolResult, any, error) {
		var text string
		err := s.do(func(a *app.App) error {
			if len(in.TaskRefs) == 0 {
				return errNoRefs
			}
			a.RefreshFiles() // a sync in another process may have moved the refs
			text = viewText(a.Board(), in.TaskRefs, a.FileState)
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
		return textResult(text), nil, nil
	})

	mcp.AddTool(s.srv, &mcp.Tool{
		Name: "journal",
		Description: "Show what changed on the board, newest first: under a `YYYY-MM-DD` heading for each day, " +
			"one `<HH:MM>  <command>` entry per command that wrote, with the author after it when the " +
			"entries have several, and below it a line per task it changed, " +
			"`<alias>/<id>  <title> · <change> · <change>`: `created`, `was \"<old title>\"`, `<status> → <status>`, " +
			"`parent <ref> → <ref>`, `category <name> → <name>`, `+<label>`, `-<label>`, `description edited`, " +
			"`comment added` (or `<N> comments added`), `reordered`. A category's line is `category <name> · <change>`, " +
			"with `deleted` and `restored` too, and `(<N> tasks reordered)` counts the tasks only shifted by the command. " +
			"An entry can have no lines, as when its task was deleted since. Times are local. task_refs narrows it to some tasks, and then also shows what " +
			"tasker upgrade imported for them, at its own dates; an entry is always whole. " +
			"`No journal entries.` when there are none. The result is text.",
	}, func(ctx context.Context, req *mcp.CallToolRequest, in journalArgs) (*mcp.CallToolResult, any, error) {
		var text string
		err := s.do(func(a *app.App) error {
			q, err := task.NewJournalQuery(a.Board(), in.TaskRefs, in.Since, in.Count, time.Now())
			if err != nil {
				return err
			}
			entries, err := a.Journal(q)
			if err != nil {
				return err
			}
			text = strings.TrimSuffix(render.Journal(a.Board(), entries, true, render.Options{}), "\n")
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
		return textResult(text), nil, nil
	})
}

// listTasks is the answer of list_tasks: the stories, or the tree of the
// tasks that the filters of in accept.
func listTasks(b *task.Board, in listArgs) (string, error) {
	statuses, err := task.ParseStatuses(in.Status)
	if err != nil {
		return "", err
	}
	q := task.Query{Text: in.Text, Statuses: statuses, Labels: in.Label, All: in.All}
	if in.Category != "" {
		c, err := b.ResolveCategory(in.Category)
		if err != nil {
			return "", err
		}
		q.Cat = c.ID
	}
	if in.Parent != "" {
		p, err := resolve(b, in.Parent)
		if err != nil {
			return "", err
		}
		q.Parent = p.ID
	}
	match, empty := q.Matcher(b), "No tasks match"
	if !in.Todo && in.TodoScope == "" {
		if q.Empty() {
			return listText(b, in.All), nil
		}
		return treeText(b, match, empty), nil
	}

	scope := in.TodoScope
	if scope == task.TodoAll {
		scope = ""
	}
	if scope != "" {
		if err := task.ValidateLabel(task.TodoScope(scope)); err != nil {
			return "", err
		}
	}
	if q.Empty() {
		empty = "No todo tasks"
	}
	todo := render.HasTodo(scope)
	return treeText(b, func(t *task.Task) bool { return todo(t) && match(t) }, empty), nil
}
