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

type imagesArgs struct {
	TaskRef string `json:"task_ref" jsonschema:"task whose images to show: alias, id, id prefix or alias/id"`
	Numbers []int  `json:"numbers,omitempty" jsonschema:"only the images with these numbers, as view_tasks lists them; all of them when left out"`
}

// registerImages adds view_images.
func (s *Server) registerImages() {
	mcp.AddTool(s.srv, &mcp.Tool{
		Name: "view_images",
		Description: "Show the images of a task as pictures, each after a text line `image <number>: <name>` " +
			"(`image <number>` for one without a name). Without numbers, all of them. An image that is not here " +
			"is a text line with the reason in its place. A task without images gives the text `<ref> has no images`. " +
			"The pictures are PNG, JPEG or GIF. view_tasks lists a task's images in its `## Images` section.",
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, func(ctx context.Context, req *mcp.CallToolRequest, in imagesArgs) (*mcp.CallToolResult, any, error) {
		var res *mcp.CallToolResult
		err := s.do(func(a *app.App) error {
			var err error
			res, err = viewImages(a, in)
			return err
		})
		if err != nil {
			return nil, nil, err
		}
		return res, nil, nil
	})
}

// viewImages is the answer of view_images: for each image its heading, then
// the picture or why it is not here.
func viewImages(a *app.App, in imagesArgs) (*mcp.CallToolResult, error) {
	t, err := resolve(a.Board(), in.TaskRef)
	if err != nil {
		return nil, err
	}
	if len(t.Images) == 0 && len(in.Numbers) == 0 {
		return textResult(taskRef(t) + " has no images"), nil
	}
	// A sync in another process moves refs without moving the board.
	a.RefreshImages()
	files, missing, err := a.ImageFiles(t.ID, in.Numbers)
	if err != nil {
		return nil, err
	}
	byNumber := map[int]task.ImageFile{}
	for _, f := range files {
		byNumber[f.Image.Number] = f
	}
	reasons := map[int]string{}
	for _, m := range missing {
		reasons[m.Image.Number] = render.MissingReason(m.State)
	}

	numbers := in.Numbers
	if len(numbers) == 0 {
		for _, im := range t.Images {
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
			res.Content = append(res.Content, &mcp.TextContent{Text: imageHeading(f.Image)},
				&mcp.ImageContent{Data: f.Data, MIMEType: imageMIME(f.Data)})
			continue
		}
		im, _ := t.ImageNumbered(n)
		res.Content = append(res.Content, &mcp.TextContent{Text: fmt.Sprintf("%s: %s", imageHeading(im), reasons[n])})
	}
	return res, nil
}

// imageHeading is the line before a picture. The name is the board's and may
// hold anything, so it is made safe to stay on its line.
func imageHeading(im task.Image) string {
	if name := render.StripControl(im.Name); name != "" {
		return fmt.Sprintf("image %d: %s", im.Number, name)
	}
	return fmt.Sprintf("image %d", im.Number)
}

// imageMIME is the media type of the picture by its content, never by a name
// on the board. ImageFiles gives only data that is a picture.
func imageMIME(data []byte) string {
	format, _ := picture.Sniff(data)
	return format.MIME()
}
