// Package superpowers reads a repository's superpowers specs and plans
// (docs/superpowers/{specs,plans}, with their done/ folders) and the
// "Spec:" / "Plan:" citations in task descriptions. It only reads: it never
// touches the board or writes a file. tasker upgrade uses it to bring files
// no task cites onto the board.
package superpowers

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/greendwin/tasker/internal/task"
)

// Doc is one spec or plan file.
type Doc struct {
	Name    string // base file name, e.g. "2026-12-19-release-ci.md"
	Heading string // text of the first "# " line, trimmed; "" when none
	Done    bool   // the file is under done/
	Spec    string // plans only: base name the **Spec:** line names; "" when none
}

// Docs is what Read found. Found is false when neither
// docs/superpowers/specs nor docs/superpowers/plans exists.
type Docs struct {
	Found        bool
	Specs, Plans []Doc // each sorted by Name; unfinished and done together
}

// Read reads <root>/docs/superpowers/{specs,plans}[/done]/*.md.
// A missing directory is not an error.
func Read(root string) (Docs, error) {
	base := filepath.Join(root, "docs", "superpowers")
	var d Docs
	var err error
	var found bool
	if d.Specs, found, err = readKind(filepath.Join(base, "specs"), false); err != nil {
		return Docs{}, err
	}
	d.Found = found
	if d.Plans, found, err = readKind(filepath.Join(base, "plans"), true); err != nil {
		return Docs{}, err
	}
	d.Found = d.Found || found
	return d, nil
}

// readKind reads dir and dir/done. found reports whether dir exists.
func readKind(dir string, plans bool) (docs []Doc, found bool, err error) {
	for _, sub := range []struct {
		path string
		done bool
	}{{dir, false}, {filepath.Join(dir, "done"), true}} {
		entries, err := os.ReadDir(sub.path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, false, err
		}
		if !sub.done {
			found = true
		}
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(e.Name(), ".md") {
				continue
			}
			text, err := os.ReadFile(filepath.Join(sub.path, e.Name()))
			if err != nil {
				return nil, false, err
			}
			doc := Doc{Name: e.Name(), Heading: heading(string(text)), Done: sub.done}
			if plans {
				if specs, _ := Citations(string(text)); len(specs) > 0 {
					doc.Spec = specs[0]
				}
			}
			docs = append(docs, doc)
		}
	}
	sort.SliceStable(docs, func(i, j int) bool {
		if docs[i].Done != docs[j].Done {
			return !docs[i].Done
		}
		return docs[i].Name < docs[j].Name
	})
	return docs, found, nil
}

// heading is the text of the first "# " line outside fenced code blocks, made a valid task title:
// every rune that is not printable (control characters, no-break and
// zero-width spaces, soft hyphens) becomes a space, runs of spaces become
// one, and the ends are trimmed. A leading byte-order mark is dropped.
func heading(text string) string {
	text = strings.TrimPrefix(text, "\ufeff")
	fence := ""
	for line := range strings.SplitSeq(text, "\n") {
		if f := fenceOf(line); f != "" && (fence == "" || f == fence) {
			// An opening fence, or the one that closes the open block.
			if fence == "" {
				fence = f
			} else {
				fence = ""
			}
			continue
		}
		if fence != "" {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "# "); ok {
			rs := []rune(rest)
			var b strings.Builder
			for i, r := range rs {
				if !unicode.IsPrint(r) && !task.JoinsAt(rs, i) {
					r = ' '
				}
				b.WriteRune(r)
			}
			return strings.Join(strings.Fields(b.String()), " ")
		}
	}
	return ""
}

// fenceOf is the fence a line opens or closes a code block with, "```" or
// "~~~", after at most three spaces; "" when it is not a fence.
func fenceOf(line string) string {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 {
		return ""
	}
	for _, f := range []string{"```", "~~~"} {
		if strings.HasPrefix(trimmed, f) {
			return f
		}
	}
	return ""
}

var citationPrefixes = []struct {
	prefix string
	spec   bool
}{
	{"**Spec:**", true}, {"**Plan:**", false}, {"Spec:", true}, {"Plan:", false},
}

// Citations returns the base names that description's "Spec:" and "Plan:"
// lines cite, in order of appearance, without duplicates. A citation line
// starts, after spaces, with Spec:, Plan:, **Spec:** or **Plan:**; what it
// cites is the path up to the first ".md", and only its base name counts, so
// a directory part (with / or \) and any "§…" after it are ignored.
func Citations(description string) (specs, plans []string) {
	for line := range strings.SplitSeq(description, "\n") {
		line = strings.TrimSpace(line)
		for _, p := range citationPrefixes {
			rest, ok := strings.CutPrefix(line, p.prefix)
			if !ok {
				continue
			}
			if name := citedName(rest); name != "" {
				if p.spec {
					specs = appendNew(specs, name)
				} else {
					plans = appendNew(plans, name)
				}
			}
			break
		}
	}
	return specs, plans
}

// citedName is the base name of the first path ending ".md" in s, or "".
// The name stops at a directory separator or at the Markdown around it
// (backticks, a link's brackets, angle brackets, quotes, emphasis).
func citedName(s string) string {
	i := strings.Index(s, ".md")
	if i < 0 {
		return ""
	}
	path := strings.TrimSpace(s[:i+len(".md")])
	if j := strings.LastIndexAny(path, "/\\`[(<\"'*"); j >= 0 {
		path = path[j+1:]
	}
	if path == ".md" || strings.ContainsAny(path, " \t") {
		return ""
	}
	return path
}

func appendNew(list []string, s string) []string {
	if slices.Contains(list, s) {
		return list
	}
	return append(list, s)
}

// Citable reports whether a Spec: or Plan: line can carry name: it has no
// whitespace and every rune is printable. tasker upgrade skips other files,
// since a task could neither cite them nor take their name in its title.
func Citable(name string) bool {
	for _, r := range name {
		if unicode.IsSpace(r) || !unicode.IsPrint(r) {
			return false
		}
	}
	return name != ""
}

var datePrefix = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}-`)

// Slug is name without a leading "YYYY-MM-DD-" and the ".md" suffix.
func Slug(name string) string {
	return datePrefix.ReplaceAllString(strings.TrimSuffix(name, ".md"), "")
}

var (
	designSuffix = regexp.MustCompile(`(?i)\s*[—–-]\s*design$`)
	planSuffix   = regexp.MustCompile(`(?i)\s*implementation plan$`)
)

// StoryTitle is a spec's story title: its heading minus a trailing
// " — design" (any dash, any case), or the slug when that leaves nothing.
func StoryTitle(d Doc) string {
	return orSlug(designSuffix.ReplaceAllString(d.Heading, ""), d)
}

// PlanTitle is a plan task's title: "plan: " and the plan's slug.
func PlanTitle(d Doc) string {
	return "plan: " + Slug(d.Name)
}

// PlanStoryTitle is the title of a story made from a plan alone: its heading
// minus " Implementation Plan" (any case), or the slug when that leaves
// nothing.
func PlanStoryTitle(d Doc) string {
	return orSlug(planSuffix.ReplaceAllString(d.Heading, ""), d)
}

func orSlug(title string, d Doc) string {
	if title = strings.TrimSpace(title); title != "" {
		return title
	}
	return Slug(d.Name)
}
