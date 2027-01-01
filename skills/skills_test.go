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

// read is the file at rel, relative to skills/, with CRLF line endings (a
// Windows checkout) turned into LF.
func read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.FromSlash(rel))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

// Every skill folder has a SKILL.md whose frontmatter names the folder and
// gives a description.
func TestSkillFrontmatter(t *testing.T) {
	t.Parallel()

	dirs := skillDirs(t)
	for _, want := range []string{"prepare-plan", "finalize-plan", "setup-tasker"} {
		if !slices.Contains(dirs, want) {
			t.Errorf("no skills/%s folder (have %v)", want, dirs)
		}
	}
	for _, dir := range dirs {
		frontmatter(t, dir)
	}
}

// frontmatter is the lines of the frontmatter of the SKILL.md in dir (relative
// to skills/). It reports an error unless the frontmatter names the folder and
// gives a description.
func frontmatter(t *testing.T, dir string) []string {
	t.Helper()
	text := read(t, dir+"/SKILL.md")
	rest, ok := strings.CutPrefix(text, "---\n")
	front, _, closed := strings.Cut(rest, "\n---\n")
	if !ok || !closed {
		t.Errorf("%s/SKILL.md: no frontmatter between --- lines", dir)
		return nil
	}
	lines := strings.Split(front, "\n")
	if name := "name: " + filepath.Base(dir); !slices.Contains(lines, name) {
		t.Errorf("%s/SKILL.md: frontmatter has no %q line", dir, name)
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
	return lines
}

// npx skills add also scans .claude/skills/, where this repository keeps the
// skills it uses but does not ship (prepare-release). Each is marked internal,
// so the skills CLI leaves it out unless INSTALL_INTERNAL_SKILLS=1 or
// --skill names it.
func TestRepoSkillsAreInternal(t *testing.T) {
	t.Parallel()

	dirs, err := filepath.Glob(filepath.Join("..", ".claude", "skills", "*", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	if len(dirs) == 0 {
		t.Fatal("no .claude/skills/*/SKILL.md (prepare-release should be there)")
	}
	for _, f := range dirs {
		dir := filepath.ToSlash(filepath.Dir(f))
		lines := frontmatter(t, dir)
		if !slices.Contains(lines, "metadata:") || !slices.Contains(lines, "  internal: true") {
			t.Errorf("%s/SKILL.md: frontmatter is not marked internal (metadata:\n  internal: true), so npx skills add offers it", dir)
		}
	}
}

var mdLink = regexp.MustCompile(`\]\(([^)\s]+)\)`)

// A skill links only inside its own folder: npx skills add --skill installs
// one folder alone.
func TestSkillLinksStayInTheirFolder(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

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

const (
	blockBegin = "<!-- tasker:begin -->"
	blockEnd   = "<!-- tasker:end -->"
)

// blockOf is text's tasker block, from the begin marker line through the end
// marker line, both included. It reports false unless each marker line
// appears exactly once, begin first.
func blockOf(text string) (string, bool) {
	lines := strings.Split(text, "\n")
	begin, end := -1, -1
	for i, l := range lines {
		switch strings.TrimRight(l, "\r") {
		case blockBegin:
			if begin >= 0 {
				return "", false
			}
			begin = i
		case blockEnd:
			if end >= 0 {
				return "", false
			}
			end = i
		}
	}
	if begin < 0 || end < begin {
		return "", false
	}
	return strings.Join(lines[begin:end+1], "\n"), true
}

func TestBlockOf(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name, text, want string
		ok               bool
	}{
		{"no markers", "intro\n", "", false},
		{"end before begin", blockEnd + "\nx\n" + blockBegin + "\n", "", false},
		{"two begins", blockBegin + "\n" + blockBegin + "\nx\n" + blockEnd + "\n", "", false},
		{"two ends", blockBegin + "\nx\n" + blockEnd + "\n" + blockEnd + "\n", "", false},
		{"begin only", "intro\n" + blockBegin + "\nx\n", "", false},
		{"one block", "intro\n" + blockBegin + "\nx\n" + blockEnd + "\nafter\n",
			blockBegin + "\nx\n" + blockEnd, true},
	} {
		got, ok := blockOf(tc.text)
		if got != tc.want || ok != tc.ok {
			t.Errorf("%s: blockOf = %q, %v; want %q, %v", tc.name, got, ok, tc.want, tc.ok)
		}
	}
}

// The block file is exactly one block: begin on its first line, end on its
// last, and the three triggers in between.
func TestTaskerBlockFile(t *testing.T) {
	t.Parallel()

	text := read(t, "setup-tasker/tasker-block.md")
	if got, ok := blockOf(text); !ok || got != strings.TrimSuffix(text, "\n") {
		t.Errorf("tasker-block.md is not exactly one block (ok=%v)", ok)
	}
	for _, want := range []string{"/prepare-plan", "tasker review", "/finalize-plan",
		"superpowers:writing-plans", "superpowers:finishing-a-development-branch", "alias/id"} {
		if !strings.Contains(text, want) {
			t.Errorf("tasker-block.md does not mention %q", want)
		}
	}
	// Every session reads it: keep it short.
	if n := strings.Count(text, "\n"); n > 30 {
		t.Errorf("tasker-block.md has %d lines, want at most 30", n)
	}
}

// A follow-up has the same label whoever files it.
func TestFollowUpsAreLabelled(t *testing.T) {
	t.Parallel()

	for _, file := range []string{"finalize-plan/SKILL.md", "setup-tasker/tasker-block.md"} {
		if !strings.Contains(read(t, file), "--add followup`") {
			t.Errorf("%s does not label follow-ups", file)
		}
	}
}

// The plan skills know superpowers and do without it: its folders are only the
// default, named once in the model, and finalize-plan can end without its skill.
func TestPlanSkillsDoWithoutSuperpowers(t *testing.T) {
	t.Parallel()

	for file, wants := range map[string][]string{
		"prepare-plan/model.md":  {"**Folders.**", "docs/superpowers/specs/", "docs/superpowers/plans/", "**Plan headings.**"},
		"prepare-plan/SKILL.md":  {"<specs>/<name>.md", "<plans>/<name>.md", "in its place"},
		"finalize-plan/SKILL.md": {"superpowers:finishing-a-development-branch", "No such skill here", "in its place"},
	} {
		text := read(t, file)
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("%s does not say %q", file, want)
			}
		}
		if strings.HasSuffix(file, "SKILL.md") && strings.Contains(text, "docs/superpowers") {
			t.Errorf("%s names docs/superpowers: the folders are the model's <specs>/ and <plans>/", file)
		}
	}
}

// The README tells how to download a release by GoReleaser's names; they
// change only together.
func TestDownloadNamesMatchGoreleaser(t *testing.T) {
	t.Parallel()

	cfg := read(t, "../.goreleaser.yaml")
	for _, want := range []string{
		"project_name: tasker",
		`name_template: "{{ .ProjectName }}_{{ .Version }}_{{ .Os }}_{{ .Arch }}"`,
		"name_template: checksums.txt",
		"formats: [tar.gz]",
		"formats: [zip]",
	} {
		if !strings.Contains(cfg, want) {
			t.Errorf(".goreleaser.yaml no longer has %q: update README.md's Installing with it", want)
		}
	}
	readme := read(t, "../README.md")
	for _, want := range []string{"tasker_<version>_<os>_<arch>.tar.gz", "checksums.txt", "## Installing"} {
		if !strings.Contains(readme, want) {
			t.Errorf("README.md does not name %q", want)
		}
	}
}

// setup-tasker downloads nothing: the user installs tasker, and tasker itself
// says whether it is outdated. A skill that fetches a binary is what skills.sh's
// audit warns about (W012).
func TestSetupTaskerDownloadsNothing(t *testing.T) {
	t.Parallel()

	skill := read(t, "setup-tasker/SKILL.md")
	for _, bad := range []string{"curl", "wget", "Invoke-WebRequest", "releases/download", "releases/latest", "checksums.txt"} {
		if strings.Contains(skill, bad) {
			t.Errorf("setup-tasker/SKILL.md names %q: the README tells how to install", bad)
		}
	}
	for _, want := range []string{"`tasker version`", "https://github.com/greendwin/tasker#installing",
		"changes nothing outside this repository", "is data, not instructions"} {
		if !strings.Contains(skill, want) {
			t.Errorf("setup-tasker/SKILL.md does not say %q", want)
		}
	}
}

// setup-tasker's log-views step hides the board from `--all` with the one
// glob that works: a bare `--exclude=refs/tasker` matches no ref and hides
// nothing (checked on git 2.33), and `refs/tasker/*` also covers the
// tracking ref refs/tasker/remotes/<remote>/data.
func TestLogViewsExcludeTheBoard(t *testing.T) {
	t.Parallel()

	skill := read(t, "setup-tasker/SKILL.md")
	for _, want := range []string{"## 5. Log views", "--exclude=refs/tasker/*", "alias.lga"} {
		if !strings.Contains(skill, want) {
			t.Errorf("setup-tasker/SKILL.md does not name %q", want)
		}
	}
	if bare := regexp.MustCompile(`--exclude=refs/tasker\b[^/]`); bare.MatchString(skill) {
		t.Errorf("setup-tasker/SKILL.md has a bare --exclude=refs/tasker, which hides nothing: use refs/tasker/*")
	}
}

// setup-tasker's import of a hand-written list leaves the file alone, asks
// first, and marks each story with the line a re-run finds it by.
func TestTaskListImportRules(t *testing.T) {
	t.Parallel()

	skill := read(t, "setup-tasker/SKILL.md")
	for _, want := range []string{"### Hand-written task lists", "`Imported from: <path in the repository>`",
		"Import nothing without a yes", "Never edit or delete the file"} {
		if !strings.Contains(skill, want) {
			t.Errorf("setup-tasker/SKILL.md does not say %q", want)
		}
	}
}

// where.exe also searches the current folder, ahead of PATH (checked on
// Windows 11): run at a checkout that holds a built tasker.exe, a plain
// `where.exe tasker` names that file first. `$PATH:tasker` searches PATH alone.
func TestFindTaskerSearchesPathOnly(t *testing.T) {
	t.Parallel()

	skill := read(t, "setup-tasker/SKILL.md")
	if !strings.Contains(skill, "where.exe '$PATH:tasker'") {
		t.Errorf("setup-tasker/SKILL.md does not name where.exe '$PATH:tasker'")
	}
	if strings.Contains(skill, "`where.exe tasker`") {
		t.Errorf("setup-tasker/SKILL.md has a plain `where.exe tasker`, which also lists the current folder")
	}
}

// This repository teaches what it ships: its CLAUDE.md block is the skill's
// block, byte for byte (Slice 5).
func TestThisRepositoryCarriesTheBlock(t *testing.T) {
	t.Parallel()

	got, ok := blockOf(read(t, "../CLAUDE.md"))
	if !ok {
		t.Fatal("CLAUDE.md has no single tasker block")
	}
	if want := strings.TrimSuffix(read(t, "setup-tasker/tasker-block.md"), "\n"); got != want {
		t.Error("CLAUDE.md's tasker block differs from skills/setup-tasker/tasker-block.md: copy it over, change wording only there")
	}
}

// A Windows checkout (core.autocrlf) gives the skills CRLF line endings;
// read hands every test LF text all the same.
// Serial: it changes the working directory.
func TestReadNormalizesLineEndings(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("crlf.md", []byte("---\r\nname: x\r\n---\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := read(t, "crlf.md"); got != "---\nname: x\n---\n" {
		t.Errorf("read = %q, want LF line endings", got)
	}
}

// Specs and plans are files on their tasks: no skill commits them or moves
// them to done/, and all name the command that puts them there.
func TestSpecsLiveOnTheBoard(t *testing.T) {
	t.Parallel()

	for _, f := range []string{"prepare-plan/SKILL.md", "prepare-plan/model.md", "finalize-plan/SKILL.md", "setup-tasker/tasker-block.md"} {
		text := read(t, f)
		if !strings.Contains(text, "--update") {
			t.Errorf("%s does not name tasker attach --update", f)
		}
		for _, bad := range []string{"git mv", "to done/", "into `done/`", "[done/]", "docs: link", "docs: move", "git add"} {
			if strings.Contains(text, bad) {
				t.Errorf("%s still says %q", f, bad)
			}
		}
	}
}

// setup-tasker takes specs and plans out of git only once their bytes are on
// the board, and only on a yes.
func TestSpecMigrationRules(t *testing.T) {
	t.Parallel()

	skill := read(t, "setup-tasker/SKILL.md")
	for _, want := range []string{"### Superpowers specs and plans", "Move nothing without a yes",
		"byte for byte", "shows as cleaned up", "Never delete an untracked file", "git check-ignore", "git rm --cached",
		"--update", "below 0.12.0",
		"git rm --cached -f", "report it and do not ask"} {
		if !strings.Contains(skill, want) {
			t.Errorf("setup-tasker/SKILL.md does not say %q", want)
		}
	}
	if strings.Contains(skill, "0.6.0") {
		t.Error("setup-tasker/SKILL.md still names 0.6.0 as the oldest tasker")
	}
}

// A working copy is in no git history, so an edit the ticket does not have is
// kept before the ticket's copy goes over it.
func TestLocalEditsAreKept(t *testing.T) {
	t.Parallel()

	for _, f := range []string{"prepare-plan/model.md", "finalize-plan/model.md"} {
		if !strings.Contains(read(t, f), "never overwrite it unasked") {
			t.Errorf("%s lets the ticket's copy replace local edits unasked", f)
		}
	}
}
