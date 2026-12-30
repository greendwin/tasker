package mcpserver

import (
	"context"
	"fmt"
	"slices"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

type filesArgs struct {
	TaskRef string `json:"task_ref" jsonschema:"task whose files to show: alias, id, id prefix or alias/id"`
	Numbers []int  `json:"numbers,omitempty" jsonschema:"only the files with these numbers, as view_tasks lists them; all of them when left out"`
}

// registerFiles adds view_files.
func (s *Server) registerFiles() {
	mcp.AddTool(s.srv, &mcp.Tool{
		Name: "view_files",
		Description: "Show the files of a task as pictures, each after a text line `file <number>: <name>` " +
			"(`file <number>` for one without a name). Without numbers, all of them. A file that is not here " +
			"is a text line with the reason in its place. A task without files gives the text `<ref> has no files`. " +
			"The pictures are PNG, JPEG or GIF. view_tasks lists a task's files in its `## Files` section.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, req *mcp.CallToolRequest, in filesArgs) (*mcp.CallToolResult, any, error) {
		var res *mcp.CallToolResult
		err := s.do(func(a *app.App) error {
			var err error
			res, err = viewFiles(a, in)
			return err
		})
		if err != nil {
			return nil, nil, err
		}
		return res, nil, nil
	})
}

// viewFiles is the answer of view_files: for each file its heading, then
// the picture or why it is not here.
func viewFiles(a *app.App, in filesArgs) (*mcp.CallToolResult, error) {
	t, err := resolve(a.Board(), in.TaskRef)
	if err != nil {
		return nil, err
	}
	if len(t.Files) == 0 && len(in.Numbers) == 0 {
		return textResult(taskRef(t) + " has no files"), nil
	}
	// A sync in another process moves refs without moving the board.
	a.RefreshFiles()
	files, missing, err := a.Files(t.ID, in.Numbers)
	if err != nil {
		return nil, err
	}
	byNumber := map[int]task.FileContent{}
	for _, f := range files {
		byNumber[f.File.Number] = f
	}
	reasons := map[int]string{}
	for _, m := range missing {
		reasons[m.File.Number] = render.MissingReason(m)
	}

	numbers := in.Numbers
	if len(numbers) == 0 {
		for _, im := range t.Files {
			numbers = append(numbers, im.Number)
		}
	}
	res := &mcp.CallToolResult{}
	var shown []int
	for _, n := range numbers {
		if slices.Contains(shown, n) {
			continue
		}
		shown = append(shown, n)
		if f, ok := byNumber[n]; ok {
			res.Content = append(res.Content, &mcp.TextContent{Text: fileHeading(f.File)})
			if f.IsImage() {
				res.Content = append(res.Content, &mcp.ImageContent{Data: f.Data, MIMEType: imageMIME(f.Data)})
			} else {
				res.Content = append(res.Content, &mcp.TextContent{
					Text: "not an image; save it with tasker files " + taskRef(t) + " --save"})
			}
			continue
		}
		im, _ := t.FileNumbered(n)
		res.Content = append(res.Content, &mcp.TextContent{Text: fmt.Sprintf("%s: %s", fileHeading(im), reasons[n])})
	}
	return res, nil
}

// fileHeading is the line before a picture. The name is the board's and may
// hold anything, so it is made safe to stay on its line.
func fileHeading(im task.File) string {
	if name := render.StripControl(im.Name); name != "" {
		return fmt.Sprintf("file %d: %s", im.Number, name)
	}
	return fmt.Sprintf("file %d", im.Number)
}

// imageMIME is the media type of the picture by its content, never by a name
// on the board. Files gives only data that is a picture.
func imageMIME(data []byte) string {
	format, _ := picture.Sniff(data)
	return format.MIME()
}
