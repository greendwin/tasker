package picture

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"slices"
	"testing"
)

func decodePalette(t *testing.T, p Prepared) *image.Paletted {
	t.Helper()
	if p.Format != PNG {
		t.Fatalf("stored as %s", p.Format)
	}
	m, err := png.Decode(bytes.NewReader(p.Data))
	if err != nil {
		t.Fatal(err)
	}
	pal, ok := m.(*image.Paletted)
	if !ok {
		t.Fatalf("decoded to %T", m)
	}
	if len(pal.Palette) > 256 {
		t.Fatalf("%d colours", len(pal.Palette))
	}
	return pal
}

func nrgba(m image.Image, x, y int) color.NRGBA {
	return color.NRGBAModel.Convert(m.At(x, y)).(color.NRGBA)
}

func TestPrepareShrinks(t *testing.T) {
	t.Parallel()
	data := encodePNG(t, noise(400, 300))
	p := prepare(t, data, false)
	m := decodePalette(t, p)
	if p.Width != 400 || p.Height != 300 || m.Bounds() != image.Rect(0, 0, 400, 300) {
		t.Errorf("%dx%d, bounds %v", p.Width, p.Height, m.Bounds())
	}
	if len(p.Data) >= len(data) {
		t.Errorf("%d bytes from %d", len(p.Data), len(data))
	}
}

func TestPrepareKeepsFewColoursExact(t *testing.T) {
	t.Parallel()
	// 256 neighbouring colours, opaque and not, that a coarse histogram would merge.
	for _, alpha := range []uint8{255, 128} {
		in := image.NewNRGBA(image.Rect(0, 0, 320, 200))
		for y := range 200 {
			for x := range 320 {
				n := x*7 + y*13
				in.SetNRGBA(x, y, color.NRGBA{uint8(200 + n%16), uint8(100 + n/16%16), 50, alpha})
			}
		}
		out := decodePalette(t, prepare(t, encodePNG(t, in), false))
		for y := range 200 {
			for x := range 320 {
				if got, want := nrgba(out, x, y), in.NRGBAAt(x, y); got != want {
					t.Fatalf("(%d,%d) = %v, want %v", x, y, got, want)
				}
			}
		}
	}
}

func TestPrepareKeepsTransparency(t *testing.T) {
	t.Parallel()
	in := noise(400, 300)
	in.SetNRGBA(10, 10, color.NRGBA{})
	in.SetNRGBA(20, 20, color.NRGBA{90, 90, 90, 128})
	out := decodePalette(t, prepare(t, encodePNG(t, in), false))
	if a := nrgba(out, 10, 10).A; a != 0 {
		t.Errorf("transparent pixel has alpha %d", a)
	}
	if a := nrgba(out, 20, 20).A; a < 120 || a > 136 {
		t.Errorf("half transparent pixel has alpha %d", a)
	}
	if a := nrgba(out, 200, 200).A; a != 255 {
		t.Errorf("opaque pixel has alpha %d", a)
	}
}

// A few pixels of a colour far from the rest are often the point of a
// screenshot, and a split by pixel count alone drops them.
func TestPrepareKeepsSmallAccents(t *testing.T) {
	t.Parallel()
	in := noise(400, 300)
	for i := 0; i < len(in.Pix); i += 4 { // light shades only
		in.Pix[i] = 128 + in.Pix[i]/2
		in.Pix[i+1] = 128 + in.Pix[i+1]/2
		in.Pix[i+2] = 128 + in.Pix[i+2]/2
	}
	accent := color.NRGBA{220, 30, 40, 255}
	for i := range 6 {
		in.SetNRGBA(100+i, 100, accent)
	}
	out := decodePalette(t, prepare(t, encodePNG(t, in), false))
	got := nrgba(out, 102, 100)
	for _, d := range []int{int(got.R) - 220, int(got.G) - 30, int(got.B) - 40} {
		if d < -8 || d > 8 {
			t.Fatalf("accent %v became %v", accent, got)
		}
	}
}

// The faint background of a panel must not turn into that of the page.
func TestPrepareKeepsFlatColoursExact(t *testing.T) {
	t.Parallel()
	page, panel := color.NRGBA{255, 255, 255, 255}, color.NRGBA{249, 250, 253, 255}
	in := noise(400, 300)
	for y := range 200 {
		for x := range 400 {
			in.SetNRGBA(x, y, page)
			if y > 150 && x < 100 {
				in.SetNRGBA(x, y, panel)
			}
		}
	}
	out := decodePalette(t, prepare(t, encodePNG(t, in), false))
	if got := nrgba(out, 300, 100); got != page {
		t.Errorf("page %v became %v", page, got)
	}
	if got := nrgba(out, 50, 180); got != panel {
		t.Errorf("panel %v became %v", panel, got)
	}
}

// A 16-bit image takes 8 bytes a pixel, so it is narrowed where it is instead of
// copied beside itself.
func TestPixelsOfA16BitImageAreNarrowedInPlace(t *testing.T) {
	t.Parallel()
	opaque, clear := uint16(0xffff), uint16(0x8001)
	deep := image.NewNRGBA64(image.Rect(0, 0, 2, 1))
	deep.SetNRGBA64(0, 0, color.NRGBA64{0x1234, 0x5678, 0x9abc, clear})
	deep.SetNRGBA64(1, 0, color.NRGBA64{0xff00, 0x00ff, 0x8000, opaque})
	solid := image.NewRGBA64(image.Rect(0, 0, 2, 1))
	solid.SetRGBA64(0, 0, color.RGBA64{0x1234, 0x5678, 0x9abc, opaque})
	solid.SetRGBA64(1, 0, color.RGBA64{0xff00, 0x00ff, 0x8000, opaque})
	for _, c := range []struct {
		m    image.Image
		own  []uint8
		want []uint8
	}{
		{deep, deep.Pix, []uint8{0x12, 0x56, 0x9a, 0x80, 0xff, 0, 0x80, 0xff}},
		{solid, solid.Pix, []uint8{0x12, 0x56, 0x9a, 0xff, 0xff, 0, 0x80, 0xff}},
	} {
		got := pixels(c.m)
		if !slices.Equal(got, c.want) {
			t.Errorf("%T: pixels = %x, want %x", c.m, got, c.want)
		}
		if &got[0] != &c.own[0] {
			t.Errorf("%T: the pixels were copied", c.m)
		}
	}

	// Premultiplied pixels are not what a PNG holds.
	solid = image.NewRGBA64(image.Rect(0, 0, 1, 1))
	solid.SetRGBA64(0, 0, color.RGBA64{0x4000, 0, 0, 0x8000})
	if got, want := pixels(solid), []uint8{0x7f, 0, 0, 0x80}; !slices.Equal(got, want) {
		t.Errorf("premultiplied: pixels = %x, want %x", got, want)
	}
}

// A decoded opaque PNG is as large as its pixels, so they are not copied.
func TestPixelsOfAnOpaqueImageAreNotCopied(t *testing.T) {
	t.Parallel()
	m := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i := range m.Pix {
		m.Pix[i] = 255
	}
	if pix := pixels(m); &pix[0] != &m.Pix[0] || len(pix) != len(m.Pix) {
		t.Error("the pixels were copied")
	}
	m.SetRGBA(1, 1, color.RGBA{10, 20, 30, 128}) // premultiplied now
	if pix := pixels(m); &pix[0] == &m.Pix[0] {
		t.Error("premultiplied pixels were taken as they are")
	}
}
