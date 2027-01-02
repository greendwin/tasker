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

const noFiles = "No files to show."

var (
	errRemoveNeedsNumber = errors.New("tasker: --remove needs the number of the file to remove")
	errRenameNeedsOne    = errors.New("tasker: --rename needs the number of one file")
	errForceNeedsSave    = errors.New("tasker: --force goes with --save")
)

// openFiles is a variable so that a test starts no viewer.
var openFiles = desktop.OpenFiles

// filesFlags are the flags of files. save, open, rename and remove say which
// action was asked for, at most one.
type filesFlags struct {
	save, force, open, rename, remove bool

	savePath string
	name     string
}

func newFilesCmd(e *env) *cobra.Command {
	var f filesFlags
	cmd := &cobra.Command{
		Use:   "files <ref> [<number>...]",
		Short: "List, save, open, rename or remove the files of a task",
		Long: "List the files of a task, all of them or those with the numbers given.\n\n" +
			"--save writes them to the current folder, or to the path given after it. A path\n" +
			"that is a folder or ends in a slash is a folder; any other is the file name for\n" +
			"a single file. A folder with a number for a name is written as ./2. No file is\n" +
			"overwritten without --force.\n\n" +
			"--open shows the images among them in the system's viewer; any other file is\n" +
			"named, to be saved with --save. A file that is not on this machine is named\n" +
			"too, and the others are saved or opened all the same.",
		Example: "  tasker files d9 --save\n" +
			"  tasker files d9 2 --save ~/tmp\n" +
			"  tasker files d9 2 --save ~/tmp/other.png\n" +
			"  tasker files d9 2 --rename login",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: e.completeFiles,
		RunE: func(cmd *cobra.Command, args []string) error {
			f.save, f.rename = cmd.Flags().Changed("save"), cmd.Flags().Changed("rename")
			return runFiles(e, args[0], args[1:], f)
		},
	}
	cmd.Flags().StringVar(&f.savePath, "save", "", "save the files to a folder or a file")
	// Cobra does not take the value of such a flag after a space, so a path
	// there is read as an argument.
	cmd.Flags().Lookup("save").NoOptDefVal = "."
	cmd.Flags().BoolVar(&f.force, "force", false, "let --save overwrite files")
	cmd.Flags().BoolVar(&f.open, "open", false, "open the images in the system's viewer")
	cmd.Flags().StringVar(&f.name, "rename", "", "give one file this `name`")
	cmd.Flags().BoolVar(&f.remove, "remove", false, "take the files given off the task")
	cmd.MarkFlagsMutuallyExclusive("save", "open", "rename", "remove")
	completeFlag(cmd, "save", completeFileNames)
	return cmd
}

func runFiles(e *env, ref string, args []string, f filesFlags) (err error) {
	numbers, paths, err := fileArgs(args)
	if err != nil {
		return err
	}
	if len(paths) > 0 {
		if !f.save {
			return fmt.Errorf("tasker: %q is not the number of a file", paths[0])
		}
		if len(paths) > 1 || f.savePath != "." {
			return fmt.Errorf("tasker: %q is one path too many: --save takes one", paths[len(paths)-1])
		}
		f.savePath = paths[0]
	}
	if f.savePath, err = expandHome(f.savePath); err != nil {
		return err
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
		// files --save out/ b3: --save takes no value after a space.
		if f.save && len(paths) == 1 {
			if _, perr := resolve(a.Board(), paths[0]); perr == nil {
				return fmt.Errorf("%w; the task comes first: tasker files %s --save %s", err, paths[0], ref)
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
		return withFiles(e, a, t, numbers, func(files []task.FileContent, single bool) error {
			return saveFiles(e, files, single, f.savePath, f.force)
		})
	case f.open:
		return withFiles(e, a, t, numbers, func(files []task.FileContent, _ bool) error { return openImages(e, files) })
	}
	return listFiles(e, a, t, numbers)
}

// expandHome puts the home folder in place of a leading ~, which the shell
// leaves in --save=~/x and in quotes.
func expandHome(path string) (string, error) {
	rest, ok := strings.CutPrefix(path, "~")
	if !ok || rest != "" && !os.IsPathSeparator(rest[0]) {
		return path, nil
	}
	home, err := homeDir()
	if err != nil {
		return "", fmt.Errorf("tasker: %s: %w", path, err)
	}
	return home + rest, nil // not Join, which drops the slash that asks for a folder
}

// fileArgs tells the numbers among the arguments after the ref from the rest,
// which may be the path for --save.
func fileArgs(args []string) (numbers []int, paths []string, err error) {
	for _, arg := range args {
		n, err := strconv.Atoi(arg)
		switch {
		case err == nil:
			numbers = append(numbers, n)
		case errors.Is(err, strconv.ErrRange):
			return nil, nil, fmt.Errorf("tasker: %s is not the number of a file", arg)
		default:
			paths = append(paths, arg)
		}
	}
	return numbers, paths, nil
}

func listFiles(e *env, a *app.App, t *task.Task, numbers []int) error {
	files := t.Files
	if len(numbers) > 0 {
		files = nil
		for _, n := range numbers {
			f, ok := t.FileNumbered(n)
			if !ok {
				return &app.NoFileError{Ref: render.HeaderRef(t), Number: n}
			}
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		fmt.Fprintln(e.stdout, noFiles)
		return nil
	}
	listed := *t
	listed.Files = files
	for _, line := range render.FileLines(&listed, a.FileState, render.NewStyles(e.color())) {
		fmt.Fprintln(e.stdout, line)
	}
	return nil
}

func renameRun(e *env, a *app.App, id string, number int, name string) (render.Summary, error) {
	named, err := a.Board().Resolve(id)
	if err != nil {
		return render.Summary{}, err
	}
	changed, err := a.RenameFile(id, number, name)
	if err != nil && !changed {
		return render.Summary{}, err
	}
	if !changed {
		return render.Summary{}, printUpdated(e, a, id, false, "", fmt.Sprintf("file %d already has that name", number))
	}
	return printFilesChanged(e, a, named, "rename file", fmt.Sprintf("file %d renamed", number), err)
}

func removeRun(e *env, a *app.App, id string, numbers []int) (render.Summary, error) {
	named, err := a.Board().Resolve(id)
	if err != nil {
		return render.Summary{}, err
	}
	removed, err := a.RemoveFiles(id, numbers)
	if len(removed) == 0 {
		return render.Summary{}, err
	}
	which := make([]string, len(removed))
	for i, f := range removed {
		which[i] = strconv.Itoa(f.Number)
	}
	noun, verb := "file ", "remove file"
	if len(which) > 1 {
		noun, verb = "files ", "remove files"
	}
	return printFilesChanged(e, a, named, verb, noun+strings.Join(which, ", ")+" removed", err)
}

// withFiles hands do the files that are here; single says that only one
// was asked for. Each of the others is named on stderr with the reason, and
// makes the command fail.
func withFiles(e *env, a *app.App, t *task.Task, numbers []int, do func(files []task.FileContent, single bool) error) error {
	if len(t.Files) == 0 && len(numbers) == 0 {
		return fmt.Errorf("tasker: %s has no files", render.HeaderRef(t))
	}
	files, missing, err := a.Files(t.ID, numbers)
	if err != nil {
		return err
	}
	if len(files) > 0 {
		err = do(files, len(files)+len(missing) == 1)
	}
	for _, m := range missing {
		which := strings.TrimSpace(fmt.Sprintf("file %d %s", m.File.Number, render.StripControl(m.File.Name)))
		printError(e, fmt.Errorf("tasker: %s: %s", which, render.MissingReason(m)))
	}
	if err == nil && len(missing) > 0 {
		return errRefused
	}
	return err
}

// openImages opens the pictures among files. Each of the others is named on
// stderr, and makes the command fail; with no picture the viewer is not started.
func openImages(e *env, files []task.FileContent) error {
	var images []task.FileContent
	refused := false
	for _, f := range files {
		if f.IsImage() {
			images = append(images, f)
			continue
		}
		which := strings.TrimSpace(fmt.Sprintf("file %d %s", f.File.Number, render.StripControl(f.File.Name)))
		printError(e, fmt.Errorf("tasker: %s: not an image; use --save", which))
		refused = true
	}
	if len(images) > 0 {
		if err := openFiles(images); err != nil {
			return err
		}
	}
	if refused {
		return errRefused
	}
	return nil
}

// saveFiles writes the files to the folder or file name typed. All are
// checked first, so that nothing is written when one is in the way.
func saveFiles(e *env, files []task.FileContent, single bool, typed string, force bool) error {
	info, err := os.Stat(e.path(typed))
	newFolder := typed != "" && os.IsPathSeparator(typed[len(typed)-1])
	folder := newFolder || err == nil && info.IsDir()
	if !folder && !single {
		return fmt.Errorf("tasker: %s is not a folder, and there are several files; end it in a slash to make one", typed)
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
		if err := writeFile(e.path(targets[i]), f.Data, force); err != nil {
			return fmt.Errorf("tasker: saving file %d: %w", f.File.Number, err)
		}
		fmt.Fprintf(e.stdout, "File %d saved to %s\n", f.File.Number, targets[i])
	}
	return nil
}

// writeFile writes a file, an existing one only with force. The file is then
// written beside it and put in its place: a link is replaced, never followed,
// and a failure leaves the old file. A file that could not be finished is
// removed.
func writeFile(path string, data []byte, force bool) error {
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
