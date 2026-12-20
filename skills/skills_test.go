// Package skills holds the agent skills this repository ships
// (npx skills add greendwin/tasker installs each skills/<name>/ folder).
// It has no Go code: these tests keep the skills' shared pieces from drifting.
package skills

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// skillDirs is every folder directly under skills/, sorted.
func skillDirs(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, e.Name())
		}
	}
	return dirs
}

// read is the file at rel, relative to skills/.
func read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.FromSlash(rel))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// Every skill folder has a SKILL.md whose frontmatter names the folder and
// gives a description.
func TestSkillFrontmatter(t *testing.T) {
	dirs := skillDirs(t)
	for _, want := range []string{"prepare-plan", "finalize-plan"} {
		if !slices.Contains(dirs, want) {
			t.Errorf("no skills/%s folder (have %v)", want, dirs)
		}
	}
	for _, dir := range dirs {
		text := read(t, dir+"/SKILL.md")
		rest, ok := strings.CutPrefix(text, "---\n")
		front, _, closed := strings.Cut(rest, "\n---\n")
		if !ok || !closed {
			t.Errorf("%s/SKILL.md: no frontmatter between --- lines", dir)
			continue
		}
		lines := strings.Split(front, "\n")
		if !slices.Contains(lines, "name: "+dir) {
			t.Errorf("%s/SKILL.md: frontmatter has no %q line", dir, "name: "+dir)
		}
		described := false
		for _, l := range lines {
			if d, ok := strings.CutPrefix(l, "description: "); ok && strings.TrimSpace(d) != "" {
				described = true
			}
		}
		if !described {
			t.Errorf("%s/SKILL.md: frontmatter has no description", dir)
		}
	}
}

var mdLink = regexp.MustCompile(`\]\(([^)\s]+)\)`)

// A skill links only inside its own folder: npx skills add --skill installs
// one folder alone.
func TestSkillLinksStayInTheirFolder(t *testing.T) {
	for _, dir := range skillDirs(t) {
		files, err := filepath.Glob(filepath.Join(dir, "*.md"))
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			text, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range mdLink.FindAllStringSubmatch(string(text), -1) {
				target := m[1]
				if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "#") {
					continue
				}
				target, _, _ = strings.Cut(target, "#")
				if slices.Contains(strings.Split(target, "/"), "..") {
					t.Errorf("%s links outside its folder: %s", f, m[1])
					continue
				}
				if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(target))); err != nil {
					t.Errorf("%s links to a missing file: %s", f, m[1])
				}
			}
		}
	}
}

// prepare-plan and finalize-plan share one model, kept as identical copies.
func TestModelCopiesMatch(t *testing.T) {
	prepare, finalize := read(t, "prepare-plan/model.md"), read(t, "finalize-plan/model.md")
	if strings.TrimSpace(prepare) == "" {
		t.Error("prepare-plan/model.md is empty")
	}
	if prepare != finalize {
		t.Error("prepare-plan/model.md and finalize-plan/model.md differ: change both")
	}
	for _, dir := range []string{"prepare-plan", "finalize-plan"} {
		if !strings.Contains(read(t, dir+"/SKILL.md"), "](model.md)") {
			t.Errorf("%s/SKILL.md does not link model.md", dir)
		}
	}
}
