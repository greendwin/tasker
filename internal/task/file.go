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
	// FileCleaned is one that was cleaned up, whether or not its data is here.
	FileCleaned
	// FileTooLarge is one that is here and takes more than its record allows:
	// 1 MB for an image, 5 MB for any other file.
	FileTooLarge
)

// FileContent is a file with its bytes.
type FileContent struct {
	File File
	Name string // safe and unique in its list
	Data []byte
	// Format is that of the content, only when the record says image and the
	// content is one; else "", and the file is not shown or opened as a picture.
	Format string
}

// IsImage reports whether the file may be shown or opened as a picture.
func (f FileContent) IsImage() bool { return f.Format != "" }

// MissingFile is a file a ticket names whose data could not be had.
type MissingFile struct {
	File    File
	State   FileState
	Cleaned time.Time // when, for FileCleaned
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

// maxTime is the latest Unix time a record or a mark may name.
const maxTime int64 = 1 << 40

// ParseFile reads a record. Labels come from other people's boards, so it
// refuses a label whose fields do not read as what Label writes, but it takes
// any escaping of the name that decodes, not only Label's own: storedLabel
// finds the label as stored by what it reads as.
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
	added, ok3 := parseTime(parts[3])
	if !ok1 || !ok2 || !ok3 || number == 0 || !isFileHash(parts[1]) {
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
		Added: added, Name: name,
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
func parseCount(s string) (int64, bool) {
	if s == "" {
		return 0, false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	return n, err == nil
}

// parseNumber is parseCount held to maxFileField.
func parseNumber(s string) (int, bool) {
	n, ok := parseCount(s)
	if !ok || n > maxFileField {
		return 0, false
	}
	return int(n), true
}

// parseTime is parseCount as a Unix time, held to maxTime.
func parseTime(s string) (time.Time, bool) {
	n, ok := parseCount(s)
	if !ok || n > maxTime {
		return time.Time{}, false
	}
	return time.Unix(n, 0), true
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
	for _, f := range t.Files {
		if f.Number == n {
			return f, true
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
	for _, f := range t.Files {
		byNumber[f.Number] = append(byNumber[f.Number], f)
		highest = max(highest, f.Number)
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
		for i, f := range t.Files {
			if f == old {
				t.Files[i] = fresh
				break
			}
		}
	}
	r.Message = "task " + id + ": file number held twice, renumbered " + strings.Join(moved, ", ")
	b.Repairs = append(b.Repairs, r)
	sortFiles(t.Files)
}

// storedLabel is the label in raw that reads as f, or f's own label.
func storedLabel(raw []string, f File) string {
	for _, l := range raw {
		if got, ok := ParseFile(l); ok && got == f {
			return l
		}
	}
	return f.Label()
}

func sortFiles(files []File) {
	sort.SliceStable(files, func(i, j int) bool { return files[i].Number < files[j].Number })
}
