package mcpserver

import (
	"context"
	"errors"
	"fmt"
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
	Force   bool   `json:"force,omitempty" jsonschema:"also change the unfinished subtasks (open ones, for review); without it a task with such subtasks is refused"`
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
		desc: "Mark a task done. A task with unfinished subtasks is refused unless force is true, which carries those subtasks with it."},
	{tool: "cancel_task", name: "cancel", target: task.StatusCancelled, changed: "cancelled",
		hint: "Cancel", force: true,
		desc: "Mark a task cancelled. A task with unfinished subtasks is refused unless force is true, which carries those subtasks with it."},
}

const mutationText = " The result is JSON `{id, alias, status, affected?, back_in_review?}`: the task's permanent id, " +
	"its alias, its status, and, as alias/id, every other task whose status the call changed; back_in_review names " +
	"those of them, parents of the task, that a close returned to review and did not close."

// registerWrite adds the tools that create, edit and set the status of tasks.
//
// Every tool drops the gc warning a.Command returns, on purpose: the server
// speaks MCP on stdout, so it never prints there, and a warning about git's
// housekeeping is no part of a tool's result.
func (s *Server) registerWrite() {
	mcp.AddTool(s.srv, &mcp.Tool{
		Name: "create_task",
		Description: "Create a task. With parent it is a subtask of that task, and any ancestor that is ahead of " +
			"the new open task is pulled back. Without it, it is a root story, filed under category when given. " +
			"When every two-character alias is held, the new task takes one from a closed task, and the result's " +
			"`reclaimed` names that task, by its id prefix since it no longer has an alias." +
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
				if from := created.ReclaimedFrom; from != nil {
					out.Reclaimed = taskRef(from)
					if errors.Is(err, app.ErrReadBack) {
						// An error carries no JSON result: the notice the
						// CLI prints goes with the error text.
						notice := strings.TrimSpace(render.Reclaimed(created.Task.Alias, from, render.Options{}))
						err = fmt.Errorf("%w; %s", err, notice)
					}
				}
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
					return render.Summary{}, openSubtasksError(needsForce, v.hint)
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
			summary.Also = render.AlsoGroups(v.target, v.changed, dedupeTasks(also))
			if cur := a.Board().Tasks[prior.ID]; cur != nil && !errors.Is(writeErr, app.ErrReadBack) {
				out = mutation(cur, dedupeTasks(also))
				if v.target.Closed() {
					for _, w := range dedupeTasks(also) {
						if w.Status == task.StatusInReview {
							out.BackInReview = append(out.BackInReview, taskRef(w))
						}
					}
				}
			}
			return summary, writeErr
		})
		return err
	})
	return out, err
}

// openSubtasksError is the refusal of a status change over subtasks still
// behind it (unfinished ones, or open ones for review), as one line naming the
// task, the subtasks and the way out. hint is what to do with the subtasks
// first.
func openSubtasksError(e *app.NeedsForceError, hint string) error {
	refs := make([]string, len(e.Open))
	for i, o := range e.Open {
		refs[i] = taskRef(o)
	}
	word := "unfinished"
	if e.To == task.StatusInReview {
		word = "open"
	}
	noun := word + " subtasks"
	if len(e.Open) == 1 {
		noun = word + " subtask"
	}
	return fmt.Errorf("tasker: task %s has %d %s (%s); %s them first, or pass force: true",
		taskRef(e.Task), len(e.Open), noun, strings.Join(refs, ", "), hint)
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

type moveArgs struct {
	TaskRef  string `json:"task_ref" jsonschema:"task to move: alias, id, id prefix or alias/id"`
	Parent   string `json:"parent,omitempty" jsonschema:"task to move it beneath; refused together with category"`
	Category string `json:"category,omitempty" jsonschema:"category to make it a root story in; refused together with parent"`
}

type orderArgs struct {
	TaskRefs []string `json:"task_refs" jsonschema:"the anchor first, then the tasks to group directly after it, in order"`
}

type commentArgs struct {
	TaskRef string `json:"task_ref" jsonschema:"task to comment on: alias, id, id prefix or alias/id"`
	Body    string `json:"body" jsonschema:"the comment text; an empty comment is refused"`
}

type labelArgs struct {
	TaskRef string   `json:"task_ref" jsonschema:"task to label: alias, id, id prefix or alias/id"`
	Add     []string `json:"add,omitempty" jsonschema:"labels to add"`
	Remove  []string `json:"remove,omitempty" jsonschema:"labels to remove"`
}

// errMoveBoth refuses a move that names a parent and a category: they are two
// destinations, and a move has one.
var errMoveBoth = errors.New("tasker: give a parent or a category, not both")

// errNothingToLabel is the CLI's refusal of a label call that names no label.
var errNothingToLabel = errors.New("tasker: nothing to label: pass add or remove")

// registerOrganize adds the tools that move, order, comment on and label tasks.
func (s *Server) registerOrganize() {
	mcp.AddTool(s.srv, &mcp.Tool{
		Name: "move_task",
		Description: "Move a task. With parent it goes beneath that task, carrying its own subtasks; with only " +
			"category it becomes a root story in that category; with neither it moves to the root, keeping the " +
			"category of the story it came from. Both parent and category are refused." + mutationText,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in moveArgs) (*mcp.CallToolResult, Mutation, error) {
		var out Mutation
		if in.Parent != "" && in.Category != "" {
			return nil, out, errMoveBoth
		}
		err := s.do(func(a *app.App) error {
			_, err := a.Command(func() (render.Summary, error) {
				t, err := resolve(a.Board(), in.TaskRef)
				if err != nil {
					return render.Summary{}, err
				}
				id := t.ID
				before := *t
				var move func() (bool, []*task.Task, error)
				var target string
				if in.Category != "" {
					c, err := a.Board().ResolveCategory(in.Category)
					if err != nil {
						return render.Summary{}, err
					}
					target = "to " + c.Name
					move = func() (bool, []*task.Task, error) {
						moved, err := a.MoveToCategory(id, c.ID)
						return moved, nil, err
					}
				} else {
					var parentID string
					target = "root"
					if in.Parent != "" {
						p, err := resolve(a.Board(), in.Parent)
						if err != nil {
							return render.Summary{}, err
						}
						parentID, target = p.ID, "under "+render.HeaderRef(p)
					}
					if err := a.CheckMove(id, parentID); err != nil {
						return render.Summary{}, err
					}
					move = func() (bool, []*task.Task, error) { return a.Move(id, parentID) }
				}
				moved, pulled, merr := move()
				if merr != nil && !moved {
					return render.Summary{}, merr
				}
				pulled = dedupeTasks(pulled)
				summary := render.Summary{Verb: "move", Named: []*task.Task{&before}, Target: target}
				if len(pulled) > 0 {
					summary.Also = []render.SummaryGroup{{Label: "pulled back", Tasks: pulled}}
				}
				if cur := a.Board().Tasks[id]; cur != nil && !errors.Is(merr, app.ErrReadBack) {
					out = mutation(cur, pulled)
				}
				return summary, merr
			})
			return err
		})
		return nil, out, err
	})

	mcp.AddTool(s.srv, &mcp.Tool{
		Name: "order_tasks",
		Description: "Group tasks directly after an anchor among its siblings: task_refs is the anchor first, then " +
			"the tasks to place after it, in order. A task from another parent is moved under the anchor's parent. " +
			"A root story ordered next to an anchor in another category moves into the anchor's category. " +
			"The result is text: one compact line per task, anchor first, in the new order. " + lineFormat,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in orderArgs) (*mcp.CallToolResult, any, error) {
		var text string
		err := s.do(func(a *app.App) error {
			_, err := a.Command(func() (render.Summary, error) {
				if len(in.TaskRefs) < 2 {
					return render.Summary{}, app.ErrNothingToOrder
				}
				anchor, err := resolve(a.Board(), in.TaskRefs[0])
				if err != nil {
					return render.Summary{}, err
				}
				moved := make([]*task.Task, 0, len(in.TaskRefs)-1)
				ids := make([]string, 0, len(in.TaskRefs)-1)
				for _, ref := range in.TaskRefs[1:] {
					t, err := resolve(a.Board(), ref)
					if err != nil {
						return render.Summary{}, err
					}
					// A sibling of the anchor is not moved, so it needs no check.
					if t.ParentID != anchor.ParentID {
						if err := a.CheckMove(t.ID, anchor.ParentID); err != nil {
							return render.Summary{}, err
						}
					}
					moved = append(moved, t)
					ids = append(ids, t.ID)
				}
				anchorID := anchor.ID
				written, werr := a.Order(anchorID, ids)
				if werr != nil && !errors.Is(werr, app.ErrReadBack) {
					return render.Summary{}, werr
				}
				if werr == nil {
					lines := make([]string, 0, len(ids)+1)
					for _, id := range append([]string{anchorID}, ids...) {
						if t := a.Board().Tasks[id]; t != nil {
							lines = append(lines, Line(t))
						}
					}
					text = strings.Join(lines, "\n")
				}
				// Nothing written (the tasks were already in that order): an
				// empty Summary, which a.Command accepts as a command that
				// made no commit.
				if written == nil {
					return render.Summary{}, werr
				}
				return render.Summary{Verb: "order", Named: moved, Target: "after " + render.HeaderRef(anchor)}, werr
			})
			return err
		})
		if err != nil {
			return nil, nil, err
		}
		return textResult(text), nil, nil
	})

	mcp.AddTool(s.srv, &mcp.Tool{
		Name:        "comment_task",
		Description: "Add a comment to a task. An empty comment is refused." + mutationText,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in commentArgs) (*mcp.CallToolResult, Mutation, error) {
		var out Mutation
		err := s.do(func(a *app.App) error {
			_, err := a.Command(func() (render.Summary, error) {
				t, err := resolve(a.Board(), in.TaskRef)
				if err != nil {
					return render.Summary{}, err
				}
				id := t.ID
				summary := render.Summary{Verb: "comment", Named: []*task.Task{t}}
				if err := a.AddComment(id, in.Body); err != nil {
					if errors.Is(err, app.ErrReadBack) {
						return summary, err
					}
					return render.Summary{}, err
				}
				if cur := a.Board().Tasks[id]; cur != nil {
					out = mutation(cur, nil)
				}
				return summary, nil
			})
			return err
		})
		return nil, out, err
	})

	mcp.AddTool(s.srv, &mcp.Tool{
		Name: "label_task",
		Description: "Add or remove labels on a task. A label added is not empty, has no whitespace, comma or " +
			"control character and does not start with t:; removal accepts any label but t: ones. Adding a label " +
			"the task has, or removing one it lacks, changes nothing. Every label is checked before anything " +
			"is written." + mutationText,
	}, func(ctx context.Context, req *mcp.CallToolRequest, in labelArgs) (*mcp.CallToolResult, Mutation, error) {
		var out Mutation
		if len(in.Add) == 0 && len(in.Remove) == 0 {
			return nil, out, errNothingToLabel
		}
		err := s.do(func(a *app.App) error {
			if err := a.CheckLabels(in.Add, in.Remove); err != nil {
				return err
			}
			_, err := a.Command(func() (render.Summary, error) {
				t, err := resolve(a.Board(), in.TaskRef)
				if err != nil {
					return render.Summary{}, err
				}
				id := t.ID
				summary := render.Summary{Verb: "label", Named: []*task.Task{t}}
				if _, err := a.SetLabels(id, in.Add, in.Remove); err != nil {
					if errors.Is(err, app.ErrReadBack) {
						return summary, err
					}
					return render.Summary{}, err
				}
				if cur := a.Board().Tasks[id]; cur != nil {
					out = mutation(cur, nil)
				}
				return summary, nil
			})
			return err
		})
		return nil, out, err
	})
}
