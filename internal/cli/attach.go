package cli

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/desktop"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

// maxGiven is the largest file attach reads, in bytes. What is stored is far
// smaller; this only keeps a wrong file out of memory.
const maxGiven = 50 << 20

// readClipboard is a variable so that a test needs no clipboard.
var readClipboard = desktop.ReadImage

// attachFlags are the flags of attach. replace is nil without --replace.
type attachFlags struct {
	name     string
	original bool
	replace  *int
}

func newAttachCmd(e *env) *cobra.Command {
	var f attachFlags
	var replace int
	cmd := &cobra.Command{
		Use:   "attach <ref> [<file>]",
		Short: "Attach an image to a task",
		Long: "Attach an image to a task: a PNG, JPEG or GIF file, or the image in the\n" +
			"clipboard when no file is given. Over SSH that is the clipboard of the remote\n" +
			"machine.\n\n" +
			"A PNG or JPEG is stored as a PNG with at most 256 colours, in its own size in\n" +
			"pixels, unless that is no smaller. A GIF, an animated PNG, a JPEG that carries\n" +
			"a rotation, and anything given with --original are stored as the file is. What\n" +
			"is stored may take up to 1 MB.\n\n" +
			"tasker sync sends images along with the board: a screenshot synced to a public\n" +
			"repository is public, and removing it later does not take it back. An image is\n" +
			"deleted two weeks after its task is closed.",
		Args:              cobra.RangeArgs(1, 2),
		ValidArgsFunction: e.completeAttach,
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("replace") {
				f.replace = &replace
			}
			file := ""
			if len(args) > 1 {
				file = args[1]
			}
			return runAttach(cmd.Context(), e, args[0], file, len(args) > 1, f)
		},
	}
	cmd.Flags().StringVar(&f.name, "name", "", "the image's `name`; a file gives its own")
	cmd.Flags().BoolVar(&f.original, "original", false, "do not shrink the image")
	cmd.Flags().IntVar(&replace, "replace", 0,
		"put the image in place of the one with this `number`; it keeps the name unless --name is given")
	completeFlag(cmd, "replace", e.completeImageNumbers)
	return cmd
}

func runAttach(ctx context.Context, e *env, ref, file string, fromFile bool, f attachFlags) (err error) {
	a, err := e.open()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()

	// What can be refused at once is, before the clipboard, which takes a while.
	t, err := resolve(a.Board(), ref)
	if err != nil {
		return err
	}
	if f.replace != nil {
		if _, ok := t.ImageNumbered(*f.replace); !ok {
			return &app.NoImageError{Ref: render.HeaderRef(t), Number: *f.replace}
		}
	}
	var data []byte
	name := f.name
	if fromFile {
		if data, err = readGiven(e.path(file), file); err != nil {
			return err
		}
		if name == "" && f.replace == nil {
			name = filepath.Base(file)
		}
	} else if data, err = readClipboard(ctx); err != nil {
		return err
	}
	img, err := picture.Prepare(data, name, f.original)
	if err != nil {
		return err
	}
	if f.name != "" && img.Name == "" {
		return fmt.Errorf("tasker: %q cannot be the name of an image", f.name)
	}
	return e.command(a, func() (render.Summary, error) { return attachRun(e, a, t.ID, img, f.replace) })
}

func attachRun(e *env, a *app.App, id string, img picture.Prepared, replace *int) (render.Summary, error) {
	named, err := a.Board().Resolve(id)
	if err != nil {
		return render.Summary{}, err
	}
	var added []task.Image
	did := "attached"
	if replace == nil {
		added, err = a.AttachImages(id, []picture.Prepared{img})
	} else {
		did = "replaced"
		var im task.Image
		if im, err = a.ReplaceImage(id, *replace, img); im.Number != 0 {
			added = []task.Image{im}
		}
	}
	if len(added) == 0 {
		return render.Summary{}, err
	}
	return printImagesChanged(e, a, named, "attach", fmt.Sprintf("image %d %s", added[0].Number, did), err)
}

// printImagesChanged is what a command that changed the images of named
// reports, and its summary. An err came after the change: then there is a
// headline and no tree, as the board may be stale.
func printImagesChanged(e *env, a *app.App, named *task.Task, verb, did string, err error) (render.Summary, error) {
	summary := render.Summary{Verb: verb, Named: []*task.Task{named}}
	if err != nil {
		fmt.Fprint(e.stdout, render.Headline(a.Board(), named, did, render.Options{Color: e.color()}))
		return summary, err
	}
	return summary, printUpdated(e, a, named.ID, true, did, "")
}

// readGiven reads the file to attach, which errors call file.
func readGiven(path, file string) ([]byte, error) {
	info, err := os.Stat(path)
	switch {
	case err != nil:
		return nil, fmt.Errorf("tasker: %w", err)
	case info.IsDir():
		return nil, fmt.Errorf("tasker: %s is a folder, not an image", file)
	case !info.Mode().IsRegular():
		return nil, fmt.Errorf("tasker: %s is not a regular file", file)
	case info.Size() > maxGiven:
		return nil, tooLarge(file, info.Size())
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("tasker: %w", err)
	}
	defer f.Close()
	// The file may grow, or not know its size.
	data, err := io.ReadAll(io.LimitReader(f, maxGiven+1))
	if err != nil {
		return nil, fmt.Errorf("tasker: %w", err)
	}
	if len(data) > maxGiven {
		return nil, tooLarge(file, int64(len(data)))
	}
	return data, nil
}

func tooLarge(file string, size int64) error {
	return fmt.Errorf("tasker: %s takes %s; the limit for a file is %d MB", file, picture.Size(int(size)), maxGiven>>20)
}

// path is a path as the user typed it, relative to the working directory of
// this run.
func (e *env) path(p string) string {
	if filepath.IsAbs(p) || filepath.VolumeName(p) != "" || p != "" && os.IsPathSeparator(p[0]) {
		return p
	}
	return filepath.Join(e.dir, p)
}
