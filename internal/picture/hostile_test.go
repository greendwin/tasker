package picture

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"strings"
	"testing"
)

func jpegSegment(marker byte, body ...byte) []byte {
	out := binary.BigEndian.AppendUint16([]byte{0xff, marker}, uint16(len(body)+2))
	return append(out, body...)
}

// progressive is a grey JPEG whose every scan says "nothing here" for all
// blocks, so that a scan takes a few bytes and the time of a full pass.
// between goes in front of each scan.
func progressive(w, h, scans int, between []byte) []byte {
	out := []byte{0xff, 0xd8}
	out = append(out, jpegSegment(0xdb, append([]byte{0}, bytes.Repeat([]byte{1}, 64)...)...)...)
	out = append(out, jpegSegment(0xc2, 8, byte(h>>8), byte(h), byte(w>>8), byte(w), 1, 1, 0x11, 0)...)
	// One code of one bit: skip 16384 blocks, plus the 14 bits that follow.
	out = append(out, jpegSegment(0xc4, append([]byte{0x10, 1}, append(make([]byte, 15), 0xe0)...)...)...)
	blocks := ((w + 7) / 8) * ((h + 7) / 8)
	for range scans {
		out = append(out, between...)
		out = append(out, jpegSegment(0xda, 1, 1, 0, 1, 63, 0)...)
		out = append(out, make([]byte, (blocks/16384+1)*15/8+1)...)
	}
	return append(out, 0xff, 0xd9)
}

func TestPrepareRefusesManyScans(t *testing.T) {
	t.Parallel()
	endInside := jpegSegment(0xfe, 0xff, 0xd9) // a comment that holds an end marker
	for name, data := range map[string][]byte{
		"plain":               progressive(64, 64, 200, nil),
		"one over":            progressive(64, 64, maxScans+1, nil),
		"end marker inside":   progressive(64, 64, 200, endInside),
		"padding and garbage": progressive(64, 64, 200, []byte{1, 2, 0xff, 0, 0xff, 0xd0, 0xff, 0xff}),
	} {
		_, err := Prepare(data, false)
		if err == nil || !strings.Contains(err.Error(), "scans") {
			t.Errorf("%s: error %v", name, err)
		}
	}
	// Nothing is decoded then, so nothing has to be refused.
	if _, err := Prepare(progressive(64, 64, 200, nil), true); err != nil {
		t.Errorf("original: %v", err)
	}
}

func TestPrepareTakesProgressiveJPEGs(t *testing.T) {
	t.Parallel()
	marks := bytes.Repeat([]byte{0xff, 0xda}, 100)
	for name, data := range map[string][]byte{
		"ordinary":       progressive(3000, 2000, 10, nil),
		"most":           progressive(64, 64, maxScans, nil),
		"marks in EXIF":  progressive(64, 64, 1, jpegSegment(0xe1, marks...)),
		"video attached": append(progressive(64, 64, 10, nil), marks...),
	} {
		if _, err := Prepare(data, false); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// pairs has a new colour every two pixels, so each of them looks like an area.
func pairs(w, h int) *image.NRGBA {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range w * h {
		k := i / 2
		copy(m.Pix[4*i:], []uint8{uint8(k), uint8(k >> 8), uint8(k >> 16), 255})
	}
	return m
}

func TestTallyIsBounded(t *testing.T) {
	t.Parallel()
	seen := make(tally)
	most := 0
	eachRun(pairs(1000, 1000).Pix, func(c color.NRGBA, n int) {
		seen.add(c, n)
		most = max(most, len(seen))
	})
	if most > maxTally {
		t.Errorf("held %d colours, the limit is %d", most, maxTally)
	}
}

func TestFlatColoursAmongManyRuns(t *testing.T) {
	t.Parallel()
	// Two real areas, just large enough, spread over the picture in short runs.
	m := pairs(1000, 1000)
	areas := []color.NRGBA{{200, 10, 250, 255}, {10, 200, 251, 255}}
	for n, c := range areas {
		for i := range 1000000 / flatShare / 2 {
			for x := range 3 {
				m.SetNRGBA(10*n+x, i*4, c)
			}
		}
	}
	// Three pixels make two that equal their left neighbour.
	flat := flatColours(m.Pix)
	if len(flat) != 2 || flat[0] == flat[1] {
		t.Fatalf("flat colours %v, want %v", flat, areas)
	}
	for _, c := range flat {
		if c != areas[0] && c != areas[1] {
			t.Errorf("flat colours %v, want %v", flat, areas)
		}
	}
}

func pngChunk(kind string, body ...byte) []byte {
	out := binary.BigEndian.AppendUint32(nil, uint32(len(body)))
	chunk := append([]byte(kind), body...)
	out = append(out, chunk...)
	return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(chunk))
}

// withChunk puts a chunk right after the header of a PNG.
func withChunk(data, chunk []byte) []byte {
	const header = 8 + 25
	return bytes.Join([][]byte{data[:header], chunk, data[header:]}, nil)
}

func TestPrepareLeavesAnimatedPNGsAlone(t *testing.T) {
	t.Parallel()
	animated := pngChunk("acTL", 0, 0, 0, 2, 0, 0, 0, 0)
	still := encodePNG(t, noise(200, 100))
	data := withChunk(still, animated)
	if p := prepare(t, data, false); !bytes.Equal(p.Data, data) || p.Format != PNG {
		t.Errorf("an animated PNG became %d bytes from %d", len(p.Data), len(data))
	}
	// The letters in a text do not make an animation.
	if p := prepare(t, withChunk(still, pngChunk("tEXt", animated...)), false); len(p.Data) >= len(still) {
		t.Error("a still PNG was not shrunk")
	}
	if _, err := Prepare(withChunk(encodePNG(t, noise(1300, 1300)), animated), false); err == nil {
		t.Error("an animated PNG above the limit was taken")
	}
}

// A viewer turns a PNG by its eXIf chunk, which may also come after the pixels.
func TestPrepareLeavesRotatedPNGsAlone(t *testing.T) {
	t.Parallel()
	still := encodePNG(t, noise(200, 100))
	const end = 12 // the last chunk, which is empty
	for _, order := range []binary.AppendByteOrder{binary.BigEndian, binary.LittleEndian} {
		turned := pngChunk("eXIf", exifBlock(order, 6)...)
		behind := bytes.Join([][]byte{still[:len(still)-end], turned, still[len(still)-end:]}, nil)
		for name, data := range map[string][]byte{"before": withChunk(still, turned), "behind": behind} {
			if p := prepare(t, data, false); !bytes.Equal(p.Data, data) || p.Format != PNG {
				t.Errorf("%v, %s the pixels: a rotated PNG became %d bytes from %d", order, name, len(p.Data), len(data))
			}
		}
		if p := prepare(t, withChunk(still, pngChunk("eXIf", exifBlock(order, 1)...)), false); len(p.Data) >= len(still) {
			t.Errorf("%v: an upright PNG was not shrunk", order)
		}
	}
}

func TestAnimatedSurvivesDamage(t *testing.T) {
	t.Parallel()
	data := encodePNG(t, gradient(8, 8))
	for n := range 60 {
		animatedPNG(data[:n])
	}
	animatedPNG(append(data[:8:8], 0xff, 0xff, 0xff, 0xff, 'j', 'u', 'n', 'k'))
}

func TestPrepareRefusesNoPixels(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, image.NewGray(image.Rect(0, 0, 8, 8)), nil); err != nil {
		t.Fatal(err)
	}
	size := bytes.Index(buf.Bytes(), []byte{0xff, 0xc0}) + 5 // height, then width
	zero := func(data []byte, at int) []byte {
		data = bytes.Clone(data)
		data[at], data[at+1] = 0, 0
		return data
	}
	for name, data := range map[string][]byte{
		"JPEG height": zero(buf.Bytes(), size),
		"JPEG width":  zero(buf.Bytes(), size+2),
		"GIF width":   zero(animation(t), 6),
		"GIF height":  zero(animation(t), 8),
		"PNG width":   pngHeader(0, 5),
		"PNG height":  pngHeader(5, 0),
	} {
		for _, original := range []bool{false, true} {
			if _, err := Prepare(data, original); err == nil {
				t.Errorf("%s, original %v: no error", name, original)
			}
		}
	}
}
