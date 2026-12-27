// Package dottasker reads mcp-tasker's old .tasker/ directory tree into plain
// structs. It mirrors the Python parser (references/mcp-tasker/src/tasker/parse.py)
// and never touches the board: turning the tree into tasks is the importer's job.
package dottasker

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/greendwin/tasker/internal/markdown"
	"github.com/greendwin/tasker/internal/task"
)

// Task is one task of the old tree, with its children in import order.
type Task struct {
	ID          string      // old id, e.g. "s01t02"
	Title       string      // as written after "# ", not yet checked
	Description string      // body without the title and "## Subtasks"; "" when none
	Status      task.Status // as recorded (front matter, or the checkbox of an inline task)
	Archived    bool        // the task's story lives under archive/
	// Path is the file the task was read from, slash-separated and relative to
	// the repo root; an inline task's is its parent's file.
	Path     string
	Children []*Task // in import order

	// order is the front-matter "order:" value, nil when unset. It only
	// matters while sorting siblings.
	order *int
}

// Tree is everything Read found under <root>/.tasker.
type Tree struct {
	Found bool     // <root>/.tasker exists
	Roots []*Task  // live and archived together, in import order
	Todo  []string // ids listed in .tasker/.todo, in file order; nil when absent
}

// ProblemsError lists every problem Read found, each "path: what". Read
// reports them all at once so the user can fix the tree in one pass.
type ProblemsError struct{ Problems []string }

// Error implements error.
func (e *ProblemsError) Error() string {
	return "tasker: .tasker/ cannot be imported:\n  " + strings.Join(e.Problems, "\n  ")
}

// Walk calls fn for t and all its descendants in pre-order; t itself has
// depth 0.
func (t *Task) Walk(fn func(t *Task, depth int)) {
	t.walk(fn, 0)
}

func (t *Task) walk(fn func(t *Task, depth int), depth int) {
	fn(t, depth)
	for _, c := range t.Children {
		c.walk(fn, depth+1)
	}
}

const (
	dirName      = ".tasker"
	archiveName  = "archive"
	extendedFile = "README.md"
	subtasksHead = "## Subtasks"
	reviewTag    = "**review** "
)

// Ids are s<digits>, then one t<two digits> group per nesting level.
const idPattern = `s\d+(?:t(?:\d{2})+)?`

var (
	// entryRe splits a file or directory name (without .md) into id and slug.
	entryRe = regexp.MustCompile(`^(` + idPattern + `)-(.+)$`)
	// taskLikeRe tells task entries from noise: only names starting with
	// s<digits> are looked at.
	taskLikeRe = regexp.MustCompile(`^s\d`)
	idRe       = regexp.MustCompile(`^` + idPattern + `$`)

	// The subtask lines: "- [c] [ID](target): Title" and "- [c] ID: Title",
	// each possibly wrapped in ~~ for a cancelled task.
	linkSubtaskRe = regexp.MustCompile(`^- \[(.)\] (?:~~)?\[(s\d+t(?:\d{2})+)\]\(([^)]+)\): (.+?)(?:~~)?$`)
	subtaskRe     = regexp.MustCompile(`^- \[(.)\] (?:~~)?(s\d+t(?:\d{2})+): (.+?)(?:~~)?$`)
)

// reader accumulates problems while it walks the tree.
type reader struct {
	problems []string
	seen     map[string]string // id -> path of its first appearance
}

func (r *reader) problem(p, format string, args ...any) {
	r.problems = append(r.problems, p+": "+fmt.Sprintf(format, args...))
}

// Read parses <root>/.tasker. A missing directory is not an error (Found is
// false). Everything is read before anything is returned: any problem yields
// a *ProblemsError and no partial tree.
func Read(root string) (Tree, error) {
	base := filepath.Join(root, dirName)
	info, err := os.Stat(base)
	if errors.Is(err, fs.ErrNotExist) {
		return Tree{}, nil
	}
	if err != nil {
		return Tree{}, &ProblemsError{Problems: []string{dirName + ": " + err.Error()}}
	}
	if !info.IsDir() {
		return Tree{}, &ProblemsError{Problems: []string{dirName + ": not a directory"}}
	}

	r := &reader{seen: map[string]string{}}
	tree := Tree{Found: true}
	tree.Roots = append(tree.Roots, r.readRoots(base, dirName, false)...)
	tree.Roots = append(tree.Roots, r.readRoots(filepath.Join(base, archiveName), dirName+"/"+archiveName, true)...)
	sortSiblings(tree.Roots, true)
	tree.Todo = r.readTodo(filepath.Join(base, ".todo"), dirName+"/.todo")

	if len(r.problems) > 0 {
		return Tree{}, &ProblemsError{Problems: r.problems}
	}
	return tree, nil
}

// readTodo returns the ids of .todo, nil when the file is absent.
func (r *reader) readTodo(abs, rel string) []string {
	data, err := os.ReadFile(abs)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		r.problem(rel, "%v", err)
		return nil
	}
	var ids []string
	for _, line := range strings.Split(normalize(data), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			ids = append(ids, line)
		}
	}
	return ids
}

// normalize turns CRLF into LF so Windows checkouts parse like Linux ones.
func normalize(data []byte) string {
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

// readRoots reads the story entries of one directory (.tasker/ or its
// archive/). Dotfiles, archive/ and names not starting with s<digits> are not
// tasks.
func (r *reader) readRoots(dir, rel string, archived bool) []*Task {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		r.problem(rel, "%v", err)
		return nil
	}
	var out []*Task
	for _, e := range entries {
		id, ok := r.entryID(e, rel)
		if !ok {
			continue
		}
		if strings.Contains(id, "t") {
			r.problem(path.Join(rel, e.Name()), "%s is not a story id", id)
			continue
		}
		if t := r.loadEntry(dir, rel, e, id, "", archived); t != nil {
			out = append(out, t)
		}
	}
	return out
}

// entryID extracts the task id from a directory entry. ok is false for
// entries that are not task entries; one that looks like a task but is
// malformed is also reported as a problem.
func (r *reader) entryID(e fs.DirEntry, rel string) (id string, ok bool) {
	name := e.Name()
	if !taskLikeRe.MatchString(name) {
		return "", false
	}
	if !e.IsDir() {
		if !strings.HasSuffix(name, ".md") {
			return "", false
		}
		name = strings.TrimSuffix(name, ".md")
	}
	m := entryRe.FindStringSubmatch(name)
	if m == nil {
		r.problem(path.Join(rel, e.Name()), "name is not <id>-<slug>")
		return "", false
	}
	return m[1], true
}

// loadEntry loads the task at a directory entry: a basic file, or an extended
// directory with README.md.
func (r *reader) loadEntry(dir, rel string, e fs.DirEntry, id, parentID string, archived bool) *Task {
	if !e.IsDir() {
		return r.loadTask(dir, rel, e.Name(), id, parentID, false, archived)
	}
	sub, subRel := filepath.Join(dir, e.Name()), path.Join(rel, e.Name())
	if _, err := os.Stat(filepath.Join(sub, extendedFile)); err != nil {
		r.problem(subRel, "missing %s", extendedFile)
		return nil
	}
	return r.loadTask(sub, subRel, extendedFile, id, parentID, true, archived)
}

// loadTask parses one task file (dir/file, reported as rel/file) and then its
// children. For an extended task dir is the task's own directory.
func (r *reader) loadTask(dir, rel, file, id, parentID string, extended, archived bool) *Task {
	relFile := path.Join(rel, file)
	data, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		r.problem(relFile, "%v", err)
		return nil
	}
	t, subs := r.parseFile(normalize(data), relFile, id)
	if t == nil || !r.register(t.ID, relFile) {
		return nil
	}
	t.Archived = archived
	if parentID != "" && !isChildID(parentID, id) {
		r.problem(relFile, "id %s does not extend its parent %s", id, parentID)
	}

	listed := map[string]bool{}
	for _, s := range subs {
		listed[s.id] = true
		if !isChildID(id, s.id) {
			r.problem(relFile, "subtask %s does not extend %s", s.id, id)
			continue
		}
		if s.target == "" {
			if r.register(s.id, relFile) {
				t.Children = append(t.Children, &Task{
					ID: s.id, Title: s.title, Status: s.status,
					Archived: archived, Path: relFile,
				})
			}
			continue
		}
		if !extended {
			r.problem(relFile, "subtask %s links %s, but only an extended task can link", s.id, s.target)
			continue
		}
		if c := r.loadLinked(dir, rel, relFile, s, id, archived); c != nil {
			t.Children = append(t.Children, c)
		}
	}

	if extended {
		t.Children = append(t.Children, r.loadStrays(dir, rel, id, listed, archived)...)
	}
	sortSiblings(t.Children, false)
	return t
}

// loadLinked loads the file or directory a link-form subtask points at,
// resolved inside the parent's directory dir.
func (r *reader) loadLinked(dir, rel, relFile string, s subtask, parentID string, archived bool) *Task {
	trimmed := strings.TrimSuffix(s.target, "/")
	if !filepath.IsLocal(filepath.FromSlash(trimmed)) {
		r.problem(relFile, "subtask %s links %s outside the task directory", s.id, s.target)
		return nil
	}
	abs := filepath.Join(dir, filepath.FromSlash(trimmed))
	info, err := os.Stat(abs)
	if err != nil {
		r.problem(relFile, "subtask %s links %s, which does not exist", s.id, s.target)
		return nil
	}
	isDir := strings.HasSuffix(s.target, "/")
	if isDir != info.IsDir() {
		kind := "file"
		if isDir {
			kind = "directory"
		}
		r.problem(relFile, "subtask %s links %s, which is not a %s", s.id, s.target, kind)
		return nil
	}

	name := path.Base(trimmed)
	if !isDir {
		name = strings.TrimSuffix(name, ".md")
	}
	if m := entryRe.FindStringSubmatch(name); m == nil || m[1] != s.id {
		r.problem(relFile, "subtask %s links %s, whose name does not start with that id", s.id, s.target)
		return nil
	}

	targetRel := path.Join(rel, trimmed)
	if !isDir {
		return r.loadTask(filepath.Dir(abs), path.Dir(targetRel), filepath.Base(abs), s.id, parentID, false, archived)
	}
	if _, err := os.Stat(filepath.Join(abs, extendedFile)); err != nil {
		r.problem(targetRel, "missing %s", extendedFile)
		return nil
	}
	return r.loadTask(abs, targetRel, extendedFile, s.id, parentID, true, archived)
}

// loadStrays loads the children in an extended directory that the subtask
// list does not link, in id order.
func (r *reader) loadStrays(dir, rel, parentID string, listed map[string]bool, archived bool) []*Task {
	entries, err := os.ReadDir(dir)
	if err != nil {
		r.problem(path.Join(rel, extendedFile), "%v", err)
		return nil
	}
	type stray struct {
		e  fs.DirEntry
		id string
	}
	var strays []stray
	for _, e := range entries {
		if id, ok := r.entryID(e, rel); ok && !listed[id] {
			strays = append(strays, stray{e, id})
		}
	}
	sort.SliceStable(strays, func(i, j int) bool { return idLess(strays[i].id, strays[j].id) })

	var out []*Task
	for _, s := range strays {
		if t := r.loadEntry(dir, rel, s.e, s.id, parentID, archived); t != nil {
			out = append(out, t)
		}
	}
	return out
}

// register records id as seen at p; it reports false (and files a problem)
// for a duplicate.
func (r *reader) register(id, p string) bool {
	if first, dup := r.seen[id]; dup {
		r.problem(p, "duplicate id %s (also in %s)", id, first)
		return false
	}
	r.seen[id] = p
	return true
}

// isChildID reports whether child is a direct child id of parent: s01 gives
// s01tNN, s01t02 gives s01t02NN.
func isChildID(parent, child string) bool {
	prefix := parent
	if !strings.Contains(parent, "t") {
		prefix += "t"
	}
	rest, ok := strings.CutPrefix(child, prefix)
	return ok && len(rest) == 2 && idRe.MatchString(child)
}

// subtask is one parsed line of "## Subtasks".
type subtask struct {
	id     string
	title  string
	status task.Status
	target string // link target; "" for an inline subtask
}

// parseFile parses a task file's front matter, title, description and
// subtask list. Problems are reported against relFile; a nil task means the
// file could not be used.
func (r *reader) parseFile(content, relFile, fileID string) (*Task, []subtask) {
	lines := strings.Split(content, "\n")
	if strings.TrimRight(lines[0], " \t") != "---" {
		r.problem(relFile, "missing front matter: the file must start with '---'")
		return nil, nil
	}
	end := -1
	for i := 1; i < len(lines); i++ {
		if strings.TrimRight(lines[i], " \t") == "---" {
			end = i
			break
		}
	}
	if end < 0 {
		r.problem(relFile, "unclosed front matter: missing closing '---'")
		return nil, nil
	}

	t := &Task{ID: fileID, Path: relFile, Status: task.StatusPending}
	ok := true
	for _, line := range lines[1:end] {
		if strings.TrimSpace(line) == "" {
			continue
		}
		key, val, _ := strings.Cut(line, ":")
		key, val = strings.TrimSpace(key), strings.TrimSpace(val)
		switch key {
		case "id":
			if val != fileID {
				r.problem(relFile, "front matter id %q differs from the file name's id %s", val, fileID)
				ok = false
			}
		case "status":
			st, err := task.ParseStatus(val)
			if err != nil {
				r.problem(relFile, "unknown status %q", val)
				ok = false
			}
			t.Status = st
		case "slug":
			// The slug is not kept: the importer has no use for it.
		case "order":
			n, err := strconv.Atoi(val)
			if err != nil {
				r.problem(relFile, "invalid order value %q", val)
				ok = false
			}
			t.order = &n
		default:
			r.problem(relFile, "unknown front matter key %q", key)
			ok = false
		}
	}

	body := lines[end+1:]
	for len(body) > 0 && strings.TrimSpace(body[0]) == "" {
		body = body[1:]
	}
	if len(body) == 0 {
		r.problem(relFile, "missing title after the front matter")
		return nil, nil
	}
	title, isTitle := strings.CutPrefix(body[0], "# ")
	if !isTitle {
		r.problem(relFile, "the title must be a '# Heading' line")
		return nil, nil
	}
	t.Title = strings.TrimSpace(title)

	// Split the rest at "## " lines: the lead block, then one section per
	// heading. "## Subtasks" is the subtask list; the rest is the description.
	// Unlike parse.py, a "## " line quoted in a code block is no heading.
	type section struct {
		heading string
		lines   []string
	}
	secs := []section{{}}
	fenced := markdown.Fenced(body[1:])
	for i, line := range body[1:] {
		if !fenced[i] && strings.HasPrefix(line, "## ") {
			secs = append(secs, section{heading: line})
			continue
		}
		last := &secs[len(secs)-1]
		last.lines = append(last.lines, line)
	}

	var parts []string
	var subs []subtask
	for _, s := range secs {
		if s.heading == subtasksHead {
			for _, line := range s.lines {
				if strings.TrimSpace(line) == "" {
					continue
				}
				st, err := parseSubtaskLine(line)
				if err != nil {
					r.problem(relFile, "%v", err)
					ok = false
					continue
				}
				subs = append(subs, st)
			}
			continue
		}
		block := s.lines
		if s.heading != "" {
			block = append([]string{s.heading}, block...)
		}
		if text := trimBlank(block); len(text) > 0 {
			parts = append(parts, strings.Join(text, "\n"))
		}
	}
	t.Description = strings.Join(parts, "\n\n")

	if !ok {
		return nil, nil
	}
	return t, subs
}

// trimBlank drops blank lines at both ends.
func trimBlank(lines []string) []string {
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

// parseSubtaskLine parses a link-form or inline-form subtask line.
func parseSubtaskLine(line string) (subtask, error) {
	var box, id, target, title string
	if m := linkSubtaskRe.FindStringSubmatch(line); m != nil {
		box, id, target, title = m[1], m[2], m[3], m[4]
	} else if m := subtaskRe.FindStringSubmatch(line); m != nil {
		box, id, title = m[1], m[2], m[3]
	} else {
		return subtask{}, fmt.Errorf("invalid line in '## Subtasks': %q", line)
	}

	var st task.Status
	switch box {
	case " ":
		st = task.StatusPending
	case "~":
		st = task.StatusInProgress
	case "x":
		st = task.StatusDone
	default:
		return subtask{}, fmt.Errorf("unknown checkbox [%s] in '## Subtasks': %q", box, line)
	}

	cancelled := strings.Contains(line, "~~")
	if cancelled {
		st = task.StatusCancelled
	} else if st == task.StatusInProgress && strings.HasPrefix(title, reviewTag) {
		st = task.StatusInReview
	}
	title = strings.TrimPrefix(title, reviewTag)
	if cancelled {
		// Legacy "ID: ~~Title~~" puts the markers on the title only.
		title = strings.TrimPrefix(title, "~~")
		title = strings.TrimSuffix(title, "~~")
	}
	return subtask{id: id, title: strings.TrimSpace(title), status: st, target: target}, nil
}

// sortSiblings puts siblings with an order: first, ascending; the sort is
// stable, so the rest keep their incoming order. Roots (byID) tie-break on
// the numeric id, since they have no list to inherit an order from.
func sortSiblings(ts []*Task, byID bool) {
	sort.SliceStable(ts, func(i, j int) bool {
		a, b := ts[i], ts[j]
		switch {
		case a.order != nil && b.order != nil && *a.order != *b.order:
			return *a.order < *b.order
		case a.order != nil && b.order == nil:
			return true
		case a.order == nil && b.order != nil:
			return false
		}
		return byID && idLess(a.ID, b.ID)
	})
}

// idLess compares ids by their numeric parts, so s9 sorts before s10.
func idLess(a, b string) bool {
	x, y := idNumbers(a), idNumbers(b)
	for i := 0; i < len(x) && i < len(y); i++ {
		if x[i] != y[i] {
			return x[i] < y[i]
		}
	}
	return len(x) < len(y)
}

// idNumbers splits an id into the story number and one number per t-level.
func idNumbers(id string) []int {
	story, levels, _ := strings.Cut(id[1:], "t")
	n, _ := strconv.Atoi(story)
	out := []int{n}
	for i := 0; i+2 <= len(levels); i += 2 {
		n, _ := strconv.Atoi(levels[i : i+2])
		out = append(out, n)
	}
	return out
}
