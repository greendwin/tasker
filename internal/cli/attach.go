package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/greendwin/tasker/internal/app"
	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/desktop"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
	"github.com/spf13/cobra"
)

// attachFlags are the flags of attach. replace is nil without --replace.
type attachFlags struct {
	name     string
	original bool
	replace  *int
	update   bool
}

func newAttachCmd(e *env) *cobra.Command {
	var f attachFlags
	var replace int
	cmd := &cobra.Command{
		Use:   "attach <ref> [<file>...]",
		Short: "Attach files to a task",
		Long: "Attach files to a task: any regular file, several at once. When none is given,\n" +
			"they come from the clipboard: files copied in a file manager, or else an image.\n" +
			"Over SSH that is the clipboard of the remote machine. All files are attached in\n" +
			"one step, or none.\n\n" +
			"A PNG or JPEG is stored as a PNG with at most 256 colours, in its own size in\n" +
			"pixels, unless that is no smaller; what is stored may take up to 1 MB. A GIF, an\n" +
			"animated PNG, an image that carries a rotation, and anything given with --original\n" +
			"are stored as the file is. Any other file is stored as it is, and may take up to\n" +
			"5 MB.\n\n" +
			"--replace with the same content and name changes nothing.\n\n" +
			"--update puts one file in place of the task's file with the same name, or\n" +
			"attaches it when there is none, so it can be repeated after every change. The\n" +
			"same content changes nothing.\n\n" +
			"tasker sync sends files along with the board: a file synced to a public\n" +
			"repository is public. Taking it off the task does not take it back;\n" +
			"tasker cleanup --unused does, but not from copies that were already made.",
		Args:              cobra.MinimumNArgs(1),
		ValidArgsFunction: e.completeAttach,
		RunE: func(cmd *cobra.Command, args []string) error {
			if cmd.Flags().Changed("replace") {
				f.replace = &replace
			}
			return runAttach(cmd.Context(), e, args[0], args[1:], f)
		},
	}
	cmd.Flags().StringVar(&f.name, "name", "", "the file's `name`; a file gives its own")
	cmd.Flags().BoolVar(&f.original, "original", false, "do not shrink an image")
	cmd.Flags().IntVar(&replace, "replace", 0,
		"put the file in place of the one with this `number`; it keeps the name unless --name is given")
	cmd.Flags().BoolVar(&f.update, "update", false,
		"put the file in place of the task's file with the same name, or attach it when there is none")
	completeFlag(cmd, "replace", e.completeFileNumbers)
	return cmd
}

func runAttach(ctx context.Context, e *env, ref string, given []string, f attachFlags) (err error) {
	if err := f.allow(len(given)); err != nil {
		return err
	}
	if f.update && f.replace != nil {
		return errors.New("tasker: --update and --replace do not go together")
	}
	if f.update && len(given) == 0 { // what the clipboard holds may have no name
		return errors.New("tasker: --update needs a file")
	}
	if f.name != "" && attachment.SafeName(f.name, "") == "" {
		return fmt.Errorf("tasker: %q cannot be the name of a file", f.name)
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

	// What can be refused at once is, before the clipboard, which takes a while.
	t, err := resolve(a.Board(), ref)
	if err != nil {
		return err
	}
	if f.replace != nil {
		if _, ok := t.FileNumbered(*f.replace); !ok {
			return &app.NoFileError{Ref: render.HeaderRef(t), Number: *f.replace}
		}
	}
	// Every file is read and prepared before one is stored.
	var prepared []attachment.Prepared
	for _, file := range given {
		p, err := prepareFile(e.path(file), file, f)
		if err != nil {
			return err
		}
		prepared = append(prepared, p)
	}
	if len(given) == 0 {
		if prepared, err = e.prepareClipboard(ctx, f); err != nil {
			return err
		}
	}
	if f.update {
		return e.command(a, func() (render.Summary, error) { return updateRun(e, a, t.ID, prepared[0]) })
	}
	return e.command(a, func() (render.Summary, error) { return attachRun(e, a, t.ID, prepared, f.replace) })
}

// allow refuses the flags that need exactly one file when there are n.
func (f attachFlags) allow(n int) error {
	switch {
	case n > 1 && f.update:
		return errors.New("tasker: --update goes with one file")
	case n > 1 && f.name != "":
		return errors.New("tasker: --name goes with one file")
	case n > 1 && f.replace != nil:
		return errors.New("tasker: --replace goes with one file")
	}
	return nil
}

// readClipboard is what the clipboard holds, ready to attach: all of the files
// copied in a file manager, or the first error, or else an image without a name.
func (e *env) readClipboard(ctx context.Context) ([]attachment.Prepared, error) {
	return e.prepareClipboard(ctx, attachFlags{})
}

// prepareClipboard is readClipboard with the flags of attach.
func (e *env) prepareClipboard(ctx context.Context, f attachFlags) ([]attachment.Prepared, error) {
	read := desktop.ReadClipboard
	if e.clipboard != nil {
		read = e.clipboard
	}
	held, err := read(ctx)
	if err != nil {
		return nil, err
	}
	if len(held.Files) == 0 {
		img, err := attachment.Prepare(held.Image, f.name, f.original)
		if err == nil && !img.IsImage() {
			err = picture.ErrUnknownFormat // it was offered as a picture
		}
		if err != nil {
			return nil, err
		}
		return []attachment.Prepared{img}, nil
	}
	if err := f.allow(len(held.Files)); err != nil {
		return nil, err
	}
	return prepareFiles(held.Files, f)
}

// maxTogether is how many bytes the files of a clipboard or a paste may take
// in all, as they are held in memory together.
const maxTogether = 100 << 20

// prepareFiles prepares the files of a clipboard or a paste: all of them, or
// the first error.
func prepareFiles(paths []string, f attachFlags) ([]attachment.Prepared, error) {
	var total int64
	for _, path := range paths {
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			total += info.Size()
		}
	}
	if len(paths) > 1 && total > maxTogether { // one alone has a limit of its own
		return nil, fmt.Errorf("tasker: the files take %s together, more than the %d MB that can be attached at once",
			picture.Size(int(total)), maxTogether>>20)
	}
	var prepared []attachment.Prepared
	for _, path := range paths {
		p, err := prepareFile(path, filepath.Base(path), f)
		if err != nil {
			return nil, err
		}
		prepared = append(prepared, p)
	}
	return prepared, nil
}

// prepareFile reads the file to attach, which errors call file, and prepares
// it. It keeps its name unless the flags say otherwise. The names in an error
// are safe to print.
func prepareFile(path, file string, f attachFlags) (_ attachment.Prepared, err error) {
	defer func() {
		if err != nil {
			err = errors.New(render.StripControl(err.Error()))
		}
	}()
	data, err := readGiven(path, file)
	if err != nil {
		return attachment.Prepared{}, err
	}
	name := f.name
	if name == "" && f.replace == nil {
		name = filepath.Base(file)
	}
	p, err := attachment.Prepare(data, name, f.original)
	if err != nil {
		return attachment.Prepared{}, fmt.Errorf("tasker: %s: %s", file, message(err))
	}
	return p, nil
}

func attachRun(e *env, a *app.App, id string, files []attachment.Prepared, replace *int) (render.Summary, error) {
	named, err := a.Board().Resolve(id)
	if err != nil {
		return render.Summary{}, err
	}
	if replace != nil {
		return replaceRun(e, a, named, *replace, files[0])
	}
	added, err := a.AttachFiles(id, files)
	if len(added) == 0 {
		return render.Summary{}, err
	}
	which := make([]string, len(added))
	for i, f := range added {
		which[i] = strconv.Itoa(f.Number)
	}
	noun := "file "
	if len(added) > 1 {
		noun = "files "
	}
	return printFilesChanged(e, a, named, "attach", noun+strings.Join(which, ", ")+" attached", err)
}

// updateRun puts p in place of the task's file of its name, or attaches it.
func updateRun(e *env, a *app.App, id string, p attachment.Prepared) (render.Summary, error) {
	if p.Name == "" {
		return render.Summary{}, errors.New("tasker: --update needs a name to look for: give one with --name")
	}
	named, err := a.Board().Resolve(id)
	if err != nil {
		return render.Summary{}, err
	}
	var same []int
	for _, f := range named.Files {
		if f.Name == p.Name {
			same = append(same, f.Number)
		}
	}
	switch len(same) {
	case 0:
		return attachRun(e, a, id, []attachment.Prepared{p}, nil)
	case 1:
		return attachRun(e, a, id, []attachment.Prepared{p}, &same[0])
	}
	numbers := make([]string, len(same))
	for i, n := range same {
		numbers[i] = strconv.Itoa(n)
	}
	return render.Summary{}, fmt.Errorf("tasker: %s has several files named %s: %s; choose one with --replace",
		render.HeaderRef(named), render.StripControl(p.Name), strings.Join(numbers, ", "))
}

func replaceRun(e *env, a *app.App, named *task.Task, number int, p attachment.Prepared) (render.Summary, error) {
	old, _ := named.FileNumbered(number)
	got, changed, err := a.ReplaceFile(named.ID, number, p)
	if err != nil && !changed {
		return render.Summary{}, err
	}
	if !changed {
		return render.Summary{}, printUpdated(e, a, named.ID, false, "", fmt.Sprintf("file %d is already that", number))
	}
	did := "replaced"
	if got.Hash == old.Hash && got.Added.Equal(old.Added) {
		did = "renamed" // only the name differs
	}
	return printFilesChanged(e, a, named, "attach", fmt.Sprintf("file %d %s", number, did), err)
}

// printFilesChanged is what a command that changed the files of named
// reports, and its summary. An err came after the change: then there is a
// headline and no tree, as the board may be stale.
func printFilesChanged(e *env, a *app.App, named *task.Task, verb, did string, err error) (render.Summary, error) {
	summary := render.Summary{Verb: verb, Named: []*task.Task{named}}
	if err != nil {
		fmt.Fprint(e.stdout, render.Headline(a.Board(), named, did, render.Options{Color: e.color()}))
		return summary, err
	}
	return summary, printUpdated(e, a, named.ID, true, did, "")
}

// readGiven reads the file to attach, which errors call file. The size is that
// of the file opened, not of the path, which may be another file by now; how
// much may be read depends on how the file starts.
func readGiven(path, file string) ([]byte, error) {
	// A pipe would block the open until someone writes to it.
	if info, err := os.Stat(path); err == nil {
		if err := wantRegular(info, file); err != nil {
			return nil, err
		}
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("tasker: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("tasker: %w", err)
	}
	if err := wantRegular(info, file); err != nil {
		return nil, err
	}
	start := make([]byte, 16)
	n, err := io.ReadFull(f, start)
	if err != nil && err != io.EOF && err != io.ErrUnexpectedEOF {
		return nil, fmt.Errorf("tasker: %w", err)
	}
	start = start[:n]
	limit := attachment.Limit(start)
	if info.Size() > limit {
		return nil, tooLarge(file, info.Size(), limit)
	}
	// The file may grow, or not know its size.
	rest, err := io.ReadAll(io.LimitReader(f, limit+1-int64(n)))
	if err != nil {
		return nil, fmt.Errorf("tasker: %w", err)
	}
	data := append(start, rest...)
	if int64(len(data)) > limit {
		return nil, tooLarge(file, int64(len(data)), limit)
	}
	return data, nil
}

// wantRegular refuses a folder, a device or a pipe.
func wantRegular(info os.FileInfo, file string) error {
	switch {
	case info.IsDir():
		return fmt.Errorf("tasker: %s is a folder, not a file", file)
	case !info.Mode().IsRegular():
		return fmt.Errorf("tasker: %s is not a regular file", file)
	}
	return nil
}

func tooLarge(file string, size, limit int64) error {
	return fmt.Errorf("tasker: %s takes %s; the limit for a file is %d MB", file, picture.Size(int(size)), limit>>20)
}

// path is a path as the user typed it, relative to the working directory of
// this run.
func (e *env) path(p string) string {
	if filepath.IsAbs(p) || filepath.VolumeName(p) != "" || p != "" && os.IsPathSeparator(p[0]) {
		return p
	}
	return filepath.Join(e.dir, p)
}
