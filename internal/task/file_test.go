package task

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

const (
	hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	hashB = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	hashC = "cccccccccccccccccccccccccccccccccccccccc"
)

func testFile(number int, hash string, added int64, name string) File {
	return File{Number: number, Hash: hash, Format: "png", Width: 10, Height: 20, Bytes: 30,
		Added: time.Unix(added, 0), Name: name}
}

func TestFileLabelRoundTrips(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", "a b:c.png", "ünï.png", "100%.png"} {
		im := testFile(3, hashA, 1798639200, name)
		label := im.Label()
		if strings.Contains(label, " ") {
			t.Errorf("label %q has a space", label)
		}
		got, ok := ParseFile(label)
		if !ok || got != im {
			t.Errorf("name %q: ParseFile(%q) = %+v, %v; want %+v", name, label, got, ok, im)
		}
	}

	h := strings.Repeat("ab", 20)
	png := File{Number: 1, Bytes: 9, Width: 3, Height: 2, Format: "png", Hash: h, Added: time.Unix(5, 0), Name: "a b:c.png"}
	log := File{Number: 2, Hash: h, Added: time.Unix(5, 0), Name: "crash.log"}
	for f, want := range map[File]string{
		png: "t:file:1:" + h + ":9:5:png-3x2:a%20b%3Ac.png",
		log: "t:file:2:" + h + ":0:5:-:crash.log",
	} {
		if got := f.Label(); got != want {
			t.Errorf("Label() = %q, want %q", got, want)
		}
		if got, ok := ParseFile(want); !ok || got != f {
			t.Errorf("ParseFile(%q) = %+v, %v; want %+v", want, got, ok, f)
		}
	}
	if !png.IsImage() || log.IsImage() {
		t.Errorf("IsImage: png %v, log %v; want true, false", png.IsImage(), log.IsImage())
	}
}

func TestParseFileTakesANewerFormat(t *testing.T) {
	t.Parallel()
	got, ok := ParseFile("t:file:1:" + hashA + ":9:5:webp-3x2:a.webp")
	if !ok || got.Format != "webp" || got.Width != 3 || got.Height != 2 {
		t.Errorf("ParseFile = %+v, %v; want a webp of 3x2", got, ok)
	}
}

func TestParseFileRefuses(t *testing.T) {
	t.Parallel()
	rec := func(number, hash, bytes, added, kind, name string) string {
		return "t:file:" + number + ":" + hash + ":" + bytes + ":" + added + ":" + kind + ":" + name
	}
	good := rec("1", hashA, "30", "1798639200", "png-10x20", "n.png")
	if _, ok := ParseFile(good); !ok {
		t.Fatalf("control label %q refused", good)
	}
	for name, label := range map[string]string{
		"number 0":      rec("0", hashA, "30", "1", "png-10x20", "n"),
		"signed number": rec("+1", hashA, "30", "1", "png-10x20", "n"),
		"short hash":    rec("1", hashA[:39], "30", "1", "png-10x20", "n"),
		"upper hash":    rec("1", strings.ToUpper(hashA), "30", "1", "png-10x20", "n"),
		"not hex":       rec("1", strings.Repeat("g", 40), "30", "1", "png-10x20", "n"),
		"negative size": rec("1", hashA, "30", "1", "png--10x20", "n"),
		"negative byte": rec("1", hashA, "-30", "1", "png-10x20", "n"),
		"no name":       "t:file:1:" + hashA + ":30:1:png-10x20",
		"no kind":       "t:file:1:" + hashA + ":30:1:n",
		"bad escape":    rec("1", hashA, "30", "1", "png-10x20", "100%zz"),
		"huge number":   rec("99999999999999999999", hashA, "30", "1", "png-10x20", "n"),
		"late time":     rec("1", hashA, "30", "1099511627777", "png-10x20", "n"),
		"kind png":      rec("1", hashA, "30", "1", "png", "n"),
		"kind png-3":    rec("1", hashA, "30", "1", "png-3", "n"),
		"kind png-3x":   rec("1", hashA, "30", "1", "png-3x", "n"),
		"kind -3x2":     rec("1", hashA, "30", "1", "-3x2", "n"),
		"kind PNG-3x2":  rec("1", hashA, "30", "1", "PNG-3x2", "n"),
		"kind --":       rec("1", hashA, "30", "1", "--", "n"),
		"kind empty":    rec("1", hashA, "30", "1", "", "n"),
		"format long":   rec("1", hashA, "30", "1", "abcdefghijk-3x2", "n"),
		"format sign":   rec("1", hashA, "30", "1", "p+g-3x2", "n"),
		"bare":          "t:file:",
		"other prefix":  "t:files:1:" + hashA + ":30:1:png-10x20:n",
		"old prefix":    "t:img:1:" + hashA + ":10x20:30:1:n",
	} {
		if f, ok := ParseFile(label); ok {
			t.Errorf("%s: ParseFile(%q) = %+v, want refused", name, label, f)
		}
	}
	if _, ok := ParseFile(rec("1", hashA, "30", "1099511627776", "-", "n")); !ok {
		t.Error("an added time of 1<<40 was refused")
	}
}

func TestParseLabelsKeepsEveryFile(t *testing.T) {
	t.Parallel()
	one := testFile(1, hashA, 5, "a.png")
	two := testFile(2, hashB, 6, "b.png")
	m := ParseLabels([]string{two.Label(), "bug", "t:file:broken", one.Label()})

	if want := []File{two, one}; !reflect.DeepEqual(m.Files, want) {
		t.Errorf("Files = %+v, want %+v", m.Files, want)
	}
	if want := []string{"bug"}; !reflect.DeepEqual(m.Labels, want) {
		t.Errorf("Labels = %v, want %v", m.Labels, want)
	}
	if len(m.Dropped) != 0 {
		t.Errorf("Dropped = %v, want none", m.Dropped)
	}
}

func fileBoard(labels ...string) (*Board, *Task) {
	b := NewBoard([]Snapshot{{ID: "t1", Title: "x", Labels: labels}})
	return b, b.Tasks["t1"]
}

func TestDuplicateFileNumbers(t *testing.T) {
	t.Parallel()
	older := testFile(1, hashB, 100, "older")
	newer := testFile(1, hashA, 200, "newer")
	other := testFile(2, hashC, 50, "other")

	b, tk := fileBoard(newer.Label(), other.Label(), older.Label())
	if got, _ := tk.FileNumbered(1); got != older {
		t.Errorf("number 1 = %+v, want the earlier file %+v", got, older)
	}
	moved := newer
	moved.Number = 3
	if got, _ := tk.FileNumbered(3); got != moved {
		t.Errorf("number 3 = %+v, want %+v", got, moved)
	}
	if want := []File{older, other, moved}; !reflect.DeepEqual(tk.Files, want) {
		t.Errorf("Files = %+v, want %+v", tk.Files, want)
	}
	var repairs []Repair
	for _, r := range b.Repairs {
		if len(r.Add) > 0 && strings.HasPrefix(r.Add[0], FilePrefix) {
			repairs = append(repairs, r)
		}
	}
	if len(repairs) != 1 || repairs[0].TaskID != "t1" ||
		!reflect.DeepEqual(repairs[0].Remove, []string{newer.Label()}) ||
		!reflect.DeepEqual(repairs[0].Add, []string{moved.Label()}) {
		t.Errorf("file repairs = %+v, want one moving %q to %q", repairs, newer.Label(), moved.Label())
	}

	// The same labels in another order give the same board.
	b2, tk2 := fileBoard(older.Label(), newer.Label(), other.Label())
	if !reflect.DeepEqual(tk.Files, tk2.Files) || !reflect.DeepEqual(b.Repairs, b2.Repairs) {
		t.Errorf("order changed the result:\n%+v %+v\n%+v %+v", tk.Files, b.Repairs, tk2.Files, b2.Repairs)
	}
}

func TestDuplicateFileNumbersTieGoesToLowerHash(t *testing.T) {
	t.Parallel()
	low := testFile(1, hashA, 100, "low")
	high := testFile(1, hashB, 100, "high")
	_, tk := fileBoard(high.Label(), low.Label())
	if got, _ := tk.FileNumbered(1); got != low {
		t.Errorf("number 1 = %+v, want the lower hash %+v", got, low)
	}
	if got, ok := tk.FileNumbered(2); !ok || got.Hash != hashB {
		t.Errorf("number 2 = %+v, %v, want the higher hash", got, ok)
	}
}

func TestDuplicateFileRepairRemovesTheStoredLabel(t *testing.T) {
	t.Parallel()
	win := testFile(1, hashA, 1, "w")
	lose := testFile(1, hashB, 2, "A")
	stored := strings.Replace(lose.Label(), ":A", ":%41", 1) // another spelling of the same name
	b, _ := fileBoard(win.Label(), stored)
	if r := b.Repairs[0]; !reflect.DeepEqual(r.Remove, []string{stored}) {
		t.Errorf("Repairs[0] = %+v, want the stored label %q removed", r, stored)
	}
}

func TestParseFileCapsEveryNumber(t *testing.T) {
	t.Parallel()
	at := func(field int, n string) string {
		parts := []string{"1", hashA, "30", "1", "png-10x20", "n"}
		switch field {
		case 0:
			parts[0] = n
		case 1:
			parts[4] = "png-" + n + "x20"
		case 2:
			parts[4] = "png-10x" + n
		case 3:
			parts[2] = n
		}
		return FilePrefix + strings.Join(parts, ":")
	}
	for field := 0; field < 4; field++ {
		if _, ok := ParseFile(at(field, "1000000000")); !ok {
			t.Errorf("field %d: the cap itself was refused", field)
		}
		if _, ok := ParseFile(at(field, "1000000001")); ok {
			t.Errorf("field %d: a number above the cap was accepted", field)
		}
	}
}

func TestHugeFileNumberHeldTwiceOverflowsNothing(t *testing.T) {
	t.Parallel()
	keep := testFile(1, hashC, 1, "keep")
	huge := "t:file:9223372036854775807:"
	b, tk := fileBoard(keep.Label(),
		huge+hashA+":30:1:png-10x20:a", huge+hashB+":30:2:png-10x20:b")
	if want := []File{keep}; !reflect.DeepEqual(tk.Files, want) {
		t.Errorf("Files = %+v, want only %+v", tk.Files, want)
	}
	for _, r := range b.Repairs {
		if len(r.Add) > 0 && strings.HasPrefix(r.Add[0], FilePrefix) {
			t.Errorf("unexpected file repair %+v", r)
		}
	}
}

func TestDuplicateAtTheCapIsLeftAlone(t *testing.T) {
	t.Parallel()
	a := testFile(maxFileField, hashA, 1, "a")
	c := testFile(maxFileField, hashB, 2, "b")
	b, tk := fileBoard(a.Label(), c.Label())
	if len(tk.Files) != 2 {
		t.Errorf("Files = %+v, want both kept", tk.Files)
	}
	for _, r := range b.Repairs {
		if len(r.Add) > 0 && strings.HasPrefix(r.Add[0], FilePrefix) {
			t.Errorf("repair would write a number above the cap: %+v", r)
		}
	}
}

func TestDuplicateLosersGetNumbersInOrder(t *testing.T) {
	t.Parallel()
	a1 := testFile(1, hashA, 1, "a1")
	b1 := testFile(1, hashB, 2, "b1")
	c1 := testFile(1, hashC, 3, "c1")
	d2 := testFile(2, hashA, 1, "d2")
	e2 := testFile(2, hashB, 2, "e2")
	want := []File{a1, d2, b1, c1, e2}
	want[2].Number, want[3].Number, want[4].Number = 3, 4, 5

	for _, labels := range [][]string{
		{a1.Label(), b1.Label(), c1.Label(), d2.Label(), e2.Label()},
		{e2.Label(), d2.Label(), c1.Label(), b1.Label(), a1.Label()},
		{c1.Label(), e2.Label(), a1.Label(), b1.Label(), d2.Label()},
	} {
		// Map order picks which loser is met first; repeat until it would show.
		for range 30 {
			checkLoserOrder(t, labels, want, []File{b1, c1, e2})
		}
	}
}

func checkLoserOrder(t *testing.T, labels []string, want, losers []File) {
	t.Helper()
	b, tk := fileBoard(labels...)
	if !reflect.DeepEqual(tk.Files, want) {
		t.Errorf("labels %v:\nFiles = %+v\nwant     %+v", labels, tk.Files, want)
	}
	r := b.Repairs[0]
	if wantAdd := []string{want[2].Label(), want[3].Label(), want[4].Label()}; !reflect.DeepEqual(r.Add, wantAdd) {
		t.Errorf("Add = %v, want %v", r.Add, wantAdd)
	}
	if wantRemove := []string{losers[0].Label(), losers[1].Label(), losers[2].Label()}; !reflect.DeepEqual(r.Remove, wantRemove) {
		t.Errorf("Remove = %v, want %v", r.Remove, wantRemove)
	}
}

func TestDuplicateFileTieBreakFallsToTheLabel(t *testing.T) {
	t.Parallel()
	x := testFile(1, hashA, 1, "x")
	y := testFile(1, hashA, 1, "y")
	for _, labels := range [][]string{{x.Label(), y.Label()}, {y.Label(), x.Label()}} {
		_, tk := fileBoard(labels...)
		if got, _ := tk.FileNumbered(1); got != x {
			t.Errorf("labels %v: number 1 = %+v, want %+v", labels, got, x)
		}
	}
}
