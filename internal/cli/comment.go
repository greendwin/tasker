package cli

import (
	"errors"
	"fmt"
	"io"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

// errCommentNeedsMessage refuses a comment with no -m where no editor can be
// worked.
var errCommentNeedsMessage = errors.New("tasker: not on a terminal: pass the comment with -m <text>, or -m - to read it from stdin")

func newCommentCmd(e *env) *cobra.Command {
	var message string
	cmd := &cobra.Command{
		Use:   "comment <ref> [-m <text> | -m -]",
		Short: "Add a comment to a task",
		Long: "Add a comment to a task and print it in context.\n\n" +
			"With -m the comment is the given text; -m - reads it from stdin. Without -m\n" +
			"git's editor opens on an empty file. An empty comment writes nothing.",
		Args:              cobra.ExactArgs(1),
		ValidArgsFunction: e.completeRefs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runComment(e, cmd.InOrStdin(), args[0], given(cmd, "message", message))
		},
	}
	cmd.Flags().StringVarP(&message, "message", "m", "", "the comment; - reads it from stdin")
	return cmd
}

func runComment(e *env, stdin io.Reader, ref string, message *string) (err error) {
	a, err := e.open()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()

	return e.command(a, func() (render.Summary, error) {
		return commentRun(e, a, stdin, ref, message)
	})
}

func commentRun(e *env, a *app.App, stdin io.Reader, ref string, message *string) (render.Summary, error) {
	none := render.Summary{}
	id, err := identify(a, ref)
	if err != nil {
		return none, err
	}
	named := a.Board().Tasks[id]
	summary := render.Summary{Verb: "comment", Named: []*task.Task{named}}

	var body string
	switch {
	case message != nil && *message == "-":
		b, err := io.ReadAll(stdin)
		if err != nil {
			return none, fmt.Errorf("tasker: cannot read the comment from stdin: %w", err)
		}
		body = string(b)
	case message != nil:
		body = *message
	case interactive():
		if body, err = runEditor(e.dir, ""); err != nil {
			return none, err
		}
	default:
		return none, errCommentNeedsMessage
	}

	err = a.AddComment(id, body)
	if readBackFailed(err) {
		fmt.Fprint(e.stdout, render.Headline(a.Board(), named, "commented", render.Options{Color: e.color()}))
		return summary, err
	}
	if err != nil {
		return none, err
	}
	return summary, printUpdated(e, a, id, true, "commented", "")
}
