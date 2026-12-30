// This file is the files of a ticket. A ticket names a file in a label; the
// data is held beside the board, so a write stores, labels and cleans up.
package app

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

// fileNow is the time files age by. Tests swap it.
var fileNow = time.Now

// NoFileError reports a file number the task does not have.
type NoFileError struct {
	Ref    string
	Number int
}

func (e *NoFileError) Error() string {
	return fmt.Sprintf("tasker: %s has no file %d", e.Ref, e.Number)
}

// AttachFiles puts files on a task, in one write, and returns their records.
// Each gets a number the task never used before. An error with records means
// that the files are on the task and something after that failed.
func (a *App) AttachFiles(ref string, imgs []picture.Prepared) ([]task.File, error) {
	t, err := a.fileTask(ref)
	if err != nil || len(imgs) == 0 {
		return nil, err
	}
	last, err := a.lastFileNumber(t.ID)
	if err != nil {
		return nil, err
	}
	if last > task.MaxFileNumber-len(imgs) {
		return nil, fmt.Errorf("tasker: %s has no file numbers left", render.HeaderRef(t))
	}
	records := make([]task.File, len(imgs))
	for i, img := range imgs {
		if records[i], err = a.storeFile(img, last+1+i, img.Name); err != nil {
			return nil, err
		}
	}
	return a.labelFiles(t.ID, records, nil)
}

// ReplaceFile puts a file in place of the one with that number. It keeps the
// name too, unless img has one. A record with an error is as in AttachFiles.
func (a *App) ReplaceFile(ref string, number int, img picture.Prepared) (task.File, error) {
	t, err := a.fileTask(ref)
	if err != nil {
		return task.File{}, err
	}
	old, err := pickFiles(t, []int{number})
	if err != nil {
		return task.File{}, err
	}
	name := img.Name
	if name == "" {
		name = picture.SafeName(old[0].Name, img.Format)
	}
	record, err := a.storeFile(img, number, name)
	if err != nil {
		return task.File{}, err
	}
	written, err := a.labelFiles(t.ID, []task.File{record}, a.storedFileLabels(t.ID, old))
	if len(written) == 0 {
		return task.File{}, err
	}
	return written[0], err
}

// RenameFile names a file and reports whether that changed its name.
func (a *App) RenameFile(ref string, number int, name string) (changed bool, err error) {
	t, err := a.fileTask(ref)
	if err != nil {
		return false, err
	}
	picked, err := pickFiles(t, []int{number})
	if err != nil {
		return false, err
	}
	old := picked[0]
	_, format, state := a.readFile(old.Hash)
	if state != task.FileHere {
		format = namedFormat(old.Name)
	}
	renamed := old
	if renamed.Name = picture.SafeName(name, format); renamed.Name == "" {
		return false, fmt.Errorf("tasker: %q cannot be the name of a file", name)
	}
	if renamed.Name == old.Name {
		return false, nil
	}
	if err := a.repo.SetLabels(t.ID, []string{renamed.Label()}, a.storedFileLabels(t.ID, picked)); err != nil {
		return false, err
	}
	return true, a.reloadAfterWrite()
}

// RemoveFiles takes files off a task, all or none, and returns their records.
// The data stays for task.FileKept, so that an undo finds it.
func (a *App) RemoveFiles(ref string, numbers []int) ([]task.File, error) {
	t, err := a.fileTask(ref)
	if err != nil || len(numbers) == 0 {
		return nil, err
	}
	picked, err := pickFiles(t, numbers)
	if err != nil {
		return nil, err
	}
	if err := a.repo.SetLabels(t.ID, nil, a.storedFileLabels(t.ID, picked)); err != nil {
		return nil, err
	}
	return picked, a.reloadAfterWrite()
}

// Files is the data and file name of the files given, all without
// numbers, and those that are not here.
func (a *App) Files(ref string, numbers []int) ([]task.FileContent, []task.MissingFile, error) {
	t, err := a.board.Resolve(ref)
	if err != nil {
		return nil, nil, err
	}
	pick := t.Files
	if len(numbers) > 0 {
		if pick, err = pickFiles(t, numbers); err != nil {
			return nil, nil, err
		}
	}
	a.RefreshFiles() // a sync elsewhere may have fetched or deleted some
	if _, err := a.filesHeld(); err != nil {
		return nil, nil, err
	}
	var files []task.FileContent
	var missing []task.MissingFile
	used := map[string]bool{}
	for _, im := range pick {
		data, format, state := a.readFile(im.Hash)
		if state != task.FileHere {
			if state == task.FileAway && a.FileState(im) == task.FileRemoved {
				state = task.FileRemoved
			}
			missing = append(missing, task.MissingFile{File: im, State: state})
			continue
		}
		name := picture.SafeName(im.Name, format)
		if name == "" {
			name = unnamedFile(t, im.Number, format)
		}
		files = append(files, task.FileContent{File: im, Name: uniqueName(name, used), Data: data})
	}
	return files, missing, nil
}

// FileState is where a file stands. The answer is remembered until Reload or
// RefreshFiles, as a view asks for it at every redraw; only one that was not
// here is looked for again, now and then. Looking for a file
// that is not here reads the whole board, so the task's others are looked for
// along with it.
func (a *App) FileState(img task.File) task.FileState {
	if state, ok := a.fileStates[img.Hash]; ok {
		if state == task.FileHere || !a.arrived(img.Hash) {
			return state
		}
		a.fileStates[img.Hash] = task.FileHere
		return task.FileHere
	}
	if a.fileStates == nil {
		a.fileStates = map[string]task.FileState{}
	}
	held, err := a.filesHeld()
	if err == nil && held[img.Hash] {
		a.fileStates[img.Hash] = task.FileHere
		return task.FileHere
	}
	// Away also when it cannot be told: this state promises nothing.
	hashes := []string{img.Hash}
	a.fileStates[img.Hash] = task.FileAway
	if err != nil {
		return task.FileAway
	}
	for _, im := range a.filesBeside(img) {
		if _, told := a.fileStates[im.Hash]; !told && !held[im.Hash] {
			hashes = append(hashes, im.Hash)
			a.fileStates[im.Hash] = task.FileAway
		}
	}
	if lives, err := a.repo.FileLivesToShow(hashes, fileNow()); err == nil {
		for _, h := range hashes {
			if lives[h] == task.FileDead {
				a.fileStates[h] = task.FileRemoved
			}
		}
	}
	return a.fileStates[img.Hash]
}

// filesListed is how long the list of the files held here is trusted when one
// is not on it.
const filesListed = 5 * time.Second

// arrived reports whether a file that was not here is by now: a sync in
// another process fetches one without moving the board. It lists the files
// again once the list is old, so most asks start no git.
func (a *App) arrived(hash string) bool {
	if now := fileNow(); now.Sub(a.heldAt) >= filesListed {
		a.heldAt = now // after a failure too
		if held, err := a.repo.FileRefs(); err == nil {
			a.heldFiles = held
		}
	}
	return a.heldFiles[hash]
}

// filesBeside is the files of the task that has img, none when no task does.
func (a *App) filesBeside(img task.File) []task.File {
	for _, t := range a.board.Tasks {
		if slices.Contains(t.Files, img) {
			return t.Files
		}
	}
	return nil
}

// RefreshFiles forgets what FileState remembers.
func (a *App) RefreshFiles() { a.heldFiles, a.fileStates = nil, nil }

// fileTask is the task whose files are about to change, on a healed board as
// it is now: another process may have taken a file off since it was loaded.
func (a *App) fileTask(ref string) (*task.Task, error) {
	if err := a.reloadIfMoved(); err != nil {
		return nil, err
	}
	if _, err := a.Heal(); err != nil {
		return nil, err
	}
	return a.board.Resolve(ref)
}

// lastFileNumber is the highest number a file of the task ever had, 0 for
// none.
func (a *App) lastFileNumber(id string) (int, error) {
	labels, err := a.repo.LabelsEver(id, task.FilePrefix)
	if err != nil {
		return 0, err
	}
	last := 0
	for _, l := range labels {
		if im, ok := task.ParseFile(l); ok {
			last = max(last, im.Number)
		}
	}
	return last, nil
}

// storeFile stores the data of a file and returns the record for it.
func (a *App) storeFile(img picture.Prepared, number int, name string) (task.File, error) {
	// Without an author the label write would fail, and leave a ref that no
	// board names and so nothing deletes.
	if _, err := a.repo.Identity(); err != nil {
		return task.File{}, err
	}
	hash, err := a.repo.StoreFile(img.Data)
	if err != nil {
		return task.File{}, err
	}
	return task.File{
		Number: number, Hash: hash, Bytes: len(img.Data), Format: string(img.Format), Width: img.Width, Height: img.Height,
		Added: time.Unix(time.Now().Unix(), 0), Name: name,
	}, nil
}

// labelFiles puts the records of files just stored on the task in place of
// the labels in remove, and reloads. It returns the records once they are on
// the task, whatever fails after that.
func (a *App) labelFiles(id string, records []task.File, remove []string) ([]task.File, error) {
	add := make([]string, len(records))
	for i, im := range records {
		add[i] = im.Label()
	}
	write := func() error { return a.repo.SetLabels(id, add, remove) }
	if a.fileLabelsHook != nil {
		plain := write
		write = func() error { return a.fileLabelsHook(plain) }
	}
	if err := write(); err != nil {
		// The refs of the files just stored stay. No board commit ever named
		// them, and a cleanup keeps such files until one has.
		return nil, err
	}
	// A picture attached before may have been due for deletion, and another
	// process may have deleted it before the label said it is in use again.
	var holdErr error
	for _, im := range records {
		if err := a.repo.HoldFile(im.Hash); err != nil && holdErr == nil {
			holdErr = fmt.Errorf("tasker: file %d is on the task, but its data may be lost: %w", im.Number, readBackCause{err})
		}
	}
	a.dropDeadFiles()
	return records, errors.Join(holdErr, a.reloadAfterWrite())
}

// dropDeadFiles deletes the files no longer in use. With a remote a sync does
// it. A failure is ignored: the next attach tries again.
func (a *App) dropDeadFiles() {
	if remote, err := a.repo.HasRemote(); err != nil || remote {
		return
	}
	held, err := a.repo.FileRefs()
	if err != nil {
		return
	}
	hashes := make([]string, 0, len(held))
	for h := range held {
		hashes = append(hashes, h)
	}
	// Nothing goes between the answer and the deletion: a task may start to use
	// a file again at any time.
	lives, err := a.repo.FileLives(hashes, fileNow())
	if err != nil {
		return
	}
	_ = a.repo.DropFiles(slices.DeleteFunc(hashes, func(h string) bool { return lives[h] != task.FileDead }))
}

// storedFileLabels is the labels of a task that hold the files, as they are
// stored: another program may spell a record otherwise than File.Label.
func (a *App) storedFileLabels(id string, files []task.File) []string {
	var labels []string
	for _, s := range a.snaps {
		if s.ID != id {
			continue
		}
		for _, l := range s.Labels {
			if im, ok := task.ParseFile(l); ok && slices.Contains(files, im) {
				labels = append(labels, l)
			}
		}
	}
	return labels
}

// filesHeld is the files held here, remembered until RefreshFiles.
func (a *App) filesHeld() (map[string]bool, error) {
	if a.heldFiles == nil {
		held, err := a.repo.FileRefs()
		if err != nil {
			return nil, err
		}
		a.heldFiles, a.heldAt = held, fileNow()
	}
	return a.heldFiles, nil
}

// readFile is the data of a file and its format by content, when state is
// task.FileHere. The hash may come from someone else's board and name any file
// of this repository, so only a held file that is a picture is read out;
// anything else is away, or too large.
func (a *App) readFile(hash string) (data []byte, format picture.Format, state task.FileState) {
	held, err := a.filesHeld()
	if err != nil || !held[hash] {
		return nil, "", task.FileAway
	}
	data, err = a.repo.ReadFileData(hash)
	if errors.Is(err, gitbug.ErrFileTooLarge) {
		return nil, "", task.FileTooLarge
	}
	format, ok := picture.Sniff(data)
	if err != nil || !ok {
		return nil, "", task.FileAway
	}
	return data, format, task.FileHere
}

// pickFiles is the files of the task with those numbers, each once, or a
// NoFileError for the first number it lacks.
func pickFiles(t *task.Task, numbers []int) ([]task.File, error) {
	var picked []task.File
	for i, n := range numbers {
		im, ok := t.FileNumbered(n)
		if !ok {
			return nil, &NoFileError{Ref: render.HeaderRef(t), Number: n}
		}
		if !slices.Contains(numbers[:i], n) {
			picked = append(picked, im)
		}
	}
	return picked, nil
}

// namedFormat is the format a stored name stands for, PNG when it tells none.
func namedFormat(name string) picture.Format {
	for _, f := range []picture.Format{picture.JPEG, picture.GIF} {
		if name != "" && picture.SafeName(name, f) == name {
			return f
		}
	}
	return picture.PNG
}

// unnamedFile is the file name of a file without a name. The alias is a label
// of the board too, so the result is made safe like any other name.
func unnamedFile(t *task.Task, number int, format picture.Format) string {
	name := shortID(t.ID) + "-" + strconv.Itoa(number)
	if t.Alias != "" {
		name = t.Alias + "-" + name
	}
	return picture.SafeName(name, format)
}

// uniqueName is name, or name with the first free number from 2 before its
// ending when used has it. Case does not count, as on Windows and macOS.
func uniqueName(name string, used map[string]bool) string {
	dot := strings.LastIndexByte(name, '.')
	unique := name
	for n := 2; used[strings.ToLower(unique)]; n++ {
		unique = name[:dot] + "-" + strconv.Itoa(n) + name[dot:]
	}
	used[strings.ToLower(unique)] = true
	return unique
}
