package picture

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand"
	"strings"
	"testing"
)

func encodePNG(t *testing.T, m image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, m); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func encodeJPEG(t *testing.T, m image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, m, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// gradient has far more than 256 colours.
func gradient(w, h int) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			m.SetNRGBA(x, y, color.NRGBA{uint8(x * 255 / w), uint8(y * 255 / h), uint8(x ^ y), 255})
		}
	}
	return m
}

func noise(w, h int) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	rand.New(rand.NewSource(1)).Read(m.Pix)
	for i := 3; i < len(m.Pix); i += 4 {
		m.Pix[i] = 255
	}
	return m
}

// pngHeader is a PNG that ends after a header claiming the given size.
func pngHeader(w, h uint32) []byte {
	chunk := []byte("IHDR")
	chunk = binary.BigEndian.AppendUint32(chunk, w)
	chunk = binary.BigEndian.AppendUint32(chunk, h)
	chunk = append(chunk, 8, 2, 0, 0, 0)
	out := append([]byte("\x89PNG\r\n\x1a\n"), 0, 0, 0, 13)
	out = append(out, chunk...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk))
}

func animation(t *testing.T) []byte {
	t.Helper()
	pal := color.Palette{color.Black, color.White}
	var g gif.GIF
	for i := range 2 {
		m := image.NewPaletted(image.Rect(0, 0, 40, 30), pal)
		m.SetColorIndex(i, i, 1)
		g.Image = append(g.Image, m)
		g.Delay = append(g.Delay, 10)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &g); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// exifBlock is an EXIF block that names only the orientation.
func exifBlock(order binary.AppendByteOrder, orientation uint16) []byte {
	mark := "II"
	if order.String() == "BigEndian" {
		mark = "MM"
	}
	exif := []byte(mark)
	exif = order.AppendUint16(exif, 42)
	exif = order.AppendUint32(exif, 8)
	exif = order.AppendUint16(exif, 1)
	exif = order.AppendUint16(exif, 0x0112)
	exif = order.AppendUint16(exif, 3)
	exif = order.AppendUint32(exif, 1)
	exif = order.AppendUint16(exif, orientation)
	exif = order.AppendUint16(exif, 0)
	exif = order.AppendUint32(exif, 0)
	return exif
}

// withOrientation puts an EXIF block with that orientation into a JPEG.
func withOrientation(jpg []byte, order binary.AppendByteOrder, orientation uint16) []byte {
	exif := append([]byte("Exif\x00\x00"), exifBlock(order, orientation)...)

	out := []byte{0xff, 0xd8, 0xff, 0xe1}
	out = binary.BigEndian.AppendUint16(out, uint16(len(exif)+2))
	out = append(out, exif...)
	return append(out, jpg[2:]...)
}

func prepare(t *testing.T, data []byte, original bool) Prepared {
	t.Helper()
	p, err := Prepare(data, original)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSniff(t *testing.T) {
	t.Parallel()
	small := gradient(8, 8)
	for _, tt := range []struct {
		data         []byte
		want         Format
		ending, mime string
	}{
		{encodePNG(t, small), PNG, ".png", "image/png"},
		{encodeJPEG(t, small), JPEG, ".jpg", "image/jpeg"},
		{animation(t), GIF, ".gif", "image/gif"},
	} {
		got, ok := Sniff(tt.data)
		if !ok || got != tt.want {
			t.Errorf("Sniff = %q, %v, want %q", got, ok, tt.want)
		}
		if got.Ending() != tt.ending || got.MIME() != tt.mime {
			t.Errorf("%s: ending %q, MIME %q", got, got.Ending(), got.MIME())
		}
	}
	for _, s := range []string{"", "\x89PNG", "GIF88a", "<svg/>", "RIFF\x00\x00\x00\x00WEBP"} {
		if f, ok := Sniff([]byte(s)); ok {
			t.Errorf("Sniff(%q) = %q", s, f)
		}
	}
}

func TestPrepareKeepsTheSmaller(t *testing.T) {
	t.Parallel()
	photo := noise(300, 300)
	for i := range photo.Pix { // nearly flat, where JPEG is far smaller
		if i%4 != 3 {
			photo.Pix[i] = 100 + photo.Pix[i]/16
		}
	}
	jpg := encodeJPEG(t, photo)
	if p := prepare(t, jpg, false); !bytes.Equal(p.Data, jpg) || p.Format != JPEG {
		t.Errorf("a small JPEG became %d bytes of %s from %d", len(p.Data), p.Format, len(jpg))
	}

	var buf bytes.Buffer
	enc := png.Encoder{CompressionLevel: png.BestCompression}
	few := image.NewPaletted(image.Rect(0, 0, 60, 40), color.Palette{color.Black, color.White})
	few.SetColorIndex(9, 9, 1)
	if err := enc.Encode(&buf, few); err != nil {
		t.Fatal(err)
	}
	if p := prepare(t, buf.Bytes(), false); !bytes.Equal(p.Data, buf.Bytes()) {
		t.Error("a PNG that cannot shrink came back changed")
	}
}

func TestPrepareOriginal(t *testing.T) {
	t.Parallel()
	data := encodeJPEG(t, gradient(400, 300))
	p := prepare(t, data, true)
	if !bytes.Equal(p.Data, data) || p.Format != JPEG || p.Width != 400 || p.Height != 300 {
		t.Errorf("got %d bytes of %s, %dx%d", len(p.Data), p.Format, p.Width, p.Height)
	}
}

func TestPrepareRefuses(t *testing.T) {
	t.Parallel()
	loud := encodePNG(t, noise(1300, 1300))
	for _, tt := range []struct {
		name     string
		data     []byte
		original bool
		want     []string
	}{
		{"text", []byte("hello"), false, []string{"PNG, JPEG or GIF"}},
		{"text as original", []byte("hello"), true, []string{"PNG, JPEG or GIF"}},
		{"noise", loud, false, []string{"1.7 MB", "1 MB"}},
		{"noise as original", loud, true, []string{Size(len(loud)), "1 MB"}},
		{"huge", pngHeader(10000, 6000), false, []string{"10000x6000", "50 megapixels"}},
		{"huge as original", pngHeader(10000, 6000), true, []string{"50 megapixels"}},
		{"widest", pngHeader(1<<31-1, 1), false, []string{"50 megapixels"}},
		{"cut short", pngHeader(10, 10), false, []string{"the image cannot be read"}},
		{"no header", []byte("\x89PNG\r\n\x1a\n"), true, []string{"the image cannot be read"}},
	} {
		_, err := Prepare(tt.data, tt.original)
		if err == nil {
			t.Errorf("%s: no error", tt.name)
			continue
		}
		for _, want := range tt.want {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("%s: error %q does not say %q", tt.name, err, want)
			}
		}
	}
}

func TestPrepareLeavesGIFsAlone(t *testing.T) {
	t.Parallel()
	data := animation(t)
	p := prepare(t, data, false)
	if !bytes.Equal(p.Data, data) || p.Format != GIF || p.Width != 40 || p.Height != 30 {
		t.Errorf("got %d bytes of %s, %dx%d", len(p.Data), p.Format, p.Width, p.Height)
	}
}

func TestPrepareLeavesRotatedJPEGsAlone(t *testing.T) {
	t.Parallel()
	// Noise at this quality shrinks as a palette, so only the rotation keeps it.
	jpg := encodeJPEG(t, noise(200, 100))
	for _, order := range []binary.AppendByteOrder{binary.BigEndian, binary.LittleEndian} {
		data := withOrientation(jpg, order, 6)
		if p := prepare(t, data, false); !bytes.Equal(p.Data, data) || p.Format != JPEG {
			t.Errorf("%v: a rotated JPEG became %s", order, p.Format)
		}
		if p := prepare(t, withOrientation(jpg, order, 1), false); p.Format != PNG {
			t.Errorf("%v: an upright JPEG stayed %s", order, p.Format)
		}
	}
}

func TestRotatedSurvivesDamage(t *testing.T) {
	t.Parallel()
	data := withOrientation(encodeJPEG(t, gradient(8, 8)), binary.BigEndian, 6)
	for n := range 60 {
		rotated(data[:n])
	}
	for i := range 60 {
		bad := bytes.Clone(data)
		bad[i] = 0xff
		rotated(bad)
	}
}

func TestSize(t *testing.T) {
	t.Parallel()
	for bytes, want := range map[int]string{
		0:             "1 KB",
		1:             "1 KB",
		83 * 1024:     "83 KB",
		83*1024 + 1:   "84 KB",
		1<<20 - 1:     "1.0 MB",
		1 << 20:       "1.0 MB",
		1<<20 + 1:     "1.1 MB",
		12 << 20 / 10: "1.2 MB",
		25 << 20:      "25.0 MB",
	} {
		if got := Size(bytes); got != want {
			t.Errorf("Size(%d) = %q, want %q", bytes, got, want)
		}
	}
}

func TestSizeMB(t *testing.T) {
	t.Parallel()
	for bytes, want := range map[int64]string{
		0:         "0.0 MB",
		1:         "0.1 MB",
		819 << 10: "0.8 MB",
		1 << 20:   "1.0 MB",
		1<<20 + 1: "1.1 MB",
		25 << 20:  "25.0 MB",
	} {
		if got := SizeMB(bytes); got != want {
			t.Errorf("SizeMB(%d) = %q, want %q", bytes, got, want)
		}
	}
}
