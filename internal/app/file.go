// This file is the files of a ticket. A ticket names a file in a label; the
// data is held beside the board, so a write stores and labels.
package app

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/greendwin/tasker/internal/attachment"
	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/picture"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/task"
)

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
func (a *App) AttachFiles(ref string, prepared []attachment.Prepared) ([]task.File, error) {
	t, err := a.fileTask(ref)
	if err != nil || len(prepared) == 0 {
		return nil, err
	}
	past, err := a.pastFiles(t)
	if err != nil {
		return nil, err
	}
	numbers := freeNumbers(past.Files, len(prepared))
	if len(numbers) < len(prepared) {
		return nil, fmt.Errorf("tasker: %s has no file numbers left", render.HeaderRef(t))
	}
	records := make([]task.File, len(prepared))
	for i, p := range prepared {
		if records[i], err = a.storeFile(past, p, numbers[i], p.Name); err != nil {
			return nil, err
		}
		past.Files = append(past.Files, records[i]) // the next may have the same content
	}
	return a.labelFiles(t.ID, records, nil)
}

// freeNumbers is n numbers for new files, fewer when there are none left: those
// after the highest that the task ever used, and past the limit the lowest ones it
// never used. A number is not given again, as a comment may still name it.
func freeNumbers(past []task.File, n int) []int {
	used, last := map[int]bool{}, 0
	for _, f := range past {
		used[f.Number] = true
		last = max(last, f.Number)
	}
	var free []int
	for i := last + 1; len(free) < n && i <= task.MaxFileNumber; i++ {
		free = append(free, i)
	}
	for i := 1; len(free) < n && i < last; i++ {
		if !used[i] {
			free = append(free, i)
		}
	}
	return free
}

// ReplaceFile puts a file in place of the one with that number. It keeps the
// name too, unless p has one. changed says whether the board changed. The
// same content under the same name changes nothing, unless the record was
// cleaned up: then it is written anew. A record with an error is as in
// AttachFiles.
func (a *App) ReplaceFile(ref string, number int, p attachment.Prepared) (f task.File, changed bool, err error) {
	t, err := a.fileTask(ref)
	if err != nil {
		return task.File{}, false, err
	}
	old, err := pickFiles(t, []int{number})
	if err != nil {
		return task.File{}, false, err
	}
	name := p.Name
	if name == "" {
		name = attachment.SafeName(old[0].Name, p.Format)
	}
	past, err := a.pastFiles(t)
	if err != nil {
		return task.File{}, false, err
	}
	record, err := a.storeFile(past, p, number, name)
	if err != nil {
		return task.File{}, false, err
	}
	if _, cleaned := t.CleanedAt(old[0]); !cleaned && record.Hash == old[0].Hash {
		// The same file: only what the record says may change, not when it was added.
		record.Added = old[0].Added
		if record == old[0] {
			return old[0], false, nil // storeFile has put the data back if it was not here
		}
	}
	written, err := a.labelFiles(t.ID, []task.File{record}, a.storedFileLabels(t.ID, old))
	if len(written) == 0 {
		if err == nil { // labelFiles gives no records without an error; not "already that"
			err = errors.New("tasker: the file was not written")
		}
		return task.File{}, false, err
	}
	return written[0], true, err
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
	_, format, state := a.readFile(old)
	if state != task.FileHere && old.IsImage() {
		format = namedFormat(old.Name)
	}
	renamed := old
	if renamed.Name = attachment.SafeName(name, format); renamed.Name == "" {
		return false, fmt.Errorf("tasker: %q cannot be the name of a file", name)
	}
	if format == "" {
		renamed.Name = keepEnding(renamed.Name, old.Name)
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
// The data stays, so that an undo finds it.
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
	for _, f := range pick {
		// Its data may be here all the same, held by a later record of it.
		if when, ok := t.CleanedAt(f); ok {
			missing = append(missing, task.MissingFile{File: f, State: task.FileCleaned, Cleaned: when})
			continue
		}
		data, format, state := a.readFile(f)
		if state != task.FileHere {
			missing = append(missing, task.MissingFile{File: f, State: state})
			continue
		}
		name := attachment.SafeName(f.Name, format)
		if name == "" {
			name = unnamedFile(t, f.Number, format)
		}
		files = append(files, task.FileContent{File: f, Name: uniqueName(name, used), Data: data, Format: string(format)})
	}
	return files, missing, nil
}

// FileState is where a file stands. It lists the files held here at most once
// until Reload or RefreshFiles, as a view asks for it at every redraw; only for
// one that was not here they are listed again, now and then.
func (a *App) FileState(f task.File) task.FileState {
	switch {
	case a.cleanedUp(f):
		return task.FileCleaned
	}
	size, held := a.heldByNow(f.Hash)
	switch {
	case !held:
		return task.FileAway // also when it cannot be told: this state promises nothing
	case size > maxStored(f):
		return task.FileTooLarge
	}
	return task.FileHere
}

// cleanedUp reports whether the file was cleaned up on every task that has this
// very record.
func (a *App) cleanedUp(f task.File) bool {
	cleaned := false
	for _, t := range a.board.Tasks {
		if slices.Contains(t.Files, f) {
			if _, cleaned = t.CleanedAt(f); !cleaned {
				return false
			}
		}
	}
	return cleaned
}

// filesListed is how long the list of the files held here is trusted when one
// is not on it.
const filesListed = 5 * time.Second

// maxStored is the most bytes the file of a record is read with.
func maxStored(f task.File) int64 {
	if f.IsImage() {
		return picture.MaxStored
	}
	return attachment.MaxFile
}

// heldByNow is the size of a file, and whether it is held here. A sync in
// another process fetches one without moving the board, so for a file that is
// not on the list it is made again once it is old; most asks start no git.
func (a *App) heldByNow(hash string) (size int64, held bool) {
	_, held = a.heldFiles[hash]
	if now := a.now(); !held && (a.heldAt.IsZero() || now.Sub(a.heldAt) >= filesListed) {
		a.heldAt = now // after a failure too
		if held, err := a.repo.FileRefs(); err == nil {
			a.heldFiles = held
		}
	}
	size, held = a.heldFiles[hash]
	return size, held
}

// now is the time files are added at and listed by.
func (a *App) now() time.Time {
	if a.fileNow != nil {
		return a.fileNow()
	}
	return time.Now()
}

// RefreshFiles forgets which files are held here.
func (a *App) RefreshFiles() { a.heldFiles, a.heldAt = nil, time.Time{} }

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

// pastFiles is t with every file record it ever had. A new record takes a
// number none of them had, and a later time than those of its content.
func (a *App) pastFiles(t *task.Task) (*task.Task, error) {
	labels, err := a.repo.LabelsEver(t.ID, task.FilePrefix)
	if err != nil {
		return nil, err
	}
	past := *t
	past.Files = nil
	for _, l := range labels {
		if f, ok := task.ParseFile(l); ok {
			past.Files = append(past.Files, f)
		}
	}
	return &past, nil
}

// storeFile stores the data of a file and returns the record for it on the task
// that pastFiles gave.
func (a *App) storeFile(past *task.Task, p attachment.Prepared, number int, name string) (task.File, error) {
	// Without an author the label write would fail, and leave a ref that no
	// board names and so nothing deletes.
	if _, err := a.repo.Identity(); err != nil {
		return task.File{}, err
	}
	hash, err := a.repo.StoreFile(p.Data)
	if err != nil {
		return task.File{}, err
	}
	record := task.File{
		Number: number, Hash: hash, Bytes: len(p.Data), Format: string(p.Format), Width: p.Width, Height: p.Height,
		Added: past.NextAdded(hash, a.now()), Name: name,
	}
	if _, ok := task.ParseFile(record.Label()); !ok {
		return task.File{}, fmt.Errorf("tasker: %s: no file with this content can be added after %s",
			render.HeaderRef(past), record.Added.UTC().Format("2006-01-02"))
	}
	return record, nil
}

// labelFiles puts the records of files just stored on the task in place of
// the labels in remove, and reloads. It returns the records once they are on
// the task, whatever fails after that.
func (a *App) labelFiles(id string, records []task.File, remove []string) ([]task.File, error) {
	add := make([]string, len(records))
	for i, f := range records {
		add[i] = f.Label()
	}
	write := func() error { return a.repo.SetLabels(id, add, remove) }
	if a.fileLabelsHook != nil {
		plain := write
		write = func() error { return a.fileLabelsHook(plain) }
	}
	if err := write(); err != nil {
		// The refs of the files just stored stay: another ticket may use them.
		return nil, err
	}
	// A file attached before may have been cleaned up, and another process may
	// have deleted it before the label said it is in use again.
	var holdErr error
	for _, f := range records {
		if err := a.repo.HoldFile(f.Hash); err != nil && holdErr == nil {
			holdErr = fmt.Errorf("tasker: file %d is on the task, but its data may be lost: %w", f.Number, readBackCause{err})
		}
	}
	return records, errors.Join(holdErr, a.reloadAfterWrite())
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
			if f, ok := task.ParseFile(l); ok && slices.Contains(files, f) {
				labels = append(labels, l)
			}
		}
	}
	return labels
}

// filesHeld is the files held here, remembered until RefreshFiles.
func (a *App) filesHeld() (map[string]int64, error) {
	if a.heldFiles == nil {
		held, err := a.repo.FileRefs()
		if err != nil {
			return nil, err
		}
		a.heldFiles, a.heldAt = held, a.now()
	}
	return a.heldFiles, nil
}

// readFile is the data of a file, when state is task.FileHere, and its format
// when the record says it is an image and its content is one; else the format
// is "" and it is an ordinary file; an image is read up to picture.MaxStored,
// any other file up to attachment.MaxFile. The hash may come from someone
// else's board and name any file of this repository, so only a held file is
// read out.
func (a *App) readFile(f task.File) (data []byte, format picture.Format, state task.FileState) {
	held, err := a.filesHeld()
	if _, here := held[f.Hash]; err != nil || !here {
		return nil, "", task.FileAway
	}
	data, err = a.repo.ReadFileData(f.Hash, maxStored(f))
	if errors.Is(err, gitbug.ErrFileTooLarge) {
		return nil, "", task.FileTooLarge
	}
	if err != nil {
		return nil, "", task.FileAway
	}
	if sniffed, ok := picture.Sniff(data); ok && f.IsImage() {
		format = sniffed
	}
	return data, format, task.FileHere
}

// pickFiles is the files of the task with those numbers, each once, or a
// NoFileError for the first number it lacks.
func pickFiles(t *task.Task, numbers []int) ([]task.File, error) {
	var picked []task.File
	for i, n := range numbers {
		f, ok := t.FileNumbered(n)
		if !ok {
			return nil, &NoFileError{Ref: render.HeaderRef(t), Number: n}
		}
		if !slices.Contains(numbers[:i], n) {
			picked = append(picked, f)
		}
	}
	return picked, nil
}

// namedFormat is the format a stored name stands for, PNG when it tells none.
func namedFormat(name string) picture.Format {
	for _, f := range []picture.Format{picture.JPEG, picture.GIF} {
		if name != "" && attachment.SafeName(name, f) == name {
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
	if format == "" {
		name += ".bin"
	}
	return attachment.SafeName(name, format)
}

// keepEnding gives a name without an ending that of the old name.
func keepEnding(name, old string) string {
	if ending := attachment.Ending(old); attachment.Ending(name) == "" && ending != "" {
		return attachment.SafeName(name+ending, "")
	}
	return name
}

// uniqueName is name, or name with the first free number from 2 before its
// ending when used has it. Case does not count, as on Windows and macOS.
func uniqueName(name string, used map[string]bool) string {
	stem, ending := name, ""
	if dot := strings.LastIndexByte(name, '.'); dot >= 0 {
		stem, ending = name[:dot], name[dot:]
		// A compound ending stays whole: a-2.tar.gz, not a.tar-2.gz.
		if cut := len(stem) - len(".tar"); cut > 0 && strings.EqualFold(stem[cut:], ".tar") {
			stem, ending = stem[:cut], stem[cut:]+ending
		}
	}
	unique := name
	for n := 2; used[strings.ToLower(unique)]; n++ {
		unique = stem + "-" + strconv.Itoa(n) + ending
	}
	used[strings.ToLower(unique)] = true
	return unique
}
