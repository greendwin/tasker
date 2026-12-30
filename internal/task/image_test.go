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

func testImage(number int, hash string, added int64, name string) Image {
	return Image{Number: number, Hash: hash, Width: 10, Height: 20, Bytes: 30,
		Added: time.Unix(added, 0), Name: name}
}

func TestImageLabelRoundTrips(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"", "a b:c.png", "ünï.png", "100%.png"} {
		im := testImage(3, hashA, 1798639200, name)
		label := im.Label()
		if strings.Contains(label, " ") {
			t.Errorf("label %q has a space", label)
		}
		got, ok := ParseImage(label)
		if !ok || got != im {
			t.Errorf("name %q: ParseImage(%q) = %+v, %v; want %+v", name, label, got, ok, im)
		}
	}

	im := Image{Number: 2, Hash: strings.Repeat("ab", 20), Width: 1760, Height: 1067,
		Bytes: 84992, Added: time.Unix(1798639200, 0), Name: "login overlap.png"}
	want := "t:img:2:" + strings.Repeat("ab", 20) + ":1760x1067:84992:1798639200:login%20overlap.png"
	if got := im.Label(); got != want {
		t.Errorf("Label() = %q, want %q", got, want)
	}
}

func TestParseImageRefuses(t *testing.T) {
	t.Parallel()
	good := "t:img:1:" + hashA + ":10x20:30:1798639200:n.png"
	if _, ok := ParseImage(good); !ok {
		t.Fatalf("control label %q refused", good)
	}
	for name, label := range map[string]string{
		"number 0":      "t:img:0:" + hashA + ":10x20:30:1:n",
		"signed number": "t:img:+1:" + hashA + ":10x20:30:1:n",
		"short hash":    "t:img:1:" + hashA[:39] + ":10x20:30:1:n",
		"upper hash":    "t:img:1:" + strings.ToUpper(hashA) + ":10x20:30:1:n",
		"not hex":       "t:img:1:" + strings.Repeat("g", 40) + ":10x20:30:1:n",
		"negative size": "t:img:1:" + hashA + ":-10x20:30:1:n",
		"negative byte": "t:img:1:" + hashA + ":10x20:-30:1:n",
		"no name":       "t:img:1:" + hashA + ":10x20:30:1",
		"no size":       "t:img:1:" + hashA + ":30:1:n",
		"bad escape":    "t:img:1:" + hashA + ":10x20:30:1:100%zz",
		"huge number":   "t:img:99999999999999999999:" + hashA + ":10x20:30:1:n",
		"bare":          "t:img:",
		"other prefix":  "t:imgs:1:" + hashA + ":10x20:30:1:n",
	} {
		if im, ok := ParseImage(label); ok {
			t.Errorf("%s: ParseImage(%q) = %+v, want refused", name, label, im)
		}
	}
}

func TestParseLabelsKeepsEveryImage(t *testing.T) {
	t.Parallel()
	one := testImage(1, hashA, 5, "a.png")
	two := testImage(2, hashB, 6, "b.png")
	m := ParseLabels([]string{two.Label(), "bug", "t:img:broken", one.Label()})

	if want := []Image{two, one}; !reflect.DeepEqual(m.Images, want) {
		t.Errorf("Images = %+v, want %+v", m.Images, want)
	}
	if want := []string{"bug"}; !reflect.DeepEqual(m.Labels, want) {
		t.Errorf("Labels = %v, want %v", m.Labels, want)
	}
	if len(m.Dropped) != 0 {
		t.Errorf("Dropped = %v, want none", m.Dropped)
	}
}

func imageBoard(labels ...string) (*Board, *Task) {
	b := NewBoard([]Snapshot{{ID: "t1", Title: "x", Labels: labels}})
	return b, b.Tasks["t1"]
}

func TestDuplicateImageNumbers(t *testing.T) {
	t.Parallel()
	older := testImage(1, hashB, 100, "older")
	newer := testImage(1, hashA, 200, "newer")
	other := testImage(2, hashC, 50, "other")

	b, tk := imageBoard(newer.Label(), other.Label(), older.Label())
	if got, _ := tk.ImageNumbered(1); got != older {
		t.Errorf("number 1 = %+v, want the earlier image %+v", got, older)
	}
	moved := newer
	moved.Number = 3
	if got, _ := tk.ImageNumbered(3); got != moved {
		t.Errorf("number 3 = %+v, want %+v", got, moved)
	}
	if want := []Image{older, other, moved}; !reflect.DeepEqual(tk.Images, want) {
		t.Errorf("Images = %+v, want %+v", tk.Images, want)
	}
	var repairs []Repair
	for _, r := range b.Repairs {
		if len(r.Add) > 0 && strings.HasPrefix(r.Add[0], ImagePrefix) {
			repairs = append(repairs, r)
		}
	}
	if len(repairs) != 1 || repairs[0].TaskID != "t1" ||
		!reflect.DeepEqual(repairs[0].Remove, []string{newer.Label()}) ||
		!reflect.DeepEqual(repairs[0].Add, []string{moved.Label()}) {
		t.Errorf("image repairs = %+v, want one moving %q to %q", repairs, newer.Label(), moved.Label())
	}

	// The same labels in another order give the same board.
	b2, tk2 := imageBoard(older.Label(), newer.Label(), other.Label())
	if !reflect.DeepEqual(tk.Images, tk2.Images) || !reflect.DeepEqual(b.Repairs, b2.Repairs) {
		t.Errorf("order changed the result:\n%+v %+v\n%+v %+v", tk.Images, b.Repairs, tk2.Images, b2.Repairs)
	}
}

func TestDuplicateImageNumbersTieGoesToLowerHash(t *testing.T) {
	t.Parallel()
	low := testImage(1, hashA, 100, "low")
	high := testImage(1, hashB, 100, "high")
	_, tk := imageBoard(high.Label(), low.Label())
	if got, _ := tk.ImageNumbered(1); got != low {
		t.Errorf("number 1 = %+v, want the lower hash %+v", got, low)
	}
	if got, ok := tk.ImageNumbered(2); !ok || got.Hash != hashB {
		t.Errorf("number 2 = %+v, %v, want the higher hash", got, ok)
	}
}

func TestDuplicateImageRepairRemovesTheStoredLabel(t *testing.T) {
	t.Parallel()
	win := testImage(1, hashA, 1, "w")
	lose := testImage(1, hashB, 2, "A")
	stored := strings.Replace(lose.Label(), ":A", ":%41", 1) // another spelling of the same name
	b, _ := imageBoard(win.Label(), stored)
	if r := b.Repairs[0]; !reflect.DeepEqual(r.Remove, []string{stored}) {
		t.Errorf("Repairs[0] = %+v, want the stored label %q removed", r, stored)
	}
}
