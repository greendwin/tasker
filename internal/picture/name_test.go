package picture

import (
	"strings"
	"testing"
	"unicode/utf8"
)

var nameTests = []struct {
	in     string
	format Format
	want   string
}{
	{"/tmp/a/shot.jpg", PNG, "shot.png"},
	{`C:\x\shot.png`, PNG, "shot.png"},
	{"../../.bashrc", PNG, "bashrc.png"},
	{"a\x1b[31mb.png", PNG, "a[31mb.png"},
	{"CON.png", PNG, "_CON.png"},
	{"a<b>:c?.png", PNG, "a_b__c_.png"},
	{"  ", PNG, ""},
	{".", PNG, ""},
	{"..", PNG, ""},
	{"", PNG, ""},
	{"dir/", PNG, ""},
	{"v1.2", PNG, "v1.2.png"},
	{"shot.PNG", PNG, "shot.PNG"},
	{"shot.jpeg", JPEG, "shot.jpeg"},
	{"shot.JPG", JPEG, "shot.JPG"},
	{"shot.webp", JPEG, "shot.jpg"},
	{"shot.png", GIF, "shot.gif"},
	{"shot.png.exe", PNG, "shot.png.exe.png"},
	{"shot.png. .", PNG, "shot.png"},
	{"shot .png", PNG, "shot.png"},
	{"con.tar.gz", PNG, "_con.tar.gz.png"},
	{"con .png", PNG, "_con.png"},
	{"lpt1", PNG, "_lpt1.png"},
	{"COM¹.png", PNG, "_COM¹.png"},
	{"console.png", PNG, "console.png"},
	// Text direction marks can make an ending read as another one.
	{"a\u202egnp.exe", PNG, "agnp.exe.png"},
	// macOS puts a narrow no-break space into the names of its screenshots.
	{"Shot at 9.41\u202fAM.png", PNG, "Shot at 9.41 AM.png"},
	{"a\xffb.png", PNG, "ab.png"},
	{"снимок экрана.png", PNG, "снимок экрана.png"},
	{strings.Repeat("a", 296) + ".png", PNG, strings.Repeat("a", 116) + ".png"},
	{"a" + strings.Repeat("я", 150) + ".PNG", PNG, "a" + strings.Repeat("я", 57) + ".PNG"},
	{"CON" + strings.Repeat(" ", 200) + "x.png", PNG, "_CON.png"},
	{"CON." + strings.Repeat("a", 200), PNG, "_CON." + strings.Repeat("a", 111) + ".png"},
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
