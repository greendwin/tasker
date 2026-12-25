package superpowers

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCitations(t *testing.T) {
	cases := []struct {
		desc         string
		specs, plans []string
	}{
		{"Spec: 2026-12-19-x-design.md §Slice 2", []string{"2026-12-19-x-design.md"}, nil},
		{"Summary.\n\nSpec: docs/superpowers/specs/2026-11-27-a.md §Migration", []string{"2026-11-27-a.md"}, nil},
		{`Spec: docs\superpowers\specs\b.md`, []string{"b.md"}, nil},
		{"Plan: p.md §Task 3", nil, []string{"p.md"}},
		{"**Spec:** docs/superpowers/specs/s.md (§Slice 1 — Release CI)", []string{"s.md"}, nil},
		{"**Plan:** q.md", nil, []string{"q.md"}},
		{"Inputs: 2026-12-04-c.md §Sync", nil, nil},
		{"Spec: a.md §1\nSpec: a.md §2\nPlan: p.md", []string{"a.md"}, []string{"p.md"}},
		{"Spec: notes", nil, nil},
		{"  Spec: x.md", []string{"x.md"}, nil},
		{"**Spec:** `2026-01-02-beta-design.md`", []string{"2026-01-02-beta-design.md"}, nil},
		{"**Spec:** [2026-01-03-gamma-design.md](../specs/2026-01-03-gamma-design.md)", []string{"2026-01-03-gamma-design.md"}, nil},
		{"Plan: `docs/superpowers/plans/p.md` §Task 1", nil, []string{"p.md"}},
		{"Spec: <docs/superpowers/specs/s.md>", []string{"s.md"}, nil},
	}
	for _, c := range cases {
		specs, plans := Citations(c.desc)
		if !slices.Equal(specs, c.specs) || !slices.Equal(plans, c.plans) {
			t.Errorf("Citations(%q) = %v, %v; want %v, %v", c.desc, specs, plans, c.specs, c.plans)
		}
	}
}

func write(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRead(t *testing.T) {
	root := t.TempDir()
	write(t, root, "docs/superpowers/specs/a-design.md", "# A — design\n\nText.\n")
	write(t, root, "docs/superpowers/specs/done/old.md", "intro\n# Old — design\n")
	write(t, root, "docs/superpowers/specs/notes.txt", "# not a spec\n")
	write(t, root, "docs/superpowers/plans/2026-12-20-p.md",
		"# P Implementation Plan\n\n**Spec:** docs/superpowers/specs/a-design.md (§1)\n")
	write(t, root, "docs/superpowers/plans/done/q.md", "no heading\n")

	got, err := Read(root)
	if err != nil {
		t.Fatal(err)
	}
	want := Docs{
		Found: true,
		Specs: []Doc{
			{Name: "a-design.md", Heading: "A — design"},
			{Name: "old.md", Heading: "Old — design", Done: true},
		},
		Plans: []Doc{
			{Name: "2026-12-20-p.md", Heading: "P Implementation Plan", Spec: "a-design.md"},
			{Name: "q.md", Done: true},
		},
	}
	if !slices.Equal(got.Specs, want.Specs) || !slices.Equal(got.Plans, want.Plans) || got.Found != want.Found {
		t.Errorf("Read = %+v\nwant %+v", got, want)
	}
}

func TestReadWithoutSuperpowersIsNotFound(t *testing.T) {
	got, err := Read(t.TempDir())
	if err != nil || got.Found || got.Specs != nil || got.Plans != nil {
		t.Errorf("Read = %+v, %v; want not found, nil", got, err)
	}
}

func TestReadWithOnlyPlansIsFound(t *testing.T) {
	root := t.TempDir()
	write(t, root, "docs/superpowers/plans/p.md", "# P\n")
	got, err := Read(root)
	if err != nil || !got.Found || len(got.Plans) != 1 {
		t.Errorf("Read = %+v, %v; want found with one plan", got, err)
	}
}

func TestTitles(t *testing.T) {
	story := []struct{ heading, name, want string }{
		{"Pre-release CI wave — design", "x.md", "Pre-release CI wave"},
		{"Foo – Design", "x.md", "Foo"},
		{"Foo - design", "x.md", "Foo"},
		{"Sync round 2", "x.md", "Sync round 2"},
		{"", "2026-12-04-board-design.md", "board-design"},
		{"— design", "2026-12-04-board-design.md", "board-design"},
	}
	for _, c := range story {
		if got := StoryTitle(Doc{Name: c.name, Heading: c.heading}); got != c.want {
			t.Errorf("StoryTitle(%q, %q) = %q, want %q", c.heading, c.name, got, c.want)
		}
	}
	for name, want := range map[string]string{"2026-12-19-release-ci.md": "plan: release-ci", "notes.md": "plan: notes"} {
		if got := PlanTitle(Doc{Name: name}); got != want {
			t.Errorf("PlanTitle(%q) = %q, want %q", name, got, want)
		}
	}
	plan := []struct{ heading, name, want string }{
		{"Release CI Implementation Plan", "x.md", "Release CI"},
		{"Release CI implementation plan", "x.md", "Release CI"},
		{"Foo plan implementation", "x.md", "Foo plan implementation"},
		{"", "2026-12-19-release-ci.md", "release-ci"},
	}
	for _, c := range plan {
		if got := PlanStoryTitle(Doc{Name: c.name, Heading: c.heading}); got != c.want {
			t.Errorf("PlanStoryTitle(%q, %q) = %q, want %q", c.heading, c.name, got, c.want)
		}
	}
}

// A heading becomes a task title, which must be printable: every rune that
// is not printable becomes a space, runs of spaces become one, and a leading
// byte-order mark is dropped (final review).
func TestHeadingIsPrintable(t *testing.T) {
	cases := map[string]string{
		"# Eps\u00a0Design\n":                  "Eps Design",
		"# A\u200dB\u00adC\n":                  "A B C",
		"\ufeff# Bommed\n":                     "Bommed",
		"# \u00a0\u200b\n":                     "",
		"# Tab\there  and\r\n":                 "Tab here and",
		"# \U0001F469\u200d\U0001F4BB Board\n": "\U0001F469\u200d\U0001F4BB Board",
	}
	for text, want := range cases {
		if got := heading(text); got != want {
			t.Errorf("heading(%q) = %q, want %q", text, got, want)
		}
	}
}

// A "# " line inside a fenced code block is a shell comment, not the heading
// (f0/8e571e4).
func TestHeadingSkipsFencedCodeBlocks(t *testing.T) {
	cases := map[string]string{
		"Intro.\n\n```sh\n# install deps\n```\n\n# Real\n": "Real",
		"~~~\n# not this\n~~~\n# Real\n":                   "Real",
		"   ```\n# inside\n   ```\n# Real\n":               "Real",
		"```\n# a\n~~~\n# still inside\n```\n# Real\n":     "Real",
		"```sh\n# only in code\n```\n":                     "",
	}
	for text, want := range cases {
		if got := heading(text); got != want {
			t.Errorf("heading(%q) = %q, want %q", text, got, want)
		}
	}
}

// Citable is whether a Spec:/Plan: line can carry a file name: no whitespace
// and nothing unprintable (z0/c1969d8, n2/df3b1b9).
func TestCitable(t *testing.T) {
	for name, want := range map[string]bool{
		"2026-12-20-a-design.md": true,
		"my spec.md":             false,
		"tab\there.md":           false,
		"zero​width.md":          false,
		"nbsp x.md":              false,
		"ünïcode.md":             true,
	} {
		if got := Citable(name); got != want {
			t.Errorf("Citable(%q) = %v, want %v", name, got, want)
		}
	}
}
