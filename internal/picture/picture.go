// Package picture recognises images and makes screenshots small enough to keep
// in git.
package picture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/gif" // registered for image.DecodeConfig
	_ "image/jpeg"
	_ "image/png"
	"iter"
)

// Format is an image format that can be attached.
type Format string

const (
	PNG  Format = "png"
	JPEG Format = "jpeg"
	GIF  Format = "gif"
)

// Ending is the file name ending of the format, with its dot.
func (f Format) Ending() string {
	switch f {
	case PNG:
		return ".png"
	case JPEG:
		return ".jpg"
	case GIF:
		return ".gif"
	}
	return ""
}

// MIME is the media type of the format.
func (f Format) MIME() string { return "image/" + string(f) }

const (
	// MaxStored is the most bytes an image may take in git.
	MaxStored = 1 << 20
	// MaxPixels keeps a small file from unpacking into gigabytes.
	MaxPixels = 50_000_000
	// maxScans is the most passes over the pixels a JPEG may ask for. A pass can
	// take a few bytes and still walk the whole image; progressive photos have
	// about 10.
	maxScans = 32
)

// ErrUnknownFormat is returned for data that is not an image of an accepted
// format.
var ErrUnknownFormat = errors.New("tasker: not an image that can be attached; use PNG, JPEG or GIF")

// Sniff tells the format by content, since a name can say anything.
func Sniff(data []byte) (Format, bool) {
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return PNG, true
	case bytes.HasPrefix(data, []byte("\xff\xd8\xff")):
		return JPEG, true
	case bytes.HasPrefix(data, []byte("GIF87a")), bytes.HasPrefix(data, []byte("GIF89a")):
		return GIF, true
	}
	return "", false
}

// Prepared is an image ready to store.
type Prepared struct {
	Data          []byte
	Format        Format
	Width, Height int
}

// ErrNotShown marks the errors of Prepare that make the file an ordinary one:
// it cannot be decoded, has too many pixels or too many scans. An image that is
// too large once shrunk is not one of them.
var ErrNotShown = errors.New("tasker: the image cannot be shown")

// notShown is an error with its own text that is also ErrNotShown.
type notShown struct{ error }

func (notShown) Is(target error) bool { return target == ErrNotShown }

func (e notShown) Unwrap() error { return e.error }

// Prepare checks an image and shrinks it, unless original is set or the given
// file is the smaller one.
func Prepare(data []byte, original bool) (Prepared, error) {
	format, ok := Sniff(data)
	if !ok {
		return Prepared{}, ErrUnknownFormat
	}
	// The header alone gives the size, so a huge image is never unpacked.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Prepared{}, unreadable(err)
	}
	if cfg.Width < 1 || cfg.Height < 1 {
		return Prepared{}, notShown{fmt.Errorf("tasker: the image is %dx%d; it has no pixels", cfg.Width, cfg.Height)}
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return Prepared{}, notShown{fmt.Errorf("tasker: the image is %dx%d; the limit is %d megapixels",
			cfg.Width, cfg.Height, MaxPixels/1_000_000)}
	}

	if !original && shrinkable(data, format) {
		if n := scans(data, format); n > maxScans {
			return Prepared{}, notShown{fmt.Errorf("tasker: the JPEG has %d scans; the limit is %d", n, maxScans)}
		}
		small, err := shrink(data)
		if err != nil {
			return Prepared{}, unreadable(err)
		}
		if len(small) < len(data) {
			data, format = small, PNG
		}
	}
	if len(data) > MaxStored {
		return Prepared{}, fmt.Errorf("tasker: the image takes %s; the limit is 1 MB", Size(len(data)))
	}
	return Prepared{
		Data:   data,
		Format: format,
		Width:  cfg.Width,
		Height: cfg.Height,
	}, nil
}

// unreadable is for a file that Go cannot decode, which need not be damaged.
func unreadable(err error) error {
	return notShown{fmt.Errorf("tasker: the image cannot be read: %w", err)}
}

// shrinkable is false for a GIF, which has at most 256 colours already and may
// be animated, for an animated PNG, and for an image that would lose its
// rotation with its EXIF data.
func shrinkable(data []byte, format Format) bool {
	switch format {
	case PNG:
		return !animatedPNG(data) && !rotatedPNG(data)
	case JPEG:
		return !rotated(data)
	}
	return false
}

// chunks yields the type and the content of each chunk of a PNG, up to the
// first that is cut off.
func chunks(data []byte) iter.Seq2[string, []byte] {
	const signature, before, after = 8, 8, 4 // a length and a type, and a checksum
	return func(yield func(string, []byte) bool) {
		for rest := data[min(signature, len(data)):]; len(rest) >= before+after; {
			size := uint64(binary.BigEndian.Uint32(rest))
			if size+before+after > uint64(len(rest)) {
				// Cut off, yet its type counts.
				yield(string(rest[4:before]), nil)
				return
			}
			if !yield(string(rest[4:before]), rest[before:before+size]) {
				return
			}
			rest = rest[before+size+after:]
		}
	}
}

// animatedPNG looks for the chunk that announces an animation; it has to come
// before the pixels.
func animatedPNG(data []byte) bool {
	for kind := range chunks(data) {
		if kind == "acTL" || kind == "IDAT" {
			return kind == "acTL"
		}
	}
	return false
}

// rotatedPNG reports whether a PNG asks its viewer to turn or mirror it. Its
// EXIF chunk may come before the pixels or after them.
func rotatedPNG(data []byte) bool {
	for kind, content := range chunks(data) {
		if kind == "eXIf" {
			return orientation(content) > 1
		}
	}
	return false
}

// JPEG markers.
const (
	restart0    = 0xd0
	restart7    = 0xd7
	endOfImage  = 0xd9
	startOfScan = 0xda
	app1        = 0xe1
)

// segments yields the marker and the content of each segment of a JPEG. It
// steps the way image/jpeg does: what follows the header of a scan is skipped
// up to the next marker, so no scan that would be decoded is missed, and
// lookalikes inside a segment or behind the end do not count.
func segments(data []byte) iter.Seq2[byte, []byte] {
	return func(yield func(byte, []byte) bool) {
		for i := 2; i+1 < len(data); {
			marker := data[i+1]
			switch {
			case data[i] != 0xff, marker == 0xff: // pixels, or padding
				i++
				continue
			case marker == 0, restart0 <= marker && marker <= restart7:
				i += 2
				continue
			case marker == endOfImage || i+4 > len(data):
				return
			}
			size := int(binary.BigEndian.Uint16(data[i+2:]))
			end := i + 2 + size
			if size < 2 || end > len(data) || !yield(marker, data[i+4:end]) {
				return
			}
			i = end
		}
	}
}

func scans(data []byte, format Format) int {
	n := 0
	if format == JPEG {
		for marker := range segments(data) {
			if marker == startOfScan {
				n++
			}
		}
	}
	return n
}

// rotated reports whether a JPEG asks its viewer to turn or mirror it.
func rotated(data []byte) bool {
	for marker, content := range segments(data) {
		if marker == startOfScan {
			return false
		}
		if exif, ok := bytes.CutPrefix(content, []byte("Exif\x00\x00")); ok && marker == app1 {
			return orientation(exif) > 1
		}
	}
	return false
}

// orientation reads the orientation from the first directory of an EXIF block,
// 0 when there is none.
func orientation(exif []byte) uint16 {
	const tag = 0x0112
	if len(exif) < 8 {
		return 0
	}
	var order binary.ByteOrder = binary.BigEndian
	if exif[0] == 'I' {
		order = binary.LittleEndian
	}
	start := uint64(order.Uint32(exif[4:]))
	if start+2 > uint64(len(exif)) {
		return 0
	}
	entries := exif[start+2:]
	for range order.Uint16(exif[start:]) {
		if len(entries) < 12 {
			return 0
		}
		if order.Uint16(entries) == tag {
			return order.Uint16(entries[8:])
		}
		entries = entries[12:]
	}
	return 0
}

// Size writes a number of bytes for people. It rounds up, so that an image just
// over the limit does not read as being at it.
func Size(bytes int) string {
	const kb, mb = 1 << 10, 1 << 20
	if n := max(1, (bytes+kb-1)/kb); n < kb {
		return fmt.Sprintf("%d KB", n)
	}
	tenths := (bytes*10 + mb - 1) / mb
	return fmt.Sprintf("%d.%d MB", tenths/10, tenths%10)
}

// SizeMB writes a number of bytes in megabytes with one decimal, rounded up
// as Size does, for sums that are read side by side.
func SizeMB(bytes int64) string {
	const mb = 1 << 20
	tenths := (max(bytes, 0)*10 + mb - 1) / mb
	return fmt.Sprintf("%d.%d MB", tenths/10, tenths%10)
}
