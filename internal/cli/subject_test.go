package cli_test

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

// TestEachWritingCommandIsOneCommitWithItsSubject: every command that writes
// is one board commit whose subject render.Summary spells out.
func TestEachWritingCommandIsOneCommitWithItsSubject(t *testing.T) {
	t.Parallel()

	// seed is a story with two tasks under it, and a category.
	type seed struct{ story, one, two string }
	// Each case returns the command's arguments and, from its output, the
	// subject it must write.
	cases := []struct {
		name string
		cmd  func(t *testing.T, dir string, s seed) ([]string, func(out string) string)
	}{
		{"new", func(t *testing.T, dir string, s seed) ([]string, func(string) string) {
			return []string{"new", "Fresh"}, func(out string) string {
				return `tasker: new ` + headerRef(t, dir, refOf(t, out, "created")) + ` "Fresh"`
			}
		}},
		{"add", func(t *testing.T, dir string, s seed) ([]string, func(string) string) {
			return []string{"add", s.story, "Sub"}, func(out string) string {
				return `tasker: new ` + headerRef(t, dir, refOf(t, out, "added")) + ` "Sub" under ` + headerRef(t, dir, s.story)
			}
		}},
		{"edit", func(t *testing.T, dir string, s seed) ([]string, func(string) string) {
			return []string{"edit", s.one, "--title", "Renamed"}, func(string) string {
				return "tasker: edit " + headerRef(t, dir, s.one)
			}
		}},
		{"move", func(t *testing.T, dir string, s seed) ([]string, func(string) string) {
			return []string{"move", s.two, "--parent", s.one}, func(string) string {
				return "tasker: move " + headerRef(t, dir, s.two) + " under " + headerRef(t, dir, s.one)
			}
		}},
		{"move --delete", func(t *testing.T, dir string, s seed) ([]string, func(string) string) {
			ref := headerRef(t, dir, s.two)
			return []string{"move", "--delete", s.two}, func(string) string { return "tasker: delete " + ref }
		}},
		{"order", func(t *testing.T, dir string, s seed) ([]string, func(string) string) {
			return []string{"order", s.two, s.one}, func(string) string {
				return "tasker: order " + headerRef(t, dir, s.one) + " after " + headerRef(t, dir, s.two)
			}
		}},
		{"order --front", func(t *testing.T, dir string, s seed) ([]string, func(string) string) {
			return []string{"order", "--front", s.two}, func(string) string {
				return "tasker: order " + headerRef(t, dir, s.two) + " first"
			}
		}},
		{"cat new", func(t *testing.T, dir string, s seed) ([]string, func(string) string) {
			return []string{"cat", "new", "fresh"}, func(string) string { return "tasker: cat new fresh" }
		}},
		{"cat rename", func(t *testing.T, dir string, s seed) ([]string, func(string) string) {
			return []string{"cat", "rename", "work", "play"}, func(string) string { return "tasker: cat rename work play" }
		}},
		{"cat rm", func(t *testing.T, dir string, s seed) ([]string, func(string) string) {
			mustRun(t, dir, "cat", "new", "spare")
			return []string{"cat", "rm", "spare"}, func(string) string { return "tasker: cat rm spare" }
		}},
		{"category order", func(t *testing.T, dir string, s seed) ([]string, func(string) string) {
			mustRun(t, dir, "cat", "new", "later")
			return []string{"order", "later", "work"}, func(string) string { return "tasker: order work after later" }
		}},
	}
	for _, v := range []string{"start", "review", "done", "cancel"} {
		cases = append(cases, struct {
			name string
			cmd  func(t *testing.T, dir string, s seed) ([]string, func(string) string)
		}{v, func(t *testing.T, dir string, s seed) ([]string, func(string) string) {
			return []string{v, s.one}, func(string) string { return "tasker: " + v + " " + headerRef(t, dir, s.one) }
		}})
	}
	cases = append(cases, struct {
		name string
		cmd  func(t *testing.T, dir string, s seed) ([]string, func(string) string)
	}{"reset", func(t *testing.T, dir string, s seed) ([]string, func(string) string) {
		mustRun(t, dir, "start", s.one)
		return []string{"reset", s.one}, func(string) string { return "tasker: reset " + headerRef(t, dir, s.one) }
	}})

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			dir := testrepo.New(t)
			mustRun(t, dir, "cat", "new", "work")
			var s seed
			s.story = refOf(t, mustRun(t, dir, "new", "Story", "--cat", "work"), "created")
			s.one = refOf(t, mustRun(t, dir, "add", s.story, "One"), "added")
			s.two = refOf(t, mustRun(t, dir, "add", s.story, "Two"), "added")

			args, want := tc.cmd(t, dir, s)
			before := boardSubjects(t, dir)
			out := mustRun(t, dir, args...)
			requireOneCommit(t, dir, before, want(out))
			if t.Failed() {
				t.Logf("output:\n%s", strings.TrimSpace(out))
			}
		})
	}
}
