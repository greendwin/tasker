package attachment

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/greendwin/tasker/internal/picture"
)

// maxName is the longest name in bytes. File systems take 255; the rest is room
// for what a caller puts around the name.
const maxName = 120

// endings lists the endings that name a format, as people write them.
var endings = map[picture.Format][]string{
	picture.PNG:  {".png"},
	picture.JPEG: {".jpg", ".jpeg"},
	picture.GIF:  {".gif"},
}

// otherEndings are image endings that would be wrong on any stored image.
var otherEndings = []string{".webp", ".bmp", ".tif", ".tiff", ".heic", ".avif", ".svg", ".ico"}

// SafeName turns a name that may come from someone else's board into a plain
// file name that every system accepts, with an ending that matches the format.
// With no format (f is "") the name keeps its own ending, and only a name that
// is too long loses its stem. It is "" when nothing usable is left, and does not
// change a name it returned.
func SafeName(name string, f picture.Format) string {
	// Both separators count everywhere: the board may come from another system.
	name = name[strings.LastIndexAny(name, `/\`)+1:]
	name = strings.ToValidUTF8(name, "")
	name = strings.Map(func(r rune) rune {
		switch {
		case strings.ContainsRune(`<>:"|?*`, r):
			return '_'
		case unicode.Is(unicode.Zs, r):
			return ' '
		case !unicode.IsPrint(r): // also marks that reverse the text
			return -1
		}
		return r
	}, name)
	// A leading dot hides the file; Windows drops dots and spaces at the end.
	name = strings.Trim(name, " .")
	if name == "" {
		return ""
	}

	stem, ending := splitEnding(name, f)
	stem = cut(stem, maxName-len(ending))
	if reserved(stem) {
		stem = cut("_"+stem, maxName-len(ending))
	}
	return stem + ending
}

// splitEnding keeps an ending that names the format, replaces that of another
// image format and adds one to any other name.
func splitEnding(name string, f picture.Format) (stem, ending string) {
	if f == "" {
		return plainEnding(name)
	}
	dot := strings.LastIndexByte(name, '.')
	if dot < 0 {
		return name, f.Ending()
	}
	stem, ending = name[:dot], name[dot:]
	lower := strings.ToLower(ending)
	if slices.Contains(endings[f], lower) {
		return stem, ending
	}
	for _, known := range endings {
		if slices.Contains(known, lower) {
			return stem, f.Ending()
		}
	}
	if slices.Contains(otherEndings, lower) {
		return stem, f.Ending()
	}
	return name, f.Ending()
}

// maxEnding is the longest ending of an ordinary file that is kept when the
// name is cut; what is longer is part of the stem.
const maxEnding = 16

// plainEnding splits a name of an ordinary file at its last dot.
func plainEnding(name string) (stem, ending string) {
	dot := strings.LastIndexByte(name, '.')
	if dot < 0 || len(name)-dot > maxEnding {
		return name, ""
	}
	return name[:dot], name[dot:]
}

// Ending is the ending of an ordinary file's name, with its dot, as SafeName
// counts it: "" for none, or when it is too long to be one.
func Ending(name string) string {
	_, ending := plainEnding(name)
	return ending
}

// cut shortens s to at most n bytes without splitting a character.
func cut(s string, n int) string {
	if len(s) > n {
		for n > 0 && !utf8.RuneStart(s[n]) {
			n--
		}
		s = s[:n]
	}
	return strings.TrimRight(s, " .")
}

// reserved reports whether Windows takes the name for a device, which it does
// whatever follows the first dot.
func reserved(stem string) bool {
	base, _, _ := strings.Cut(stem, ".")
	base = strings.ToUpper(strings.TrimRight(base, " "))
	switch base {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
		return true
	}
	port, ok := strings.CutPrefix(base, "COM")
	if !ok {
		port, ok = strings.CutPrefix(base, "LPT")
	}
	return ok && utf8.RuneCountInString(port) == 1 && strings.Contains("0123456789¹²³", port)
}
