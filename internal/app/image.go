// This file is the images of a ticket. A ticket names an image in a label; the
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

// imageNow is the time images age by. Tests swap it.
var imageNow = time.Now

// NoImageError reports an image number the task does not have.
type NoImageError struct {
	Ref    string
	Number int
}

func (e *NoImageError) Error() string {
	return fmt.Sprintf("tasker: %s has no image %d", e.Ref, e.Number)
}

// AttachImages puts images on a task, in one write, and returns their records.
// Each gets a number the task never used before. An error with records means
// that the images are on the task and something after that failed.
func (a *App) AttachImages(ref string, imgs []picture.Prepared) ([]task.Image, error) {
	t, err := a.imageTask(ref)
	if err != nil || len(imgs) == 0 {
		return nil, err
	}
	last, err := a.lastImageNumber(t.ID)
	if err != nil {
		return nil, err
	}
	if last > task.MaxImageNumber-len(imgs) {
		return nil, fmt.Errorf("tasker: %s has no image numbers left", render.HeaderRef(t))
	}
	records := make([]task.Image, len(imgs))
	for i, img := range imgs {
		if records[i], err = a.storeImage(img, last+1+i, img.Name); err != nil {
			return nil, err
		}
	}
	return a.labelImages(t.ID, records, nil)
}

// ReplaceImage puts an image in place of the one with that number. It keeps the
// name too, unless img has one. A record with an error is as in AttachImages.
func (a *App) ReplaceImage(ref string, number int, img picture.Prepared) (task.Image, error) {
	t, err := a.imageTask(ref)
	if err != nil {
		return task.Image{}, err
	}
	old, err := pickImages(t, []int{number})
	if err != nil {
		return task.Image{}, err
	}
	name := img.Name
	if name == "" {
		name = picture.SafeName(old[0].Name, img.Format)
	}
	record, err := a.storeImage(img, number, name)
	if err != nil {
		return task.Image{}, err
	}
	written, err := a.labelImages(t.ID, []task.Image{record}, a.storedImageLabels(t.ID, old))
	if len(written) == 0 {
		return task.Image{}, err
	}
	return written[0], err
}

// RenameImage names an image and reports whether that changed its name.
func (a *App) RenameImage(ref string, number int, name string) (changed bool, err error) {
	t, err := a.imageTask(ref)
	if err != nil {
		return false, err
	}
	picked, err := pickImages(t, []int{number})
	if err != nil {
		return false, err
	}
	old := picked[0]
	_, format, state := a.readImage(old.Hash)
	if state != task.ImageHere {
		format = namedFormat(old.Name)
	}
	renamed := old
	if renamed.Name = picture.SafeName(name, format); renamed.Name == "" {
		return false, fmt.Errorf("tasker: %q cannot be the name of an image", name)
	}
	if renamed.Name == old.Name {
		return false, nil
	}
	if err := a.repo.SetLabels(t.ID, []string{renamed.Label()}, a.storedImageLabels(t.ID, picked)); err != nil {
		return false, err
	}
	return true, a.reloadAfterWrite()
}

// RemoveImages takes images off a task, all or none, and returns their records.
// The data stays for task.ImageKept, so that an undo finds it.
func (a *App) RemoveImages(ref string, numbers []int) ([]task.Image, error) {
	t, err := a.imageTask(ref)
	if err != nil || len(numbers) == 0 {
		return nil, err
	}
	picked, err := pickImages(t, numbers)
	if err != nil {
		return nil, err
	}
	if err := a.repo.SetLabels(t.ID, nil, a.storedImageLabels(t.ID, picked)); err != nil {
		return nil, err
	}
	return picked, a.reloadAfterWrite()
}

// ImageFiles is the data and file name of the images given, all without
// numbers, and those that are not here.
func (a *App) ImageFiles(ref string, numbers []int) ([]task.ImageFile, []task.MissingImage, error) {
	t, err := a.board.Resolve(ref)
	if err != nil {
		return nil, nil, err
	}
	images := t.Images
	if len(numbers) > 0 {
		if images, err = pickImages(t, numbers); err != nil {
			return nil, nil, err
		}
	}
	a.RefreshImages() // a sync elsewhere may have fetched or deleted some
	if _, err := a.imagesHeld(); err != nil {
		return nil, nil, err
	}
	var files []task.ImageFile
	var missing []task.MissingImage
	used := map[string]bool{}
	for _, im := range images {
		data, format, state := a.readImage(im.Hash)
		if state != task.ImageHere {
			if state == task.ImageAway && a.ImageState(im) == task.ImageRemoved {
				state = task.ImageRemoved
			}
			missing = append(missing, task.MissingImage{Image: im, State: state})
			continue
		}
		name := picture.SafeName(im.Name, format)
		if name == "" {
			name = unnamedFile(t, im.Number, format)
		}
		files = append(files, task.ImageFile{Image: im, Name: uniqueName(name, used), Data: data})
	}
	return files, missing, nil
}

// ImageState is where an image stands. The answer is remembered until Reload or
// RefreshImages, as a view asks for it at every redraw; only one that was not
// here is looked for again, now and then. Looking for an image
// that is not here reads the whole board, so the task's others are looked for
// along with it.
func (a *App) ImageState(img task.Image) task.ImageState {
	if state, ok := a.imageStates[img.Hash]; ok {
		if state == task.ImageHere || !a.arrived(img.Hash) {
			return state
		}
		a.imageStates[img.Hash] = task.ImageHere
		return task.ImageHere
	}
	if a.imageStates == nil {
		a.imageStates = map[string]task.ImageState{}
	}
	held, err := a.imagesHeld()
	if err == nil && held[img.Hash] {
		a.imageStates[img.Hash] = task.ImageHere
		return task.ImageHere
	}
	// Away also when it cannot be told: this state promises nothing.
	hashes := []string{img.Hash}
	a.imageStates[img.Hash] = task.ImageAway
	if err != nil {
		return task.ImageAway
	}
	for _, im := range a.imagesBeside(img) {
		if _, told := a.imageStates[im.Hash]; !told && !held[im.Hash] {
			hashes = append(hashes, im.Hash)
			a.imageStates[im.Hash] = task.ImageAway
		}
	}
	if lives, err := a.repo.ImageLivesToShow(hashes, imageNow()); err == nil {
		for _, h := range hashes {
			if lives[h] == task.ImageDead {
				a.imageStates[h] = task.ImageRemoved
			}
		}
	}
	return a.imageStates[img.Hash]
}

// imagesListed is how long the list of the images held here is trusted when one
// is not on it.
const imagesListed = 5 * time.Second

// arrived reports whether an image that was not here is by now: a sync in
// another process fetches one without moving the board. It lists the images
// again once the list is old, so most asks start no git.
func (a *App) arrived(hash string) bool {
	if now := imageNow(); now.Sub(a.heldAt) >= imagesListed {
		a.heldAt = now // after a failure too
		if held, err := a.repo.ImageRefs(); err == nil {
			a.heldImages = held
		}
	}
	return a.heldImages[hash]
}

// imagesBeside is the images of the task that has img, none when no task does.
func (a *App) imagesBeside(img task.Image) []task.Image {
	for _, t := range a.board.Tasks {
		if slices.Contains(t.Images, img) {
			return t.Images
		}
	}
	return nil
}

// RefreshImages forgets what ImageState remembers.
func (a *App) RefreshImages() { a.heldImages, a.imageStates = nil, nil }

// imageTask is the task whose images are about to change, on a healed board as
// it is now: another process may have taken an image off since it was loaded.
func (a *App) imageTask(ref string) (*task.Task, error) {
	if err := a.reloadIfMoved(); err != nil {
		return nil, err
	}
	if _, err := a.Heal(); err != nil {
		return nil, err
	}
	return a.board.Resolve(ref)
}

// lastImageNumber is the highest number an image of the task ever had, 0 for
// none.
func (a *App) lastImageNumber(id string) (int, error) {
	labels, err := a.repo.LabelsEver(id, task.ImagePrefix)
	if err != nil {
		return 0, err
	}
	last := 0
	for _, l := range labels {
		if im, ok := task.ParseImage(l); ok {
			last = max(last, im.Number)
		}
	}
	return last, nil
}

// storeImage stores the data of an image and returns the record for it.
func (a *App) storeImage(img picture.Prepared, number int, name string) (task.Image, error) {
	// Without an author the label write would fail, and leave a ref that no
	// board names and so nothing deletes.
	if _, err := a.repo.Identity(); err != nil {
		return task.Image{}, err
	}
	hash, err := a.repo.StoreImage(img.Data)
	if err != nil {
		return task.Image{}, err
	}
	return task.Image{
		Number: number, Hash: hash, Width: img.Width, Height: img.Height, Bytes: len(img.Data),
		Added: time.Unix(time.Now().Unix(), 0), Name: name,
	}, nil
}

// labelImages puts the records of images just stored on the task in place of
// the labels in remove, and reloads. It returns the records once they are on
// the task, whatever fails after that.
func (a *App) labelImages(id string, records []task.Image, remove []string) ([]task.Image, error) {
	add := make([]string, len(records))
	for i, im := range records {
		add[i] = im.Label()
	}
	write := func() error { return a.repo.SetLabels(id, add, remove) }
	if a.imageLabelsHook != nil {
		plain := write
		write = func() error { return a.imageLabelsHook(plain) }
	}
	if err := write(); err != nil {
		// The refs of the images just stored stay. No board commit ever named
		// them, and a cleanup keeps such images until one has.
		return nil, err
	}
	// A picture attached before may have been due for deletion, and another
	// process may have deleted it before the label said it is in use again.
	var holdErr error
	for _, im := range records {
		if err := a.repo.HoldImage(im.Hash); err != nil && holdErr == nil {
			holdErr = fmt.Errorf("tasker: image %d is on the task, but its data may be lost: %w", im.Number, readBackCause{err})
		}
	}
	a.dropDeadImages()
	return records, errors.Join(holdErr, a.reloadAfterWrite())
}

// dropDeadImages deletes the images no longer in use. With a remote a sync does
// it. A failure is ignored: the next attach tries again.
func (a *App) dropDeadImages() {
	if remote, err := a.repo.HasRemote(); err != nil || remote {
		return
	}
	held, err := a.repo.ImageRefs()
	if err != nil {
		return
	}
	hashes := make([]string, 0, len(held))
	for h := range held {
		hashes = append(hashes, h)
	}
	// Nothing goes between the answer and the deletion: a task may start to use
	// an image again at any time.
	lives, err := a.repo.ImageLives(hashes, imageNow())
	if err != nil {
		return
	}
	_ = a.repo.DropImages(slices.DeleteFunc(hashes, func(h string) bool { return lives[h] != task.ImageDead }))
}

// storedImageLabels is the labels of a task that hold the images, as they are
// stored: another program may spell a record otherwise than Image.Label.
func (a *App) storedImageLabels(id string, images []task.Image) []string {
	var labels []string
	for _, s := range a.snaps {
		if s.ID != id {
			continue
		}
		for _, l := range s.Labels {
			if im, ok := task.ParseImage(l); ok && slices.Contains(images, im) {
				labels = append(labels, l)
			}
		}
	}
	return labels
}

// imagesHeld is the images held here, remembered until RefreshImages.
func (a *App) imagesHeld() (map[string]bool, error) {
	if a.heldImages == nil {
		held, err := a.repo.ImageRefs()
		if err != nil {
			return nil, err
		}
		a.heldImages, a.heldAt = held, imageNow()
	}
	return a.heldImages, nil
}

// readImage is the data of an image and its format by content, when state is
// task.ImageHere. The hash may come from someone else's board and name any file
// of this repository, so only a held image that is a picture is read out;
// anything else is away, or too large.
func (a *App) readImage(hash string) (data []byte, format picture.Format, state task.ImageState) {
	held, err := a.imagesHeld()
	if err != nil || !held[hash] {
		return nil, "", task.ImageAway
	}
	data, err = a.repo.ReadImageData(hash)
	if errors.Is(err, gitbug.ErrImageTooLarge) {
		return nil, "", task.ImageTooLarge
	}
	format, ok := picture.Sniff(data)
	if err != nil || !ok {
		return nil, "", task.ImageAway
	}
	return data, format, task.ImageHere
}

// pickImages is the images of the task with those numbers, each once, or a
// NoImageError for the first number it lacks.
func pickImages(t *task.Task, numbers []int) ([]task.Image, error) {
	var picked []task.Image
	for i, n := range numbers {
		im, ok := t.ImageNumbered(n)
		if !ok {
			return nil, &NoImageError{Ref: render.HeaderRef(t), Number: n}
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

// unnamedFile is the file name of an image without a name. The alias is a label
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
