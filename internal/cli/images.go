package cli

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/desktop"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

const noImages = "No images to show."

var (
	errRemoveNeedsNumber = errors.New("tasker: --remove needs the number of the image to remove")
	errRenameNeedsOne    = errors.New("tasker: --rename needs the number of one image")
	errForceNeedsSave    = errors.New("tasker: --force goes with --save")
)

// openImages is a variable so that a test starts no viewer.
var openImages = desktop.OpenFiles

// imagesFlags are the flags of images. save, open, rename and remove say which
// action was asked for, at most one.
type imagesFlags struct {
	save, force, open, rename, remove bool

	savePath string
	name     string
}

func newImagesCmd(e *env) *cobra.Command {
	var f imagesFlags
	cmd := &cobra.Command{
		Use:   "images <ref> [<number>...]",
		Short: "List, save, open, rename or remove the images of a task",
		Long: "List the images of a task, all of them or those with the numbers given.\n\n" +
			"--save writes them to the current folder, or to the path given after it. A path\n" +
			"that is a folder or ends in a slash is a folder; any other is the file name for\n" +
			"a single image. A folder with a number for a name is written as ./2. No file is\n" +
			"overwritten without --force.\n\n" +
			"--open shows them in the system's viewer. An image that is not on this machine\n" +
			"is named, and the others are saved or opened all the same.",
		Example: "  tasker images d9 --save\n" +
			"  tasker images d9 2 --save ~/tmp\n" +
			"  tasker images d9 2 --save ~/tmp/other.png\n" +
			"  tasker images d9 2 --rename login",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: e.completeImages,
		RunE: func(cmd *cobra.Command, args []string) error {
			f.save, f.rename = cmd.Flags().Changed("save"), cmd.Flags().Changed("rename")
			return runImages(e, args[0], args[1:], f)
		},
	}
	cmd.Flags().StringVar(&f.savePath, "save", "", "save the images to a folder or a file")
	// Cobra does not take the value of such a flag after a space, so a path
	// there is read as an argument.
	cmd.Flags().Lookup("save").NoOptDefVal = "."
	cmd.Flags().BoolVar(&f.force, "force", false, "let --save overwrite files")
	cmd.Flags().BoolVar(&f.open, "open", false, "open the images in the system's viewer")
	cmd.Flags().StringVar(&f.name, "rename", "", "give one image this `name`")
	cmd.Flags().BoolVar(&f.remove, "remove", false, "take the images given off the task")
	cmd.MarkFlagsMutuallyExclusive("save", "open", "rename", "remove")
	completeFlag(cmd, "save", completeFileNames)
	return cmd
}

func runImages(e *env, ref string, args []string, f imagesFlags) (err error) {
	numbers, paths, err := imageArgs(args)
	if err != nil {
		return err
	}
	if len(paths) > 0 {
		if !f.save {
			return fmt.Errorf("tasker: %q is not the number of an image", paths[0])
		}
		if len(paths) > 1 || f.savePath != "." {
			return fmt.Errorf("tasker: %q is one path too many: --save takes one", paths[len(paths)-1])
		}
		f.savePath = paths[0]
	}
	switch {
	case f.force && !f.save:
		return errForceNeedsSave
	case f.remove && len(numbers) == 0:
		return errRemoveNeedsNumber
	case f.rename && len(numbers) != 1:
		return errRenameNeedsOne
	}

	a, err := e.open()
	if err != nil {
		return err
	}
	defer func() {
		if cerr := a.Close(); err == nil {
			err = cerr
		}
	}()
	t, err := resolve(a.Board(), ref)
	if err != nil {
		// images --save out/ b3: --save takes no value after a space.
		if f.save && len(paths) == 1 {
			if _, perr := resolve(a.Board(), paths[0]); perr == nil {
				return fmt.Errorf("%w; the task comes first: tasker images %s --save %s", err, paths[0], ref)
			}
		}
		return err
	}

	switch {
	case f.rename:
		return e.command(a, func() (render.Summary, error) { return renameRun(e, a, t.ID, numbers[0], f.name) })
	case f.remove:
		return e.command(a, func() (render.Summary, error) { return removeRun(e, a, t.ID, numbers) })
	case f.save:
		return withImageFiles(e, a, t, numbers, func(files []task.ImageFile, single bool) error {
			return saveImages(e, files, single, f.savePath, f.force)
		})
	case f.open:
		return withImageFiles(e, a, t, numbers, func(files []task.ImageFile, _ bool) error { return openImages(files) })
	}
	return listImages(e, a, t, numbers)
}

// imageArgs tells the numbers among the arguments after the ref from the rest,
// which may be the path for --save.
func imageArgs(args []string) (numbers []int, paths []string, err error) {
	for _, arg := range args {
		n, err := strconv.Atoi(arg)
		switch {
		case err == nil:
			numbers = append(numbers, n)
		case errors.Is(err, strconv.ErrRange):
			return nil, nil, fmt.Errorf("tasker: %s is not the number of an image", arg)
		default:
			paths = append(paths, arg)
		}
	}
	return numbers, paths, nil
}

func listImages(e *env, a *app.App, t *task.Task, numbers []int) error {
	images := t.Images
	if len(numbers) > 0 {
		images = nil
		for _, n := range numbers {
			im, ok := t.ImageNumbered(n)
			if !ok {
				return &app.NoImageError{Ref: render.HeaderRef(t), Number: n}
			}
			images = append(images, im)
		}
	}
	if len(images) == 0 {
		fmt.Fprintln(e.stdout, noImages)
		return nil
	}
	for _, line := range render.ImageLines(images, a.ImageState) {
		fmt.Fprintln(e.stdout, line)
	}
	return nil
}

func renameRun(e *env, a *app.App, id string, number int, name string) (render.Summary, error) {
	named, err := a.Board().Resolve(id)
	if err != nil {
		return render.Summary{}, err
	}
	changed, err := a.RenameImage(id, number, name)
	if err != nil && !changed {
		return render.Summary{}, err
	}
	if !changed {
		return render.Summary{}, printUpdated(e, a, id, false, "", fmt.Sprintf("image %d already has that name", number))
	}
	return printImagesChanged(e, a, named, "rename image", fmt.Sprintf("image %d renamed", number), err)
}

func removeRun(e *env, a *app.App, id string, numbers []int) (render.Summary, error) {
	named, err := a.Board().Resolve(id)
	if err != nil {
		return render.Summary{}, err
	}
	removed, err := a.RemoveImages(id, numbers)
	if len(removed) == 0 {
		return render.Summary{}, err
	}
	which := make([]string, len(removed))
	for i, im := range removed {
		which[i] = strconv.Itoa(im.Number)
	}
	noun, verb := "image ", "remove image"
	if len(which) > 1 {
		noun, verb = "images ", "remove images"
	}
	return printImagesChanged(e, a, named, verb, noun+strings.Join(which, ", ")+" removed", err)
}

// withImageFiles hands do the images that are here; single says that only one
// was asked for. Each of the others is named on stderr with the reason, and
// makes the command fail.
func withImageFiles(e *env, a *app.App, t *task.Task, numbers []int, do func(files []task.ImageFile, single bool) error) error {
	if len(t.Images) == 0 && len(numbers) == 0 {
		return fmt.Errorf("tasker: %s has no images", render.HeaderRef(t))
	}
	files, missing, err := a.ImageFiles(t.ID, numbers)
	if err != nil {
		return err
	}
	if len(files) > 0 {
		err = do(files, len(files)+len(missing) == 1)
	}
	for _, m := range missing {
		which := strings.TrimSpace(fmt.Sprintf("image %d %s", m.Image.Number, render.StripControl(m.Image.Name)))
		printError(e, fmt.Errorf("tasker: %s: %s", which, render.MissingReason(m.State)))
	}
	if err == nil && len(missing) > 0 {
		return errRefused
	}
	return err
}

// saveImages writes the images to the folder or file name typed. All are
// checked first, so that nothing is written when one is in the way.
func saveImages(e *env, files []task.ImageFile, single bool, typed string, force bool) error {
	info, err := os.Stat(e.path(typed))
	newFolder := typed != "" && os.IsPathSeparator(typed[len(typed)-1])
	folder := newFolder || err == nil && info.IsDir()
	if !folder && !single {
		return fmt.Errorf("tasker: %s is not a folder, and there are several images; end it in a slash to make one", typed)
	}

	targets := make([]string, len(files))
	var there []string
	for i, f := range files {
		targets[i] = typed
		if folder {
			targets[i] = filepath.Join(typed, f.Name)
		}
		info, err := os.Lstat(e.path(targets[i]))
		if err != nil {
			continue // not there, or the write says what is wrong
		}
		linked, err := os.Stat(e.path(targets[i]))
		if err == nil {
			info = linked
		}
		dangling := err != nil && info.Mode()&os.ModeSymlink != 0
		switch {
		case info.IsDir():
			return fmt.Errorf("tasker: %s is a folder; nothing was saved", targets[i])
		case !info.Mode().IsRegular() && !dangling:
			return fmt.Errorf("tasker: %s is not a regular file; nothing was saved", targets[i])
		}
		there = append(there, targets[i])
	}
	if len(there) > 0 && !force {
		return fmt.Errorf("tasker: already there: %s; nothing was saved, use --force to overwrite", strings.Join(there, ", "))
	}

	if newFolder {
		if err := os.MkdirAll(e.path(typed), 0o755); err != nil {
			return fmt.Errorf("tasker: %w", err)
		}
	}
	for i, f := range files {
		if err := writeImage(e.path(targets[i]), f.Data, force); err != nil {
			return fmt.Errorf("tasker: saving image %d: %w", f.Image.Number, err)
		}
		fmt.Fprintf(e.stdout, "Image %d saved to %s\n", f.Image.Number, targets[i])
	}
	return nil
}

// writeImage writes a file, an existing one only with force. The image is then
// written beside it and put in its place: a link is replaced, never followed,
// and a failure leaves the old file. A file that could not be finished is
// removed.
func writeImage(path string, data []byte, force bool) error {
	made := path
	if force {
		made = filepath.Join(filepath.Dir(path), fmt.Sprintf(".tasker-%016x.tmp", rand.Uint64()))
	}
	// Not os.CreateTemp, which makes files only their owner can read.
	f, err := os.OpenFile(made, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && force {
		err = os.Rename(made, path)
	}
	if err != nil {
		_ = os.Remove(made)
	}
	return err
}
