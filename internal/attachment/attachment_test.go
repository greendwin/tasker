package attachment

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/picture"
)

func encodePNG(t *testing.T, m image.Image) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, m); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func noise(w, h int) *image.NRGBA {
	rng := rand.New(rand.NewPCG(1, 2))
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range m.Pix {
		m.Pix[i] = byte(rng.UintN(256))
		if i%4 == 3 {
			m.Pix[i] = 255
		}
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

func wantError(t *testing.T, err error, parts ...string) {
	t.Helper()
	if err == nil {
		t.Fatal("no error")
	}
	for _, p := range parts {
		if !strings.Contains(err.Error(), p) {
			t.Errorf("error %q does not say %q", err, p)
		}
	}
}

func TestPrepareAnyFile(t *testing.T) {
	t.Parallel()
	elf := []byte("\x7fELF\x02\x01\x01\x00 some program")
	p, err := Prepare(elf, "a.out", false)
	if err != nil || !bytes.Equal(p.Data, elf) || p.Format != "" || p.IsImage() || p.Name != "a.out" {
		t.Errorf("got %+v, %v", p, err)
	}
	if p.Width != 0 || p.Height != 0 {
		t.Errorf("an ordinary file is %dx%d", p.Width, p.Height)
	}
	p, err = Prepare(nil, "empty.txt", false)
	if err != nil || len(p.Data) != 0 || p.Name != "empty.txt" {
		t.Errorf("empty: %+v, %v", p, err)
	}
	exact := bytes.Repeat([]byte("x"), MaxFile)
	if p, err = Prepare(exact, "big.bin", false); err != nil || len(p.Data) != MaxFile {
		t.Errorf("exactly the limit: %d bytes, %v", len(p.Data), err)
	}
	_, err = Prepare(append(exact, 'x'), "big.bin", false)
	wantError(t, err, "5.1 MB", "5 MB")
	_, err = Prepare(append(exact, 'x'), "big.bin", true)
	wantError(t, err, "5 MB")
}

func TestPrepareBrokenImage(t *testing.T) {
	t.Parallel()
	whole := encodePNG(t, noise(40, 40))
	for name, data := range map[string][]byte{
		"cut in half": whole[:len(whole)/2],
		"huge":        pngHeader(10000, 6000),
	} {
		p, err := Prepare(data, "shot.png", false)
		if err != nil || !bytes.Equal(p.Data, data) || p.Format != "" || p.Name != "shot.png" {
			t.Errorf("%s: %d bytes of %q, name %q, %v", name, len(p.Data), p.Format, p.Name, err)
		}
	}
	big := append(whole[:len(whole)/2:len(whole)/2], bytes.Repeat([]byte("x"), MaxFile)...)
	_, err := Prepare(big, "shot.png", false)
	wantError(t, err, "5 MB")
}

func TestPrepareImageTooLarge(t *testing.T) {
	t.Parallel()
	_, err := Prepare(encodePNG(t, noise(1300, 1300)), "x.png", false)
	wantError(t, err, "1.7 MB", "1 MB")
}

func TestPrepareImageByContent(t *testing.T) {
	t.Parallel()
	p, err := Prepare([]byte("just text"), "shot.png", false)
	if err != nil || p.Format != "" || p.Name != "shot.png" {
		t.Errorf("text named shot.png: %+v, %v", p, err)
	}
	m := image.NewNRGBA(image.Rect(0, 0, 3, 2))
	m.Set(0, 0, color.NRGBA{R: 9, A: 255})
	p, err = Prepare(encodePNG(t, m), "x.log", false)
	if err != nil || p.Format != picture.PNG || !p.IsImage() || p.Width != 3 || p.Height != 2 || p.Name != "x.log.png" {
		t.Errorf("a PNG named x.log: %+v, %v", p, err)
	}
	if p, err = Prepare(encodePNG(t, m), "", false); err != nil || p.Name != "" {
		t.Errorf("no name: %q, %v", p.Name, err)
	}
}

func TestLimit(t *testing.T) {
	t.Parallel()
	if got := Limit(encodePNG(t, noise(2, 2))[:16]); got != 50<<20 {
		t.Errorf("image: %d", got)
	}
	if got := Limit([]byte("text")); got != MaxFile {
		t.Errorf("text: %d", got)
	}
	if got := Limit(nil); got != MaxFile {
		t.Errorf("nothing: %d", got)
	}
}

func TestSafeNameOfAnyFile(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ in, want string }{
		{"/x/crash.log", "crash.log"},
		{"Makefile", "Makefile"},
		{".env.example", "env.example"},
		{"CON.txt", "_CON.txt"},
		{"a\x1b[31mb.sh", "a[31mb.sh"},
		{"..", ""},
		{"con.tar.gz", "_con.tar.gz"},
	} {
		if got := SafeName(tt.in, ""); got != tt.want {
			t.Errorf("SafeName(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
	long := strings.Repeat("a", 300) + ".tar.gz"
	got := SafeName(long, "")
	if len(got) > 120 || !strings.HasSuffix(got, ".gz") {
		t.Errorf("long name: %d bytes, %q", len(got), got[max(0, len(got)-10):])
	}
	for _, in := range []string{long, "x." + strings.Repeat("b", 200), strings.Repeat("я", 100) + ".log", "a.b. c", "CON.txt"} {
		once := SafeName(in, "")
		if twice := SafeName(once, ""); twice != once {
			t.Errorf("SafeName(%q) = %q, then %q", in, once, twice)
		}
	}
}
