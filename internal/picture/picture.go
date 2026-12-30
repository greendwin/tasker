// Package picture recognises images, makes screenshots small enough to keep in
// git, and makes their names safe to use as file names.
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
	Name          string // safe, with the format's ending; "" for none
}

// Prepare checks an image and shrinks it, unless original is set or the given
// file is the smaller one. An empty name stays empty.
func Prepare(data []byte, name string, original bool) (Prepared, error) {
	format, ok := Sniff(data)
	if !ok {
		return Prepared{}, ErrUnknownFormat
	}
	// The header alone gives the size, so a huge image is never unpacked.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return Prepared{}, damaged(err)
	}
	if int64(cfg.Width)*int64(cfg.Height) > MaxPixels {
		return Prepared{}, fmt.Errorf("tasker: the image is %dx%d; the limit is %d megapixels",
			cfg.Width, cfg.Height, MaxPixels/1_000_000)
	}

	if !original && shrinkable(data, format) {
		small, err := shrink(data)
		if err != nil {
			return Prepared{}, damaged(err)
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
		Name:   SafeName(name, format),
	}, nil
}

func damaged(err error) error {
	return fmt.Errorf("tasker: the image is damaged: %w", err)
}

// shrinkable is false for a GIF, which has at most 256 colours already and may
// be animated, and for a photo that would lose its rotation with its EXIF data.
func shrinkable(data []byte, format Format) bool {
	return format == PNG || format == JPEG && !rotated(data)
}

// rotated reports whether a JPEG asks its viewer to turn or mirror it.
func rotated(data []byte) bool {
	const (
		app1        = 0xe1
		startOfScan = 0xda
	)
	for rest := data[min(2, len(data)):]; len(rest) >= 4 && rest[0] == 0xff; {
		if rest[1] == 0xff { // padding before a marker
			rest = rest[1:]
			continue
		}
		size := 2 + int(binary.BigEndian.Uint16(rest[2:]))
		if rest[1] == startOfScan || size > len(rest) {
			return false
		}
		if exif, ok := bytes.CutPrefix(rest[4:max(size, 4)], []byte("Exif\x00\x00")); ok && rest[1] == app1 {
			return orientation(exif) > 1
		}
		rest = rest[size:]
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
