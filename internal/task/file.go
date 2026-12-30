package task

import (
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// FilePrefix starts the label that names one file of a ticket. The file
// data is not in the label; it lives in a git ref beside the board.
const FilePrefix = "t:file:"

// maxFileField caps every number of a record, so counting up never overflows
// and a number fits a 32-bit int.
const maxFileField = 1_000_000_000

// MaxFileNumber is the highest number a file can have; a record with a
// higher one would not parse.
const MaxFileNumber = maxFileField

// FileKept is how long a file ref nobody names stays before it may be
// collected.
const FileKept = 14 * 24 * time.Hour

// File is one record of a ticket:
// t:file:<number>:<hash>:<bytes>:<added>:<kind>:<name>, where kind is
// <format>-<width>x<height> for an image and - for any other file.
type File struct {
	Number, Bytes, Width, Height int
	Format                       string // of an image, as in the record ("png"); "" for any other file
	Hash                         string
	Added                        time.Time
	Name                         string // as stored; picture.SafeName before any use as a file name
}

// FileState is where a file a ticket names stands.
type FileState int

const (
	FileHere FileState = iota
	FileAway
	FileRemoved
	// FileTooLarge is one that is here and takes more than an image may.
	FileTooLarge
)

// FileLife is what is known of a file ref.
type FileLife int

const (
	FileUnknown FileLife = iota
	FileLive
	// FileSpare is a file no ticket on the board names, in use less than
	// FileKept ago: an undo may want it back. It stays where it is, but is
	// not sent anywhere.
	FileSpare
	FileDead
)

// FileContent is a file with its bytes.
type FileContent struct {
	File File
	Name string // safe and unique in its list
	Data []byte
}

// MissingFile is a file a ticket names whose data could not be had.
type MissingFile struct {
	File  File
	State FileState
}

// Label is the record as stored on the ticket: no spaces, the name escaped.
func (f File) Label() string {
	name := strings.ReplaceAll(url.PathEscape(f.Name), ":", "%3A")
	kind := "-"
	if f.Format != "" {
		kind = f.Format + "-" + strconv.Itoa(f.Width) + "x" + strconv.Itoa(f.Height)
	}
	return FilePrefix + strconv.Itoa(f.Number) + ":" + f.Hash + ":" +
		strconv.Itoa(f.Bytes) + ":" + strconv.FormatInt(f.Added.Unix(), 10) + ":" + kind + ":" + name
}

// IsImage reports whether the record is of a picture, one with a format.
func (f File) IsImage() bool { return f.Format != "" }

// maxAdded is the latest added time a record may name.
const maxAdded = 1 << 40

// ParseFile reads a record. Labels come from other people's boards, so it
// refuses anything that is not exactly what Label writes.
func ParseFile(label string) (File, bool) {
	rest, ok := strings.CutPrefix(label, FilePrefix)
	if !ok {
		return File{}, false
	}
	parts := strings.SplitN(rest, ":", 6)
	if len(parts) != 6 {
		return File{}, false
	}
	number, ok1 := parseNumber(parts[0])
	bytes, ok2 := parseNumber(parts[2])
	added, ok3 := parseCount(parts[3])
	if !ok1 || !ok2 || !ok3 || number == 0 || added > maxAdded || !isFileHash(parts[1]) {
		return File{}, false
	}
	format, width, height, ok := parseKind(parts[4])
	if !ok {
		return File{}, false
	}
	name, err := url.PathUnescape(parts[5])
	if err != nil {
		return File{}, false
	}
	return File{
		Number: number, Hash: parts[1], Bytes: bytes, Format: format, Width: width, Height: height,
		Added: time.Unix(int64(added), 0), Name: name,
	}, true
}

// parseKind reads <format>-<width>x<height>, or - for a file that is no image.
func parseKind(s string) (format string, width, height int, ok bool) {
	if s == "-" {
		return "", 0, 0, true
	}
	format, size, found := strings.Cut(s, "-")
	if !found || !isFormat(format) {
		return "", 0, 0, false
	}
	w, h, found := strings.Cut(size, "x")
	if !found {
		return "", 0, 0, false
	}
	width, ok1 := parseNumber(w)
	height, ok2 := parseNumber(h)
	return format, width, height, ok1 && ok2
}

// isFormat accepts 1 to 10 of a-z and 0-9: a newer tasker may store a format
// this one does not know.
func isFormat(s string) bool {
	if len(s) < 1 || len(s) > 10 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'z') {
			return false
		}
	}
	return true
}

// parseCount reads plain decimal digits (no sign, no space).
func parseCount(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

// parseNumber is parseCount held to maxFileField.
func parseNumber(s string) (int, bool) {
	n, ok := parseCount(s)
	return n, ok && n <= maxFileField
}

// isFileHash accepts a blob hash of either git hash size, in lower case.
func isFileHash(s string) bool {
	if len(s) != 40 && len(s) != 64 {
		return false
	}
	for _, r := range s {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// FileNumbered is the file of the ticket with number n.
func (t *Task) FileNumbered(n int) (File, bool) {
	for _, im := range t.Files {
		if im.Number == n {
			return im, true
		}
	}
	return File{}, false
}

// fileBefore is the order that decides who keeps a number: added first,
// then the lower hash, then the label, so the result never depends on the
// order the labels came in.
func fileBefore(a, b File) bool {
	if !a.Added.Equal(b.Added) {
		return a.Added.Before(b.Added)
	}
	if a.Hash != b.Hash {
		return a.Hash < b.Hash
	}
	return a.Label() < b.Label()
}

// resolveFileDuplicates gives every number a ticket holds twice to one
// file only; each loser gets the number above the highest the ticket holds.
// One repair per ticket removes the old labels and adds the new ones. raw is
// the ticket's labels as stored, so the exact label that lost is removed.
func resolveFileDuplicates(b *Board, id string, raw []string) {
	t := b.Tasks[id]
	byNumber := map[int][]File{}
	highest := 0
	for _, im := range t.Files {
		byNumber[im.Number] = append(byNumber[im.Number], im)
		highest = max(highest, im.Number)
	}
	var losers []File
	for _, group := range byNumber {
		if len(group) < 2 {
			continue
		}
		sort.Slice(group, func(i, j int) bool { return fileBefore(group[i], group[j]) })
		losers = append(losers, group[1:]...)
	}
	if len(losers) == 0 {
		return
	}
	sort.Slice(losers, func(i, j int) bool {
		if losers[i].Number != losers[j].Number {
			return losers[i].Number < losers[j].Number
		}
		return fileBefore(losers[i], losers[j])
	})

	if highest+len(losers) > maxFileField {
		return // the new numbers would not parse; leave the clash as it is
	}
	r := Repair{TaskID: id}
	var moved []string
	for _, old := range losers {
		highest++
		fresh := old
		fresh.Number = highest
		r.Remove = append(r.Remove, storedLabel(raw, old))
		r.Add = append(r.Add, fresh.Label())
		moved = append(moved, "#"+strconv.Itoa(old.Number)+" to #"+strconv.Itoa(highest))
		for i, im := range t.Files {
			if im == old {
				t.Files[i] = fresh
				break
			}
		}
	}
	r.Message = "task " + id + ": file number held twice, renumbered " + strings.Join(moved, ", ")
	b.Repairs = append(b.Repairs, r)
	sortFiles(t.Files)
}

// storedLabel is the label in raw that reads as im, or im's own label.
func storedLabel(raw []string, im File) string {
	for _, l := range raw {
		if got, ok := ParseFile(l); ok && got == im {
			return l
		}
	}
	return im.Label()
}

func sortFiles(ims []File) {
	sort.SliceStable(ims, func(i, j int) bool { return ims[i].Number < ims[j].Number })
}
