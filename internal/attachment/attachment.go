// Package attachment prepares a file to be stored on a ticket: any regular
// file, kept as given, except a picture, which picture shrinks.
package attachment

import (
	"errors"
	"fmt"

	"github.com/greendwin/tasker/internal/picture"
)

// MaxFile is the most bytes a file that is not an image may take in git.
const MaxFile = 5 << 20

// maxImageSource is the largest picture that is read, to be shrunk.
const maxImageSource = 50 << 20

// Prepared is a file ready to store. Format is "" and the size in pixels 0
// unless it is an image.
type Prepared struct {
	Data          []byte
	Format        picture.Format
	Width, Height int
	Name          string // safe; "" for none
}

// IsImage reports whether the file is a picture that is shown as one.
func (p Prepared) IsImage() bool { return p.Format != "" }

// Prepare checks a file. A PNG, JPEG or GIF, told by its content, is shrunk
// as picture does, unless original is set. An image that cannot be decoded, or
// is too big to unpack, is stored as given, like any other file. An empty name
// stays empty.
func Prepare(data []byte, name string, original bool) (Prepared, error) {
	if _, ok := picture.Sniff(data); ok {
		img, err := picture.Prepare(data, original)
		switch {
		case err == nil:
			return Prepared{
				Data: img.Data, Format: img.Format, Width: img.Width, Height: img.Height,
				Name: SafeName(name, img.Format),
			}, nil
		case !errors.Is(err, picture.ErrNotShown):
			return Prepared{}, err
		}
	}
	if len(data) > MaxFile {
		return Prepared{}, fmt.Errorf("tasker: the file takes %s; the limit is %d MB", picture.Size(len(data)), MaxFile>>20)
	}
	return Prepared{Data: data, Name: SafeName(name, "")}, nil
}

// Limit is how large a file may be to be read, by how it starts: an image is
// read to be shrunk, any other file is stored as it is.
func Limit(start []byte) int64 {
	if _, ok := picture.Sniff(start); ok {
		return maxImageSource
	}
	return MaxFile
}
