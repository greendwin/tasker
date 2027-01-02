package gitbug

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
)

// otherFormat puts a commit on top of ref, refs/<ns>/<id> or a tracking ref,
// whose tree is the head's with the format version replaced, and drops
// git-bug's cache.
func otherFormat(t *testing.T, dir, ref string, version int) {
	t.Helper()
	head := runGit(t, dir, "rev-parse", ref)
	tree := runGit(t, dir, "ls-tree", head)
	changed := regexp.MustCompile(`\tversion-\d+`).ReplaceAllString(tree, fmt.Sprintf("\tversion-%d", version))
	if strings.Contains(ref, "identities/") {
		old := runGit(t, dir, "cat-file", "blob", head+":version")
		blob := regexp.MustCompile(`"version":\s*\d+`).ReplaceAllString(old, fmt.Sprintf(`"version":%d`, version))
		hash := runGitIn(t, dir, blob, "hash-object", "-w", "--stdin")
		changed = strings.Replace(tree, runGit(t, dir, "rev-parse", head+":version"), hash, 1)
	}
	if changed == tree {
		t.Fatalf("the tree of %s names no version:\n%s", ref, tree)
	}
	commitOnTop(t, dir, ref, runGitIn(t, dir, changed+"\n", "mktree"))
}

// commitOnTop moves ref to a new commit of tree and drops git-bug's cache.
func commitOnTop(t *testing.T, dir, ref, tree string) {
	t.Helper()
	head := runGit(t, dir, "rev-parse", ref)
	runGit(t, dir, "update-ref", ref, runGit(t, dir, "commit-tree", tree, "-p", head, "-m", "test: format"), head)
	if err := os.RemoveAll(filepath.Join(dir, ".git", oldNamespace)); err != nil {
		t.Fatal(err)
	}
}

// wantFormatRefusal imports, and wants it refused with nothing changed.
func wantFormatRefusal(t *testing.T, dir string, mode ImportMode, want ...OtherFormat) {
	t.Helper()
	patterns := []string{"refs/bugs", "refs/identities", "refs/remotes", "refs/tasker"}
	before := refValues(t, dir, patterns...)

	_, err := Import(dir, mode)
	var format *FormatError
	if !errors.Is(err, ErrOtherFormat) || !errors.As(err, &format) {
		t.Fatalf("Import: %v, want ErrOtherFormat", err)
	}
	if !slices.Equal(format.Refs, want) {
		t.Errorf("refs = %+v, want %+v", format.Refs, want)
	}
	for _, o := range want {
		if text := fmt.Sprintf("%s (format %d, tasker reads %d)", o.Ref, o.Version, o.Reads); !strings.Contains(err.Error(), text) {
			t.Errorf("%q does not hold %q", err, text)
		}
	}
	if after := refValues(t, dir, patterns...); after != before {
		t.Errorf("refs after the refusal:\n%s\nwant\n%s", after, before)
	}
}

func TestFormatConstantsMatchTheEngine(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	me := runGit(t, dir, "config", "git-bug.identity")
	if names := runGit(t, dir, "ls-tree", "--name-only", "refs/bugs/"+id); !slices.Contains(strings.Fields(names), fmt.Sprintf("version-%d", bugFormat)) {
		t.Errorf("a ticket is stored as %q, want version-%d", names, bugFormat)
	}
	if blob := runGit(t, dir, "cat-file", "blob", "refs/identities/"+me+":version"); !strings.Contains(blob, fmt.Sprintf(`"version":%d`, identityFormat)) {
		t.Errorf("an identity is stored as %s, want version %d", blob, identityFormat)
	}
}

func TestImportRefusesOtherFormats(t *testing.T) {
	t.Parallel()

	for _, mode := range []ImportMode{ImportCopy, ImportMove} {
		for _, c := range []struct {
			ns             string
			version, reads uint64
		}{{"bugs", 3, 4}, {"bugs", 5, 4}, {"identities", 3, 2}} {
			t.Run(fmt.Sprintf("mode %d, %s format %d", mode, c.ns, c.version), func(t *testing.T) {
				t.Parallel()

				dir := testrepo.New(t)
				key := gitbugtest.Ticket(t, dir, "A", "")
				if c.ns == "identities" {
					key = runGit(t, dir, "config", "git-bug.identity")
				}
				otherFormat(t, dir, "refs/"+c.ns+"/"+key, int(c.version))
				wantFormatRefusal(t, dir, mode, OtherFormat{Ref: c.ns + "/" + key, Version: c.version, Reads: c.reads})
			})
		}
	}
}

// The refusal says what to do, by whether the data is older or newer.
func TestFormatErrorSaysWhatToDo(t *testing.T) {
	t.Parallel()

	older := OtherFormat{Ref: "bugs/a", Version: 3, Reads: 4}
	newer := OtherFormat{Ref: "bugs/b", Version: 5, Reads: 4}
	const migrate, update = "https://github.com/git-bug/git-bug-migration", "newer tasker"
	for name, c := range map[string]struct {
		refs            []OtherFormat
		migrate, update bool
	}{
		"older": {[]OtherFormat{older}, true, false},
		"newer": {[]OtherFormat{newer}, false, true},
		"both":  {[]OtherFormat{older, newer}, true, true},
	} {
		text := (&FormatError{Refs: c.refs}).Error()
		if strings.Contains(text, migrate) != c.migrate || strings.Contains(text, update) != c.update {
			t.Errorf("%s: migrate wanted %v, update wanted %v, in:\n%s", name, c.migrate, c.update, text)
		}
		if c.migrate && !strings.Contains(text, "back up") {
			t.Errorf("%s: no word of a backup in:\n%s", name, text)
		}
	}
}

func TestImportRefusesAnOtherFormatBelowTheHead(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	ref := "refs/bugs/" + id
	readable := runGit(t, dir, "rev-parse", ref+"^{tree}")
	otherFormat(t, dir, ref, 5)
	commitOnTop(t, dir, ref, readable)
	wantFormatRefusal(t, dir, ImportCopy, OtherFormat{Ref: "bugs/" + id, Version: 5, Reads: 4})
}

// A ticket only fetched is merged, and its ref deleted, by a move alone.
func TestImportMoveRefusesAFetchedOtherFormat(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	local, tracking := trackingOnlyTicket(t, dir)
	otherFormat(t, dir, "refs/remotes/origin/bugs/"+tracking, 5)
	wantFormatRefusal(t, dir, ImportMove, OtherFormat{Ref: "origin/bugs/" + tracking, Version: 5, Reads: 4})

	res, err := Import(dir, ImportCopy)
	if err != nil {
		t.Fatal(err)
	}
	if res.Tickets != 1 || res.TrackingOnly != 1 {
		t.Errorf("result = %+v, want the local ticket %s imported and the fetched one counted", res, local)
	}
}

// A copy imports an identity that is only fetched, so it checks that too.
func TestImportCopyRefusesAFetchedIdentityInAnOtherFormat(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "A", "")
	me := runGit(t, dir, "config", "git-bug.identity")
	runGit(t, dir, "update-ref", "refs/remotes/origin/identities/"+me, "refs/identities/"+me)
	runGit(t, dir, "update-ref", "-d", "refs/identities/"+me)
	otherFormat(t, dir, "refs/remotes/origin/identities/"+me, 3)
	wantFormatRefusal(t, dir, ImportCopy, OtherFormat{Ref: "origin/identities/" + me, Version: 3, Reads: 2})
}

func TestImportNamesEveryOtherFormat(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ids := []string{gitbugtest.Ticket(t, dir, "A", ""), gitbugtest.Ticket(t, dir, "B", "")}
	slices.Sort(ids)
	var want []OtherFormat
	for _, id := range ids {
		otherFormat(t, dir, "refs/bugs/"+id, 5)
		want = append(want, OtherFormat{Ref: "bugs/" + id, Version: 5, Reads: 4})
	}
	wantFormatRefusal(t, dir, ImportCopy, want...)
}

// The refusal says nothing was deleted, which covers the ref a tasker 0.5
// upgrade left: an import that goes on deletes it.
func TestImportRefusingAFormatKeepsTheStagingRef(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	runGit(t, dir, "update-ref", "refs/tasker/upgrade", "refs/bugs/"+id)
	otherFormat(t, dir, "refs/bugs/"+id, 5)
	wantFormatRefusal(t, dir, ImportMove, OtherFormat{Ref: "bugs/" + id, Version: 5, Reads: 4})
}

// A version that is missing, zero or no number is damage, not another format.
func TestImportTakesATicketWithNoUsableVersion(t *testing.T) {
	t.Parallel()

	for _, name := range []string{"version-0", "version-x", "version-99999999999999999999", "other"} {
		dir := testrepo.New(t)
		ref := "refs/bugs/" + gitbugtest.Ticket(t, dir, "A", "")
		tree := strings.Replace(runGit(t, dir, "ls-tree", ref), "version-4", name, 1)
		commitOnTop(t, dir, ref, runGitIn(t, dir, tree+"\n", "mktree"))
		if res, err := Import(dir, ImportCopy); err != nil || res.Tickets != 1 {
			t.Errorf("with %s: %+v, %v; want the ticket imported", name, res, err)
		}
	}
}

// A copy keeps the board's version of what it has and lists what changed in
// git-bug since, whatever its format now; the rest is still imported.
func TestImportCopyPassesATicketOnTheBoardNowInAnOtherFormat(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	if _, err := Import(dir, ImportCopy); err != nil {
		t.Fatal(err)
	}
	gitbugtest.Ticket(t, dir, "B", "")
	otherFormat(t, dir, "refs/bugs/"+id, 5)

	res, err := Import(dir, ImportCopy)
	if err != nil {
		t.Fatal(err)
	}
	if res.Tickets != 1 || !slices.Equal(res.Changed, []string{"bugs/" + id}) {
		t.Errorf("result = %+v, want B imported and bugs/%s changed", res, id)
	}
	// A move would delete it.
	wantFormatRefusal(t, dir, ImportMove, OtherFormat{Ref: "bugs/" + id, Version: 5, Reads: 4})
}

// A write carries the identity git-bug.identity names onto the board. One in
// another format is not carried: a new identity is used, as for a signed one.
func TestIdentityInAnOtherFormatIsReplaced(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "In git-bug", "")
	other := runGit(t, dir, "config", "git-bug.identity")
	otherFormat(t, dir, "refs/identities/"+other, 3)

	withRepo(t, dir, func(r *Repo) {
		got, err := r.Identity()
		if err != nil {
			t.Fatal(err)
		}
		if got == other {
			t.Errorf("Identity() = %s, which tasker cannot read", got)
		}
		if h, err := r.BoardHeadForTest("identities", other); err != nil || h != "" {
			t.Errorf("board identities/%s = %q, %v; want none", other, h, err)
		}
	})
	if cfg := runGit(t, dir, "config", "git-bug.identity"); cfg != other {
		t.Errorf("git-bug.identity = %s, want it left at %s", cfg, other)
	}
}
