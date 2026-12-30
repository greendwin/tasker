package task

import (
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ImagePrefix starts the label that names one image of a ticket. The image
// data is not in the label; it lives in a git ref beside the board.
const ImagePrefix = "t:img:"

// maxImageField caps every number of a record, so counting up never overflows
// and a number fits a 32-bit int.
const maxImageField = 1_000_000_000

// MaxImageNumber is the highest number an image can have; a record with a
// higher one would not parse.
const MaxImageNumber = maxImageField

// ImageKept is how long an image ref nobody names stays before it may be
// collected.
const ImageKept = 14 * 24 * time.Hour

// Image is one record of a ticket: t:img:<number>:<hash>:<w>x<h>:<bytes>:<added>:<name>.
type Image struct {
	Number, Width, Height, Bytes int
	Hash                         string
	Added                        time.Time
	Name                         string // as stored; picture.SafeName before any use as a file name
}

// ImageState is where an image a ticket names stands.
type ImageState int

const (
	ImageHere ImageState = iota
	ImageAway
	ImageRemoved
	// ImageTooLarge is one that is here and takes more than an image may.
	ImageTooLarge
)

// ImageLife is what is known of an image ref.
type ImageLife int

const (
	ImageUnknown ImageLife = iota
	ImageLive
	// ImageSpare is an image no ticket on the board names, in use less than
	// ImageKept ago: an undo may want it back. It stays where it is, but is
	// not sent anywhere.
	ImageSpare
	ImageDead
)

// ImageFile is an image with its bytes.
type ImageFile struct {
	Image Image
	Name  string // safe and unique in its list
	Data  []byte
}

// MissingImage is an image a ticket names whose data could not be had.
type MissingImage struct {
	Image Image
	State ImageState
}

// Label is the record as stored on the ticket: no spaces, the name escaped.
func (i Image) Label() string {
	name := strings.ReplaceAll(url.PathEscape(i.Name), ":", "%3A")
	return ImagePrefix + strconv.Itoa(i.Number) + ":" + i.Hash + ":" +
		strconv.Itoa(i.Width) + "x" + strconv.Itoa(i.Height) + ":" +
		strconv.Itoa(i.Bytes) + ":" + strconv.FormatInt(i.Added.Unix(), 10) + ":" + name
}

// ParseImage reads a record. Labels come from other people's boards, so it
// refuses anything that is not exactly what Label writes.
func ParseImage(label string) (Image, bool) {
	rest, ok := strings.CutPrefix(label, ImagePrefix)
	if !ok {
		return Image{}, false
	}
	parts := strings.SplitN(rest, ":", 6)
	if len(parts) != 6 {
		return Image{}, false
	}
	number, ok1 := parseNumber(parts[0])
	size := strings.Split(parts[2], "x")
	if len(size) != 2 {
		return Image{}, false
	}
	width, ok2 := parseNumber(size[0])
	height, ok3 := parseNumber(size[1])
	bytes, ok4 := parseNumber(parts[3])
	added, ok5 := parseCount(parts[4])
	if !ok1 || !ok2 || !ok3 || !ok4 || !ok5 || number == 0 || !isImageHash(parts[1]) {
		return Image{}, false
	}
	name, err := url.PathUnescape(parts[5])
	if err != nil {
		return Image{}, false
	}
	return Image{
		Number: number, Hash: parts[1], Width: width, Height: height, Bytes: bytes,
		Added: time.Unix(int64(added), 0), Name: name,
	}, true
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

// parseNumber is parseCount held to maxImageField.
func parseNumber(s string) (int, bool) {
	n, ok := parseCount(s)
	return n, ok && n <= maxImageField
}

// isImageHash accepts a blob hash of either git hash size, in lower case.
func isImageHash(s string) bool {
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

// ImageNumbered is the image of the ticket with number n.
func (t *Task) ImageNumbered(n int) (Image, bool) {
	for _, im := range t.Images {
		if im.Number == n {
			return im, true
		}
	}
	return Image{}, false
}

// imageBefore is the order that decides who keeps a number: added first,
// then the lower hash, then the label, so the result never depends on the
// order the labels came in.
func imageBefore(a, b Image) bool {
	if !a.Added.Equal(b.Added) {
		return a.Added.Before(b.Added)
	}
	if a.Hash != b.Hash {
		return a.Hash < b.Hash
	}
	return a.Label() < b.Label()
}

// resolveImageDuplicates gives every number a ticket holds twice to one
// image only; each loser gets the number above the highest the ticket holds.
// One repair per ticket removes the old labels and adds the new ones. raw is
// the ticket's labels as stored, so the exact label that lost is removed.
func resolveImageDuplicates(b *Board, id string, raw []string) {
	t := b.Tasks[id]
	byNumber := map[int][]Image{}
	highest := 0
	for _, im := range t.Images {
		byNumber[im.Number] = append(byNumber[im.Number], im)
		highest = max(highest, im.Number)
	}
	var losers []Image
	for _, group := range byNumber {
		if len(group) < 2 {
			continue
		}
		sort.Slice(group, func(i, j int) bool { return imageBefore(group[i], group[j]) })
		losers = append(losers, group[1:]...)
	}
	if len(losers) == 0 {
		return
	}
	sort.Slice(losers, func(i, j int) bool {
		if losers[i].Number != losers[j].Number {
			return losers[i].Number < losers[j].Number
		}
		return imageBefore(losers[i], losers[j])
	})

	if highest+len(losers) > maxImageField {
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
		for i, im := range t.Images {
			if im == old {
				t.Images[i] = fresh
				break
			}
		}
	}
	r.Message = "task " + id + ": image number held twice, renumbered " + strings.Join(moved, ", ")
	b.Repairs = append(b.Repairs, r)
	sortImages(t.Images)
}

// storedLabel is the label in raw that reads as im, or im's own label.
func storedLabel(raw []string, im Image) string {
	for _, l := range raw {
		if got, ok := ParseImage(l); ok && got == im {
			return l
		}
	}
	return im.Label()
}

func sortImages(ims []Image) {
	sort.SliceStable(ims, func(i, j int) bool { return ims[i].Number < ims[j].Number })
}
