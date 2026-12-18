package mcpserver

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

type createArgs struct {
	Title       string `json:"title" jsonschema:"title of the new task"`
	Parent      string `json:"parent,omitempty" jsonschema:"task to create it beneath: alias, id, id prefix or alias/id; leave out for a root story"`
	Description string `json:"description,omitempty" jsonschema:"description of the new task"`
	Category    string `json:"category,omitempty" jsonschema:"category to file a new root story under; refused together with parent"`
}

type editArgs struct {
	TaskRef     string  `json:"task_ref" jsonschema:"task to change: alias, id, id prefix or alias/id"`
	Title       *string `json:"title,omitempty" jsonschema:"new title; left out keeps the title"`
	Description *string `json:"description,omitempty" jsonschema:"new description; an empty string clears it, left out keeps it"`
}

type statusArgs struct {
	TaskRef string `json:"task_ref" jsonschema:"task to change: alias, id, id prefix or alias/id"`
}

type forceStatusArgs struct {
	TaskRef string `json:"task_ref" jsonschema:"task to change: alias, id, id prefix or alias/id"`
	Force   bool   `json:"force,omitempty" jsonschema:"also change the open subtasks; without it a task with open subtasks is refused"`
}

// statusVerb is one status tool: the status it sets and the words its CLI
// command (name) reports with.
type statusVerb struct {
	tool    string
	name    string
	target  task.Status
	changed string
	hint    string
	force   bool
	desc    string
}

var statusVerbs = []statusVerb{
	{tool: "start_task", name: "start", target: task.StatusInProgress, changed: "started",
		desc: "Mark a task in-progress."},
	{tool: "review_task", name: "review", target: task.StatusInReview, changed: "marked for review",
		hint: "Review", force: true,
		desc: "Mark a task in-review. A task with open subtasks is refused unless force is true, which moves those subtasks to review too."},
	{tool: "reset_task", name: "reset", target: task.StatusPending, changed: "reset to pending",
		force: true,
		desc:  "Reset a task to pending. With force the subtasks are reset to pending too."},
	{tool: "finish_task", name: "done", target: task.StatusDone, changed: "finished",
		hint: "Finish", force: true,
		desc: "Mark a task done. A task with open subtasks is refused unless force is true, which carries those subtasks with it."},
	{tool: "cancel_task", name: "cancel", target: task.StatusCancelled, changed: "cancelled",
		hint: "Cancel", force: true,
		desc: "Mark a task cancelled. A task with open subtasks is refused unless force is true, which carries those subtasks with it."},
}

const mutationText = " The result is JSON `{id, alias, status, affected?}`: the task's permanent id, its alias, " +
	"its status, and, as alias/id, every other task whose status the call changed."

// registerWrite adds the tools that create, edit and set the status of tasks.
func (s *Server) registerWrite() {
	mcp.AddTool(s.srv, &mcp.Tool{
		Name: "create_task",
		Description: "Create a task. With parent it is a subtask of that task, and any ancestor that is ahead of " +
			"the new open task is pulled back. Without it, it is a root story, filed under category when given." +
			mutationText,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in createArgs) (*mcp.CallToolResult, Mutation, error) {
		var out Mutation
		err := s.do(func(a *app.App) error {
			_, err := a.Command(func() (render.Summary, error) {
				var parentID, target string
				if in.Parent != "" {
					p, err := resolve(a.Board(), in.Parent)
					if err != nil {
						return render.Summary{}, err
					}
					parentID, target = p.ID, "under "+render.HeaderRef(p)
				}
				created, err := a.Create(in.Title, parentID, in.Description, in.Category)
				if created == nil || created.Task == nil {
					return render.Summary{}, err
				}
				if t := a.Board().Tasks[created.Task.ID]; t != nil {
					created.Task = t
				}
				out = mutation(created.Task, created.Pulled)
				summary := render.Summary{
					Verb:   "new",
					Named:  []*task.Task{created.Task},
					Words:  []string{strconv.Quote(created.Task.Title)},
					Target: target,
				}
				if len(created.Pulled) > 0 {
					summary.Also = []render.SummaryGroup{{Label: "pulled back", Tasks: created.Pulled}}
				}
				return summary, err
			})
			return err
		})
		return nil, out, err
	})

	mcp.AddTool(s.srv, &mcp.Tool{
		Name: "edit_task",
		Description: "Change a task's title or description; a field left out stays as it was. " +
			"An edit that names neither is refused." + mutationText,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in editArgs) (*mcp.CallToolResult, Mutation, error) {
		var out Mutation
		err := s.do(func(a *app.App) error {
			_, err := a.Command(func() (render.Summary, error) {
				t, err := resolve(a.Board(), in.TaskRef)
				if err != nil {
					return render.Summary{}, err
				}
				id := t.ID
				summary := render.Summary{Verb: "edit", Named: []*task.Task{t}}
				if _, err := a.Edit(id, in.Title, in.Description); err != nil {
					if errors.Is(err, app.ErrReadBack) {
						return summary, err
					}
					return render.Summary{}, err
				}
				if edited := a.Board().Tasks[id]; edited != nil {
					out = mutation(edited, nil)
				}
				return summary, nil
			})
			return err
		})
		return nil, out, err
	})

	for _, v := range statusVerbs {
		desc := v.desc + mutationText
		if v.force {
			mcp.AddTool(s.srv, &mcp.Tool{Name: v.tool, Description: desc},
				func(ctx context.Context, req *mcp.CallToolRequest, in forceStatusArgs) (*mcp.CallToolResult, Mutation, error) {
					out, err := s.setStatus(v, in.TaskRef, in.Force)
					return nil, out, err
				})
			continue
		}
		mcp.AddTool(s.srv, &mcp.Tool{Name: v.tool, Description: desc},
			func(ctx context.Context, req *mcp.CallToolRequest, in statusArgs) (*mcp.CallToolResult, Mutation, error) {
				out, err := s.setStatus(v, in.TaskRef, false)
				return nil, out, err
			})
	}
}

// setStatus moves the task ref names to v's status, with the same checks and
// the same commit summary as the CLI command.
func (s *Server) setStatus(v statusVerb, ref string, force bool) (Mutation, error) {
	var out Mutation
	err := s.do(func(a *app.App) error {
		_, err := a.Command(func() (render.Summary, error) {
			t, err := resolve(a.Board(), ref)
			if err != nil {
				return render.Summary{}, err
			}
			ids := []string{t.ID}
			if cerr := a.CheckStatuses(ids, v.target, force); cerr != nil {
				var needsForce *app.NeedsForceError
				if errors.As(cerr, &needsForce) {
					text := render.OpenSubtasks(a.Board(), needsForce.Task, needsForce.Open, v.hint, render.Options{})
					return render.Summary{}, errors.New(strings.TrimRight(text, "\n"))
				}
				return render.Summary{}, cerr
			}
			prior := *t
			written, writeErr := a.SetStatuses(ids, v.target, force)
			summary := render.Summary{Verb: v.name, Named: []*task.Task{&prior}}
			var also []*task.Task
			for _, w := range written {
				if w.ID != prior.ID {
					also = append(also, w)
				}
			}
			if len(also) > 0 {
				summary.Also = []render.SummaryGroup{{Label: "also " + v.changed, Tasks: dedupeTasks(also)}}
			}
			if cur := a.Board().Tasks[prior.ID]; cur != nil && !errors.Is(writeErr, app.ErrReadBack) {
				out = mutation(cur, dedupeTasks(also))
			}
			return summary, writeErr
		})
		return err
	})
	return out, err
}

// dedupeTasks is ts without a task already listed, by id.
func dedupeTasks(ts []*task.Task) []*task.Task {
	seen := make(map[string]bool, len(ts))
	var out []*task.Task
	for _, t := range ts {
		if !seen[t.ID] {
			seen[t.ID] = true
			out = append(out, t)
		}
	}
	return out
}
