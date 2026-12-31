package cli_test

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/cli"
	"github.com/greendwin/tasker/internal/testrepo"
)

// gitOut is the output of git in dir.
func gitOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

func TestCleanupReportWritesNothing(t *testing.T) {
	t.Parallel()

	dir, _ := withFiles(t, "a.png", "b.png")
	// An address that cannot be reached: the report must not try.
	gitOut(t, dir, "remote", "add", "origin", "ssh://nobody@127.0.0.1:1/nowhere.git")
	before := gitOut(t, dir, "for-each-ref")

	out, errOut, code := run(t, dir, "cleanup")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	for _, want := range []string{"Board history", "Files ", "  png ", "Largest\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("report lacks %q:\n%s", want, out)
		}
	}
	if after := gitOut(t, dir, "for-each-ref"); after != before {
		t.Errorf("refs changed from\n%s\nto\n%s", before, after)
	}

}

func TestCleanupReportEmptyRepository(t *testing.T) {
	t.Parallel()

	out, errOut, code := run(t, testrepo.New(t), "cleanup")
	if code != 0 || errOut != "" || !strings.HasPrefix(out, "Board history   0.0 MB   cannot be freed\n\nNo files on the board.") {
		t.Errorf("exit %d, stderr %q, stdout:\n%s", code, errOut, out)
	}
}

func TestCleanupReportWithAnUnreadableTicket(t *testing.T) {
	t.Parallel()

	dir, ref := withFiles(t, "a.png")
	mustRun(t, dir, "files", ref, "--remove", "1") // its data stays here, named by no ticket
	other := refOf(t, mustRun(t, dir, "new", "B"), "created")
	testrepo.Damage(t, dir, resolveTask(t, boardOf(t, dir), other).ID)

	out, errOut, code := run(t, dir, "cleanup")
	if code != 0 {
		t.Fatalf("exit %d\n%s", code, errOut)
	}
	if !strings.Contains(errOut, "cannot be read") {
		t.Errorf("stderr = %q, want the warning about the ticket", errOut)
	}
	if !strings.Contains(out, "On no task   1 file,") || !strings.Contains(out, "1 task this tasker cannot read might name them") {
		t.Errorf("no report:\n%s", out)
	}
}

func TestCleanupReportNamesAMachineOnlyWithARemote(t *testing.T) {
	t.Parallel()

	dir, ref := withFiles(t, "a.png")
	mustRun(t, dir, "files", ref, "--remove", "1")
	// A section without a url, as a global remote.origin.tagopt makes, is no remote.
	gitOut(t, dir, "config", "remote.origin.tagopt", "--no-tags")
	out := mustRun(t, dir, "cleanup")
	if !strings.Contains(out, "tasker cleanup --unused\n") || strings.Contains(out, "(on this machine)") {
		t.Errorf("without a remote:\n%s", out)
	}
	gitOut(t, dir, "remote", "add", "up", "ssh://nobody@127.0.0.1:1/nowhere.git")
	if out := mustRun(t, dir, "cleanup"); !strings.Contains(out, "tasker cleanup --unused (on this machine)\n") {
		t.Errorf("with a remote:\n%s", out)
	}
}

// answered is tasker run with answer typed at a terminal.
func answered(t *testing.T, dir string, answer io.Reader, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = cli.RunOnTerminals(append(args, "--color=never"), answer, &out, &errOut, dir, true, true)
	return out.String(), errOut.String(), code
}

// hashOn is the hash of file number of the task ref.
func hashOn(t *testing.T, dir, ref string, number int) string {
	t.Helper()
	f, ok := resolveTask(t, boardOf(t, dir), ref).FileNumbered(number)
	if !ok {
		t.Fatalf("%s has no file %d", ref, number)
	}
	return f.Hash
}

// unchanged checks that fn moves no ref of the repository.
func unchanged(t *testing.T, dir, what string, fn func()) {
	t.Helper()
	before := gitOut(t, dir, "for-each-ref")
	fn()
	if after := gitOut(t, dir, "for-each-ref"); after != before {
		t.Errorf("%s: refs changed from\n%s\nto\n%s", what, before, after)
	}
}

func fileIsHeld(t *testing.T, dir, hash string) bool {
	t.Helper()
	return gitOut(t, dir, "for-each-ref", "refs/tasker/files/"+hash) != ""
}

func TestCleanupAsks(t *testing.T) {
	t.Parallel()

	dir, ref := withFiles(t, "a.png", "b\x1b[31m.png")
	other := refOf(t, mustRun(t, dir, "new", "B"), "created")
	one, two := hashOn(t, dir, ref, 1), hashOn(t, dir, ref, 2)
	full := func(ref string) string { return ref + "/" + resolveTask(t, boardOf(t, dir), ref).ID[:7] }

	for _, answer := range []string{"", "\n", "n\n", "yep\n", "y"} {
		unchanged(t, dir, "answer "+answer, func() {
			out, errOut, code := answered(t, dir, strings.NewReader(answer), "cleanup", one, two)
			if code == 0 || errOut != "" || !strings.HasSuffix(out, "Nothing was cleaned up.\n") {
				t.Errorf("answer %q: exit %d, stderr %q, stdout:\n%s", answer, code, errOut, out)
			}
			for _, want := range []string{
				"  " + one[:7] + "  a.png ", "  " + two[:7] + "  b", " KB  " + full(ref) + " (open)\n",
				"\n2 files, 0.1 MB\nThis cannot be undone.\n", "[y/N] ",
			} {
				if !strings.Contains(out, want) {
					t.Errorf("answer %q: no %q in:\n%s", answer, want, out)
				}
			}
			if strings.Contains(out, "\x1b") {
				t.Errorf("a control character of a name got out: %q", out)
			}
		})
	}

	out, errOut, code := answered(t, dir, strings.NewReader("y\n"), "cleanup", one[:6])
	if code != 0 || errOut != "" || !strings.Contains(out, "Cleaned up 1 file") || fileIsHeld(t, dir, one) || !fileIsHeld(t, dir, two) {
		t.Errorf("y: exit %d, stderr %q, stdout:\n%s", code, errOut, out)
	}
	if out := mustRun(t, dir, "journal", ref); !strings.Contains(out, "file 1 cleaned up") {
		t.Errorf("journal:\n%s", out)
	}
	mustRun(t, dir, "done", ref, other)
	out, _, code = answered(t, dir, strings.NewReader(" YES \r\n"), "cleanup", two)
	if code != 0 || strings.Contains(out, "(open)") || fileIsHeld(t, dir, two) {
		t.Errorf("YES: exit %d, stdout:\n%s", code, out)
	}
}

// whenRead runs fn when the answer is asked for, then gives it.
type whenRead struct {
	fn func()
	io.Reader
}

func (w *whenRead) Read(p []byte) (int, error) {
	if w.fn != nil {
		w.fn()
		w.fn = nil
	}
	return w.Reader.Read(p)
}

// Others can work while the question waits, and what they changed stays.
func TestCleanupChecksAgainAfterTheQuestion(t *testing.T) {
	t.Parallel()

	dir, ref := withFiles(t, "a.png", "b.png")
	one, two := hashOn(t, dir, ref, 1), hashOn(t, dir, ref, 2)
	answer := &whenRead{Reader: strings.NewReader("y\n"), fn: func() { mustRun(t, dir, "files", ref, "--remove", "2") }}
	out, errOut, code := answered(t, dir, answer, "cleanup", one, two)
	if code != 0 || errOut != "" || fileIsHeld(t, dir, one) || !fileIsHeld(t, dir, two) {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
	for _, want := range []string{"Cleaned up 1 file, ", "1 file stays, as its tasks changed meanwhile:\n  " + two[:7] + "  b.png\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}

	// With nothing left to do it is a failure.
	dir, ref = withFiles(t, "a.png")
	one = hashOn(t, dir, ref, 1)
	answer = &whenRead{Reader: strings.NewReader("y\n"), fn: func() { mustRun(t, dir, "done", ref) }}
	out, _, code = answered(t, dir, answer, "cleanup", one)
	if code == 0 || !fileIsHeld(t, dir, one) || strings.Contains(out, "Cleaned up") || !strings.HasSuffix(out, "Nothing was cleaned up.\n") {
		t.Errorf("exit %d, stdout:\n%s", code, out)
	}
}

func TestCleanupWithoutTerminal(t *testing.T) {
	t.Parallel()

	const refusal = "tasker: not on a terminal: use --yes to clean these up\n"
	dir, ref := withFiles(t, "a.png")
	hash := hashOn(t, dir, ref, 1)
	for _, tc := range []struct {
		name          string
		stdin, stdout bool
	}{{"piped", false, false}, {"stdin piped", false, true}, {"stdout piped", true, false}} {
		unchanged(t, dir, tc.name, func() {
			var out, errOut bytes.Buffer
			code := cli.RunOnTerminals([]string{"--color=never", "cleanup", hash}, strings.NewReader("y\n"), &out, &errOut, dir, tc.stdin, tc.stdout)
			if code == 0 || errOut.String() != refusal || !strings.Contains(out.String(), hash[:7]+"  a.png") {
				t.Errorf("%s: exit %d, stderr %q, stdout:\n%s", tc.name, code, errOut.String(), out.String())
			}
		})
	}
	out, errOut, code := run(t, dir, "cleanup", hash, "--yes")
	if code != 0 || errOut != "" || strings.Contains(out, "[y/N]") || !strings.Contains(out, hash[:7]+"  a.png") || fileIsHeld(t, dir, hash) {
		t.Errorf("--yes: exit %d, stderr %q, stdout:\n%s", code, errOut, out)
	}
}

func TestCleanupFlags(t *testing.T) {
	t.Parallel()

	dir, ref := withFiles(t, "a.PNG", "b.log", "c.md")
	hash := hashOn(t, dir, ref, 1)
	mustRun(t, dir, "done", ref)
	unchanged(t, dir, "wrong flags", func() {
		for _, tc := range []struct {
			args []string
			want string
		}{
			{[]string{"--closed"}, "--closed needs --type"},
			{[]string{"--closed", "--type", " , "}, "--type needs"},
			{[]string{hash, "--closed", "--type", "all"}, "not an age"},
			{[]string{"--type", "png"}, "--type goes with --closed or --unused"},
			{[]string{hash, "--type", "png"}, "--type goes with --closed or --unused"},
			{[]string{"--closed", "--unused", "--type", "all"}, "--closed and --unused do not go together"},
			{[]string{"--closed", "--unused"}, "--closed and --unused do not go together"},
			{[]string{hash, "--unused"}, "--unused takes no hashes"},
			{[]string{"30d", "--unused"}, "--unused takes no hashes and no age"},
			{[]string{"--unused", "--type", ","}, "--type needs"},
			{[]string{"--closed", "30", "--type", "all"}, "not an age"},
			{[]string{"--closed", "3w", "--type", "all"}, "not an age"},
			{[]string{"--closed", "-3d", "--type", "all"}, ""},
			{[]string{"--closed", "99999999999999999999d", "--type", "all"}, "not an age"},
			{[]string{"--closed", "1d", "2d", "--type", "all"}, "one age"},
			{[]string{"--yes"}, "--yes goes with"},
			{[]string{"0123"}, "no file"},
			{[]string{hash, "xyz1"}, "not a hash"},
		} {
			_, errOut, code := run(t, dir, append([]string{"cleanup", "--yes"}, tc.args...)...)
			if code == 0 || !strings.Contains(errOut, tc.want) {
				t.Errorf("%q: exit %d, stderr %q, want %q", tc.args, code, errOut, tc.want)
			}
		}
		out := mustRun(t, dir, "cleanup", "--closed", "30d", "--type", "PNG,.log")
		if out != "Nothing to clean up.\n2 files stay: closed or attached too recently\n" {
			t.Errorf("a young task:\n%s", out)
		}
		if out := mustRun(t, dir, "cleanup", "--closed", "--type", "docx"); out != "Nothing to clean up.\n" {
			t.Errorf("a type nobody has:\n%s", out)
		}
	})

	out := mustRun(t, dir, "cleanup", "--closed", "--type", "PNG,.log", "--yes")
	if !strings.Contains(out, "Cleaned up 2 files") || !fileIsHeld(t, dir, hashOn(t, dir, ref, 3)) {
		t.Errorf("--type PNG,.log:\n%s", out)
	}
	if out := mustRun(t, dir, "cleanup", "--closed", "--type", "all", "--yes"); !strings.Contains(out, "Cleaned up 1 file,") {
		t.Errorf("--type all:\n%s", out)
	}
}

func TestCleanupEnd(t *testing.T) {
	t.Parallel()

	dir, ref := withFiles(t, "a.png", "b.png")
	if out := mustRun(t, dir, "cleanup", hashOn(t, dir, ref, 1), "--yes"); !strings.Contains(out, "\ngit gives the space back at a later git gc.\n") || strings.Contains(out, "tasker sync") {
		t.Errorf("without a remote:\n%s", out)
	}
	gitOut(t, dir, "remote", "add", "origin", "ssh://nobody@127.0.0.1:1/nowhere.git")
	if out := mustRun(t, dir, "cleanup", hashOn(t, dir, ref, 2), "--yes"); !strings.Contains(out, "\ngit gives the space back at a later git gc.\n") || !strings.Contains(out, "tasker sync") {
		t.Errorf("with a remote:\n%s", out)
	}
	out, _, code := run(t, dir, "cleanup", "--closed", "--type", "all")
	if code != 0 || out != "Nothing to clean up.\n" {
		t.Errorf("nothing found: exit %d, stdout:\n%s", code, out)
	}
}

// A cleanup that stopped after its marks leaves refs with nothing more to
// mark: asking for a cleanup again deletes them.
func TestCleanupFinishesWithNothingNew(t *testing.T) {
	t.Parallel()

	dir, ref := withFiles(t, "a.png")
	hash := hashOn(t, dir, ref, 1)
	mustRun(t, dir, "cleanup", hash, "--yes")
	gitOut(t, dir, "update-ref", "refs/tasker/files/"+hash, hash)
	out := mustRun(t, dir, "cleanup", "--closed", "--type", "all")
	if out != "Nothing new to clean up. Finished an earlier cleanup of 1 file.\n" || fileIsHeld(t, dir, hash) {
		t.Errorf("held %v, stdout:\n%s", fileIsHeld(t, dir, hash), out)
	}
}

func TestCleanupUnreadableTask(t *testing.T) {
	t.Parallel()

	dir, ref := withFiles(t, "a.png")
	hash := hashOn(t, dir, ref, 1)
	ref = refOf(t, mustRun(t, dir, "new", "B"), "created")
	other := resolveTask(t, boardOf(t, dir), ref).ID
	testrepo.MakeNewer(t, dir, other)
	unchanged(t, dir, "unreadable", func() {
		out, errOut, code := run(t, dir, "cleanup", hash, "--yes")
		if code == 0 || out != "" || !strings.HasPrefix(errOut, "tasker: "+other[:7]+" needs a newer tasker") {
			t.Errorf("exit %d, stderr %q, stdout %q", code, errOut, out)
		}
	})
}

func TestCompleteCleanup(t *testing.T) {
	t.Parallel()

	dir, _ := withFiles(t, "a.PNG", "b.log", "c.log", "Makefile.a,b")
	wantCompletions(t, dir, []string{"cleanup", "--type", ""}, []string{"all", "log", "none", "png"})
	wantCompletions(t, dir, []string{"cleanup", "--closed", "--type", "png,l"}, []string{"png,log"})
	wantCompletions(t, dir, []string{"cleanup", ""}, nil)
}

// The marks are on the board, but git cannot delete the ref: what stays for
// another reason is still named, nothing is said to be cleaned up, and the
// journal has the step.
func TestCleanupThatCannotDeleteRefs(t *testing.T) {
	t.Parallel()

	dir, ref := withFiles(t, "a.png", "b.png")
	one, two := hashOn(t, dir, ref, 1), hashOn(t, dir, ref, 2)
	lock := filepath.Join(dir, ".git", "refs", "tasker", "files", one+".lock")
	answer := &whenRead{Reader: strings.NewReader("y\n"), fn: func() {
		mustRun(t, dir, "files", ref, "--remove", "2")
		if err := os.WriteFile(lock, nil, 0o644); err != nil {
			t.Error(err)
		}
	}}
	out, errOut, code := answered(t, dir, answer, "cleanup", one, two)
	if code == 0 || strings.Contains(out, "Cleaned up") || !strings.Contains(out, "1 file stays, as its tasks changed meanwhile:\n  "+two[:7]+"  b.png\n") {
		t.Errorf("exit %d, stdout:\n%s", code, out)
	}
	if !strings.HasPrefix(errOut, "tasker: ") || !strings.Contains(errOut, "marked as cleaned up, but still here: the next cleanup or sync frees them") {
		t.Errorf("stderr %q", errOut)
	}
	if out := mustRun(t, dir, "journal", ref); !strings.Contains(out, "  cleanup "+ref) {
		t.Errorf("journal:\n%s", out)
	}
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	if out := mustRun(t, dir, "cleanup", "--closed", "--type", "all"); !strings.Contains(out, "Finished an earlier cleanup of 1 file") || fileIsHeld(t, dir, one) {
		t.Errorf("the next cleanup:\n%s", out)
	}
}

// unusedOnRemote is a repository with three files on ref: number 1 stays on
// it, and b.log and c.png were taken off after a sync. All are on origin.
func unusedOnRemote(t *testing.T) (dir, remote, ref string, hashes []string) {
	t.Helper()
	dir, ref = withFiles(t, "a.png", "b\x1b[31m.log", "c.png")
	remote = t.TempDir()
	gitOut(t, remote, "init", "--bare")
	gitOut(t, dir, "remote", "add", "origin", remote)
	for n := 1; n <= 3; n++ {
		hashes = append(hashes, hashOn(t, dir, ref, n))
	}
	mustRun(t, dir, "sync")
	mustRun(t, dir, "files", ref, "--remove", "2", "--remove", "3")
	mustRun(t, dir, "sync")
	return dir, remote, ref, hashes
}

func TestCleanupUnused(t *testing.T) {
	t.Parallel()

	dir, remote, _, hashes := unusedOnRemote(t)
	blob := strings.TrimSpace(gitOut(t, dir, "hash-object", "-w", filepath.Join(dir, ".git", "HEAD")))
	gitOut(t, dir, "update-ref", "refs/tasker/files/"+blob, blob)
	gitOut(t, dir, "push", "origin", "refs/tasker/files/"+blob)

	for _, answer := range []string{"", "n\n"} {
		unchanged(t, dir, "answer "+answer, func() {
			out, _, code := answered(t, dir, strings.NewReader(answer), "cleanup", "--unused")
			if code == 0 || !strings.HasSuffix(out, "Nothing was cleaned up.\n") {
				t.Errorf("%q: exit %d\n%s", answer, code, out)
			}
		})
	}
	out, errOut, code := answered(t, dir, strings.NewReader("y\n"), "cleanup", "--unused")
	if code != 0 || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	for _, want := range []string{
		"on no task, here and on origin\n", "  " + blob[:7] + "  (name unknown)  ", "on no task, here\n",
		"\n3 files, ", "This cannot be undone.\n", "1 file stays on origin: no commit of the board names it, ", "\n  " + blob[:7] + "\n",
		"Clean up? [y/N] Deleted 2 files on origin\nDeleted 3 files here, ", " MB\ngit gives the space back at a later git gc.\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if strings.Contains(out, "\x1b") || strings.Contains(out, "tasker sync") {
		t.Errorf("stdout:\n%q", out)
	}
	for i, h := range hashes {
		if fileIsHeld(t, dir, h) != (i == 0) || fileIsHeld(t, remote, h) != (i == 0) {
			t.Errorf("file %d: here %v, there %v", i+1, fileIsHeld(t, dir, h), fileIsHeld(t, remote, h))
		}
	}
	if fileIsHeld(t, dir, blob) || !fileIsHeld(t, remote, blob) {
		t.Error("the file of no known name is to go here, and to stay there")
	}
	// What stays there is named although nothing is left to do.
	if out := mustRun(t, dir, "cleanup", "--unused"); !strings.HasPrefix(out, "Nothing to clean up.\n1 file stays on origin") {
		t.Errorf("again:\n%s", out)
	}
}

func TestCleanupUnusedMixedAndByType(t *testing.T) {
	t.Parallel()

	dir, remote, _, hashes := unusedOnRemote(t)
	out := mustRun(t, dir, "cleanup", "--unused", "--type", "LOG", "--yes")
	if !strings.Contains(out, "Deleted 1 file here, ") || fileIsHeld(t, remote, hashes[1]) || !fileIsHeld(t, remote, hashes[2]) {
		t.Errorf("--type LOG:\n%s", out)
	}
	out = mustRun(t, dir, "cleanup", hashes[0], hashes[2], "--yes")
	for _, want := range []string{"\n2 files, ", "Deleted 1 file on origin\nDeleted 1 file here, ", "\nCleaned up 1 file, ", "delete the files of tasks on the remote too"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if fileIsHeld(t, dir, hashes[0]) || fileIsHeld(t, dir, hashes[2]) || fileIsHeld(t, remote, hashes[2]) {
		t.Error("a file is still held")
	}
}

// One refusal stops all, the files of tasks too.
func TestCleanupUnusedRefused(t *testing.T) {
	t.Parallel()

	dir, _, _, hashes := unusedOnRemote(t)
	answer := &whenRead{Reader: strings.NewReader("y\n"), fn: func() { mustRun(t, dir, "new", "Meanwhile") }}
	out, errOut, code := answered(t, dir, answer, "cleanup", hashes[0], hashes[2])
	if code == 0 || errOut != "tasker: the board here changed meanwhile: run tasker sync first; nothing was deleted here\n" || strings.Contains(out, "Cleaned up") {
		t.Errorf("exit %d, stderr %q, stdout:\n%s", code, errOut, out)
	}
	unchanged(t, dir, "not synced", func() {
		_, errOut, code := run(t, dir, "cleanup", hashes[0], hashes[2], "--yes")
		if code == 0 || !strings.Contains(errOut, "run tasker sync first; nothing was cleaned up") {
			t.Errorf("exit %d, stderr %q", code, errOut)
		}
	})
	for _, h := range hashes {
		if !fileIsHeld(t, dir, h) {
			t.Error("a file is gone")
		}
	}
}
