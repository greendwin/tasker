package attachment

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/greendwin/tasker/internal/picture"
)

var nameTests = []struct {
	in     string
	format picture.Format
	want   string
}{
	{"/tmp/a/shot.jpg", picture.PNG, "shot.png"},
	{`C:\x\shot.png`, picture.PNG, "shot.png"},
	{"../../.bashrc", picture.PNG, "bashrc.png"},
	{"a\x1b[31mb.png", picture.PNG, "a[31mb.png"},
	{"CON.png", picture.PNG, "_CON.png"},
	{"a<b>:c?.png", picture.PNG, "a_b__c_.png"},
	{"  ", picture.PNG, ""},
	{".", picture.PNG, ""},
	{"..", picture.PNG, ""},
	{"", picture.PNG, ""},
	{"dir/", picture.PNG, ""},
	{"v1.2", picture.PNG, "v1.2.png"},
	{"shot.PNG", picture.PNG, "shot.PNG"},
	{"shot.jpeg", picture.JPEG, "shot.jpeg"},
	{"shot.JPG", picture.JPEG, "shot.JPG"},
	{"shot.webp", picture.JPEG, "shot.jpg"},
	{"shot.png", picture.GIF, "shot.gif"},
	{"shot.png.exe", picture.PNG, "shot.png.exe.png"},
	{"shot.png. .", picture.PNG, "shot.png"},
	{"shot .png", picture.PNG, "shot.png"},
	{"con.tar.gz", picture.PNG, "_con.tar.gz.png"},
	{"con .png", picture.PNG, "_con.png"},
	{"lpt1", picture.PNG, "_lpt1.png"},
	{"COM¹.png", picture.PNG, "_COM¹.png"},
	{"console.png", picture.PNG, "console.png"},
	// Text direction marks can make an ending read as another one.
	{"a\u202egnp.exe", picture.PNG, "agnp.exe.png"},
	// macOS puts a narrow no-break space into the names of its screenshots.
	{"Shot at 9.41\u202fAM.png", picture.PNG, "Shot at 9.41 AM.png"},
	{"a\xffb.png", picture.PNG, "ab.png"},
	{"снимок экрана.png", picture.PNG, "снимок экрана.png"},
	{strings.Repeat("a", 296) + ".png", picture.PNG, strings.Repeat("a", 116) + ".png"},
	{"a" + strings.Repeat("я", 150) + ".PNG", picture.PNG, "a" + strings.Repeat("я", 57) + ".PNG"},
	{"CON" + strings.Repeat(" ", 200) + "x.png", picture.PNG, "_CON.png"},
	{"CON." + strings.Repeat("a", 200), picture.PNG, "_CON." + strings.Repeat("a", 111) + ".png"},
}

func TestSafeName(t *testing.T) {
	t.Parallel()
	for _, tt := range nameTests {
		got := SafeName(tt.in, tt.format)
		if got != tt.want {
			t.Errorf("SafeName(%q, %s) = %q, want %q", tt.in, tt.format, got, tt.want)
		}
		if len(got) > 120 || !utf8.ValidString(got) {
			t.Errorf("SafeName(%q) = %q, %d bytes", tt.in, got, len(got))
		}
	}
}

func TestSafeNameIsStable(t *testing.T) {
	t.Parallel()
	for _, tt := range nameTests {
		once := SafeName(tt.in, tt.format)
		if twice := SafeName(once, tt.format); twice != once {
			t.Errorf("SafeName(%q) = %q, then %q", tt.in, once, twice)
		}
	}
}
