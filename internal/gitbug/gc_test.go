package gitbug

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

// gcRepo opens a board repo with gc.auto set to auto, and records the git
// dirs runGC is called with.
func gcRepo(t *testing.T, auto string, looseIn17 int) (r *Repo, dir string, calls *[]string) {
	t.Helper()
	dir = testrepo.New(t)
	runGit(t, dir, "config", "tasker.storage", "board")
	runGit(t, dir, "config", "gc.auto", auto)
	d17 := filepath.Join(dir, ".git", "objects", "17")
	if err := os.MkdirAll(d17, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := range looseIn17 {
		name := strings.Repeat("0", 37) + strconv.Itoa(100+i)
		if err := os.WriteFile(filepath.Join(d17, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	calls = new([]string)
	t.Cleanup(SetGCForTest(func(gitDir string) error {
		*calls = append(*calls, gitDir)
		return nil
	}))
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r, dir, calls
}

func writeInScope(t *testing.T, r *Repo) (warning, err error) {
	t.Helper()
	if err := r.Begin(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Create("x", "", nil); err != nil {
		t.Fatal(err)
	}
	return r.End("tasker: x\n", true)
}

func TestCollectRunsGCPastTheThreshold(t *testing.T) {
	r, dir, calls := gcRepo(t, "256", 2)
	warning, err := writeInScope(t, r)
	if err != nil || warning != nil {
		t.Fatalf("End = %v, %v", warning, err)
	}
	want := filepath.Join(dir, ".git")
	if len(*calls) != 1 || (*calls)[0] != want {
		t.Errorf("runGC calls = %v, want one with %q", *calls, want)
	}
}

func TestCollectSkipsUnderTheThreshold(t *testing.T) {
	r, _, calls := gcRepo(t, "6700", 0)
	if _, err := writeInScope(t, r); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 0 {
		t.Errorf("runGC calls = %v, want none", *calls)
	}
}

func TestCollectNeverRunsWhenGCAutoIsZero(t *testing.T) {
	r, _, calls := gcRepo(t, "0", 50)
	if _, err := writeInScope(t, r); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 0 {
		t.Errorf("runGC calls = %v, want none", *calls)
	}
}

func TestCollectRunsAfterAWriteOutsideAScope(t *testing.T) {
	r, _, calls := gcRepo(t, "256", 2)
	if _, err := r.Create("x", "", nil); err != nil {
		t.Fatal(err)
	}
	if len(*calls) == 0 {
		t.Error("runGC was not called after a write outside a scope")
	}
}

func TestGCFailureIsAWarning(t *testing.T) {
	r, dir, _ := gcRepo(t, "256", 2)
	SetGCForTest(func(string) error { return errors.New("boom") })
	warning, err := writeInScope(t, r)
	if err != nil {
		t.Fatalf("End err = %v, want nil", err)
	}
	if warning == nil || !strings.Contains(warning.Error(), "boom") ||
		!strings.Contains(warning.Error(), "collecting loose objects") {
		t.Errorf("warning = %v, want it to carry boom", warning)
	}
	if got := runGit(t, dir, "rev-list", "--count", "refs/tasker/data"); got != "1" {
		t.Errorf("board has %s commits, want 1 (the squash)", got)
	}
}

func TestGCAutoReadsAsGitDoes(t *testing.T) {
	for _, tc := range []struct {
		name, config string
		want         int
	}{
		{"kilo", "[gc]\n\tauto = 6k\n", 6144},
		{"mega", "[gc]\n\tauto = 1m\n", 1048576},
		{"giga", "[gc]\n\tauto = 1g\n", 1073741824},
		{"zero", "[gc]\n\tauto = 0\n", 0},
		{"not a number", "[gc]\n\tauto = lots\n", defaultGCAuto},
		{"bare key", "[gc]\n\tauto\n", defaultGCAuto},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := testrepo.New(t)
			f, err := os.OpenFile(filepath.Join(dir, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0o644)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.WriteString("\n" + tc.config); err != nil {
				t.Fatal(err)
			}
			if err := f.Close(); err != nil {
				t.Fatal(err)
			}
			got, err := gcAuto(dir)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("gcAuto = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestCollectAtTheThreshold(t *testing.T) {
	r, dir, calls := gcRepo(t, "1k", 4)
	if err := r.board.collect(); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 0 {
		t.Fatalf("collect at the threshold ran gc: %v", *calls)
	}
	name := strings.Repeat("0", 37) + "999"
	if err := os.WriteFile(filepath.Join(dir, ".git", "objects", "17", name), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.board.collect(); err != nil {
		t.Fatal(err)
	}
	if len(*calls) != 1 {
		t.Fatalf("collect past the threshold ran gc %d times, want 1", len(*calls))
	}
}
