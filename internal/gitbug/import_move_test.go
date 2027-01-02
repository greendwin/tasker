package gitbug

// Move-mode import tests. Not tested: a move importing tracking identities
// left after the merge; the merge takes every tracking identity first, so none
// is left (o8/8acb76d).

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gbidentity "github.com/greendwin/tasker/internal/gitbug/engine/entities/identity"
	"github.com/greendwin/tasker/internal/gitbug/engine/entity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestImportMoveDeletesOldRefsAndKeepsABackup(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := gitbugtest.Ticket(t, dir, "A", "")
	b := gitbugtest.Ticket(t, dir, "B", "")
	runGit(t, dir, "update-ref", "refs/remotes/origin/bugs/"+a, "refs/bugs/"+a)
	before := gitBugRefNames(t, dir)

	res := importMove(t, dir)
	if res.Tickets != 2 || res.Identities != 1 || !res.Deleted || res.Backup == "" {
		t.Errorf("result = %+v, want 2 tickets and 1 identity moved, with a backup", res)
	}
	if left := gitBugRefNames(t, dir); left != "" {
		t.Errorf("refs left after the move:\n%s", left)
	}
	runGit(t, dir, "bundle", "verify", res.Backup)
	var heads []string
	for _, line := range strings.Split(runGit(t, dir, "bundle", "list-heads", res.Backup), "\n") {
		_, name, _ := strings.Cut(line, " ")
		heads = append(heads, name)
	}
	slices.Sort(heads)
	if want := strings.Split(before, "\n"); !slices.Equal(heads, want) {
		t.Errorf("bundle heads = %v, want %v", heads, want)
	}
	snaps := importedSnapshots(t, dir)
	for _, id := range []string{a, b} {
		if _, ok := snaps[id]; !ok {
			t.Errorf("%s is not on the board after the move", id)
		}
	}
}

func TestImportMoveMergesFetchedEdits(t *testing.T) {
	t.Parallel()

	bare := t.TempDir()
	runGit(t, bare, "init", "--quiet", "--bare")
	first := testrepo.New(t)
	id := gitbugtest.Ticket(t, first, "Shared", "")
	runGit(t, first, "push", "--quiet", bare, "refs/bugs/*:refs/bugs/*", "refs/identities/*:refs/identities/*")

	second := testrepo.New(t)
	runGit(t, second, "fetch", "--quiet", bare, "refs/bugs/*:refs/bugs/*", "refs/identities/*:refs/identities/*")
	runGit(t, second, "config", "git-bug.identity", runGit(t, first, "config", "git-bug.identity"))
	gitbugtest.Comment(t, second, id, "from the second clone")
	runGit(t, second, "push", "--quiet", bare, "refs/bugs/*:refs/bugs/*")

	runGit(t, first, "fetch", "--quiet", bare, "refs/bugs/*:refs/remotes/origin/bugs/*")

	if res := importMove(t, first); res.Tickets != 1 || !res.Deleted {
		t.Errorf("result = %+v, want 1 ticket moved", res)
	}
	s, ok := importedSnapshots(t, first)[id]
	if !ok || len(s.Comments) != 1 || s.Comments[0].Body != "from the second clone" {
		t.Errorf("board ticket = %+v (found %v), want the fetched comment", s, ok)
	}
}

func TestImportMoveRefusesToDeleteChangedTickets(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	importCopy(t, dir)
	gitbugtest.Comment(t, dir, id, "later")
	head := gitbugtest.Head(t, dir, "bugs", id)

	res, err := Import(dir, ImportMove)
	var changed *ImportChangedError
	if !errors.Is(err, ErrImportChanged) || !errors.As(err, &changed) || !slices.Equal(changed.Refs, []string{"bugs/" + id}) {
		t.Fatalf("Import: %v, want an ImportChangedError naming bugs/%s", err, id)
	}
	if res.Deleted || res.Backup != "" {
		t.Errorf("result = %+v, want nothing deleted or backed up", res)
	}
	if got := gitbugtest.Head(t, dir, "bugs", id); got != head {
		t.Errorf("refs/bugs/%s = %q, want it kept at %s", id, got, head)
	}
	if found := backups(t, dir); len(found) != 0 {
		t.Errorf("backups written: %v", found)
	}
	if want := "The import landed; refs/bugs was kept. Deleting these refs by hand drops git-bug's newer edits."; !strings.HasSuffix(err.Error(), want) {
		t.Errorf("error = %q, want it to end with %q", err, want)
	}
}

func TestImportMoveInterruptedAfterImportResumes(t *testing.T) {
	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "A", "")
	gitbugtest.Ticket(t, dir, "B", "")
	stop := errors.New("tasker: interrupted")
	SetImportStepForTest(t, func(step string) error {
		if step == "import" {
			return stop
		}
		return nil
	})
	if _, err := Import(dir, ImportMove); !errors.Is(err, stop) {
		t.Fatalf("Import: %v, want the interruption", err)
	}
	if gitBugRefNames(t, dir) == "" {
		t.Fatal("the interrupted move deleted the old refs")
	}
	SetImportStepForTest(t, func(string) error { return nil })

	res := importMove(t, dir)
	if res.Tickets != 0 || res.Already != 2 || !res.Deleted {
		t.Errorf("rerun result = %+v, want 2 already there and the refs deleted", res)
	}
	if left := gitBugRefNames(t, dir); left != "" {
		t.Errorf("refs left after the rerun:\n%s", left)
	}
}

func TestImportMoveIdentitiesWithoutTickets(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	identitiesOnly(t, dir)

	res := importMove(t, dir)
	if res.Identities != 1 || !res.Deleted || res.Backup == "" {
		t.Errorf("result = %+v, want 1 identity moved, with a backup", res)
	}
	if left := gitBugRefNames(t, dir); left != "" {
		t.Errorf("refs left after the move:\n%s", left)
	}
}

func TestImportMoveAfterTaskerEditsDeletes(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	importCopy(t, dir)
	r := openImported(t, dir)
	if err := r.SetTitle(id, "Edited in tasker"); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	res := importMove(t, dir)
	if !res.Deleted || len(res.Changed) != 0 || res.Already != 1 {
		t.Errorf("result = %+v, want 1 already there, nothing changed, the refs deleted", res)
	}
	if s := importedSnapshots(t, dir)[id]; s.Title != "Edited in tasker" {
		t.Errorf("board title = %q, want the tasker edit kept", s.Title)
	}
}

func TestImportMoveLeavesABranchNamedLikeAnOldRef(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	branch := runGit(t, dir, "rev-parse", "refs/bugs/"+id)
	runGit(t, dir, "update-ref", branchLikeOldRef, branch)

	res := importMove(t, dir)
	if res.Tickets != 1 || !res.Deleted {
		t.Errorf("result = %+v, want 1 ticket moved", res)
	}
	if got := runGit(t, dir, "rev-parse", branchLikeOldRef); got != branch {
		t.Errorf("%s = %s, want it untouched at %s", branchLikeOldRef, got, branch)
	}
	if heads := runGit(t, dir, "bundle", "list-heads", res.Backup); strings.Contains(heads, branchLikeOldRef) {
		t.Errorf("the backup holds %s:\n%s", branchLikeOldRef, heads)
	}
}

// A tracking ref that cannot be merged into a readable local ticket stops a
// move before the import: nothing is written or deleted.
func TestImportMoveMergeFailureChangesNothing(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	tracking := "refs/remotes/origin/bugs/" + id
	bad := damagedOnTop(t, dir, runGit(t, dir, "rev-parse", "refs/bugs/"+id))
	runGit(t, dir, "update-ref", tracking, bad)
	before := refValues(t, dir, "refs/bugs", "refs/identities", "refs/remotes")

	_, err := Import(dir, ImportMove)
	if err == nil {
		t.Fatal("Import succeeded with an unmergeable tracking ref")
	}
	for _, want := range []string{tracking, "git update-ref -d <ref>", "already merged from: none"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q does not name %s", err, want)
		}
	}
	if out := runGit(t, dir, "for-each-ref", "refs/tasker"); out != "" {
		t.Errorf("refs written under refs/tasker:\n%s", out)
	}
	if got := refValues(t, dir, "refs/bugs", "refs/identities", "refs/remotes"); got != before {
		t.Errorf("git-bug refs\n%s\nwant\n%s", got, before)
	}
	if b := backups(t, dir); len(b) != 0 {
		t.Errorf("backups %v, want none", b)
	}
}

// A ticket or identity git-bug cannot read is not merged: a move imports the
// local copy as it is and deletes its tracking ref with the rest.
func TestImportMoveSkipsUnreadableEntitiesInTheMerge(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	gitbugtest.Ticket(t, dir, "B", "")
	me := runGit(t, dir, "config", "git-bug.identity")
	runGit(t, dir, "update-ref", "refs/remotes/origin/bugs/"+id, "refs/bugs/"+id)
	runGit(t, dir, "update-ref", "refs/remotes/origin/identities/"+me, "refs/identities/"+me)
	// The user identity is damaged too: git-bug cannot merge at all without
	// reading that one, so it is unset.
	runGit(t, dir, "config", "--unset", "git-bug.identity")
	damage(t, dir, "bugs", id)
	damage(t, dir, "identities", me)

	res := importMove(t, dir)
	if res.Tickets != 2 || res.Identities != 1 || !res.Deleted {
		t.Errorf("result = %+v, want 2 tickets and 1 identity moved", res)
	}
	if left := gitBugRefNames(t, dir); left != "" {
		t.Errorf("refs left after the move:\n%s", left)
	}
}

// git-bug's merge needs the user's own identity: one it cannot read stops a
// move with nothing written, naming the identity and the ways out.
func TestImportMoveNamesTheUnreadableOwnIdentity(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	runGit(t, dir, "update-ref", "refs/remotes/origin/bugs/"+id, "refs/bugs/"+id)
	me := runGit(t, dir, "config", "git-bug.identity")
	damage(t, dir, "identities", me)
	before := refValues(t, dir, "refs/bugs", "refs/identities", "refs/remotes")

	_, err := Import(dir, ImportMove)
	if err == nil {
		t.Fatal("Import succeeded with the user's identity unreadable")
	}
	for _, want := range []string{me, "git-bug.identity", "git config --unset git-bug.identity", "tasker upgrade"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q does not name %s", err, want)
		}
	}
	if out := runGit(t, dir, "for-each-ref", "refs/tasker"); out != "" {
		t.Errorf("refs written under refs/tasker:\n%s", out)
	}
	if got := refValues(t, dir, "refs/bugs", "refs/identities", "refs/remotes"); got != before {
		t.Errorf("git-bug refs\n%s\nwant\n%s", got, before)
	}
}

// A git-bug write between the backup and the delete stops the delete: every
// git-bug ref stays, and the error names the one that moved.
func TestImportMoveStopsWhenAnOldRefMovesBeforeTheDelete(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	var want string
	SetImportStepForTest(t, func(step string) error {
		if step == "backup" {
			gitbugtest.Comment(t, dir, id, "written by git-bug meanwhile")
			want = refValues(t, dir, "refs/bugs", "refs/identities")
		}
		return nil
	})

	res, err := Import(dir, ImportMove)
	if !errors.Is(err, ErrOldStorageChanged) || !strings.Contains(err.Error(), "refs/bugs/"+id) {
		t.Fatalf("Import: %v, want ErrOldStorageChanged naming refs/bugs/%s", err, id)
	}
	if got := refValues(t, dir, "refs/bugs", "refs/identities"); got != want {
		t.Errorf("git-bug refs\n%s\nwant\n%s", got, want)
	}
	if res.Backup == "" || res.Deleted {
		t.Errorf("result = %+v, want a backup and nothing deleted", res)
	}
}

func TestImportMoveAfterACarriedIdentity(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	ticket := gitbugtest.Ticket(t, dir, "A", "")
	r, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Create("First write", "", nil); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	res := importMove(t, dir)
	if len(res.Changed) != 0 || !res.Deleted || res.Identities != 0 {
		t.Errorf("result = %+v, want nothing changed, refs deleted, no identity imported", res)
	}
	if _, ok := importedSnapshots(t, dir)[ticket]; !ok {
		t.Errorf("ticket %s is not on the board", ticket)
	}
}

// A merge failure stops the move before the import; a remote merged before it
// stays merged into refs/bugs, as with git bug pull, and the error says so.
func TestMoveMergeFailureNamesTheMergedRemotes(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	a := gitbugtest.Ticket(t, dir, "A", "")
	b := gitbugtest.Ticket(t, dir, "B", "")
	before := gitbugtest.Head(t, dir, "bugs", a)
	gitbugtest.Comment(t, dir, a, "fetched from origin")
	fetched := gitbugtest.Head(t, dir, "bugs", a)
	runGit(t, dir, "update-ref", "refs/remotes/origin/bugs/"+a, fetched)
	runGit(t, dir, "update-ref", "refs/bugs/"+a, before)
	bad := "refs/remotes/upstream/bugs/" + b
	runGit(t, dir, "update-ref", bad, damagedOnTop(t, dir, gitbugtest.Head(t, dir, "bugs", b)))

	_, err := Import(dir, ImportMove)
	if err == nil {
		t.Fatal("Import succeeded with an unmergeable tracking ref")
	}
	for _, want := range []string{bad, "already merged from: origin\n"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("%q does not name %q", err, want)
		}
	}
	if out := runGit(t, dir, "for-each-ref", "refs/tasker"); out != "" {
		t.Errorf("refs written under refs/tasker:\n%s", out)
	}
	if got := gitbugtest.Head(t, dir, "bugs", a); got != fetched {
		t.Errorf("refs/bugs/%s = %s, want origin's merge %s kept", a, got, fetched)
	}
}

// A ref in git-bug's outdated 40-hex id format is listed, and left by a move.
func TestMoveLeavesOutdatedRefs(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	outdated := "refs/bugs/" + id[:40]
	runGit(t, dir, "update-ref", outdated, "refs/bugs/"+id)

	res := importMove(t, dir)
	if res.Tickets != 1 || !res.Deleted || !slices.Equal(res.Outdated, []string{outdated}) {
		t.Errorf("result = %+v, want 1 ticket moved and %s outdated", res, outdated)
	}
	if left := gitBugRefNames(t, dir); left != outdated {
		t.Errorf("refs left after the move:\n%s\nwant %s alone", left, outdated)
	}
}

// A ticket only under refs/remotes/origin/bugs is merged by a move, imported,
// and its tracking ref deleted.
func TestMoveImportsTrackingOnlyTickets(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	local, tracking := trackingOnlyTicket(t, dir)

	res := importMove(t, dir)
	if res.Tickets != 2 || !res.Deleted {
		t.Errorf("result = %+v, want 2 tickets moved", res)
	}
	if left := gitBugRefNames(t, dir); left != "" {
		t.Errorf("refs left after the move:\n%s", left)
	}
	snaps := importedSnapshots(t, dir)
	for _, id := range []string{local, tracking} {
		if _, ok := snaps[id]; !ok {
			t.Errorf("%s is not on the board after the move", id)
		}
	}
}

// A ticket git-bug creates after the move listed its refs is not deleted:
// the move deletes only what it imported.
func TestMoveKeepsARefCreatedMidMove(t *testing.T) {
	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "A", "")
	gitbugtest.Ticket(t, dir, "B", "")
	var created string
	SetImportStepForTest(t, func(step string) error {
		if step == "import" {
			created = gitbugtest.Ticket(t, dir, "Created mid-move", "")
		}
		return nil
	})

	res := importMove(t, dir)
	if res.Tickets != 2 || !res.Deleted {
		t.Errorf("result = %+v, want 2 tickets moved", res)
	}
	if left, want := gitBugRefNames(t, dir), "refs/bugs/"+created; left != want {
		t.Errorf("refs left after the move:\n%s\nwant %s alone", left, want)
	}
}

// A move stopped after the backup deletes nothing; the board keeps the
// import, and a rerun finishes the move.
func TestMoveInterruptedAtBackupDeletesNothing(t *testing.T) {
	dir := testrepo.New(t)
	a := gitbugtest.Ticket(t, dir, "A", "")
	b := gitbugtest.Ticket(t, dir, "B", "")
	before := refValues(t, dir, "refs/bugs", "refs/identities", "refs/remotes")
	stop := errors.New("tasker: interrupted")
	SetImportStepForTest(t, func(step string) error {
		if step == "backup" {
			return stop
		}
		return nil
	})

	res, err := Import(dir, ImportMove)
	if !errors.Is(err, stop) {
		t.Fatalf("Import: %v, want the interruption", err)
	}
	if res.Backup == "" || res.Deleted {
		t.Errorf("result = %+v, want a backup and nothing deleted", res)
	}
	if got := refValues(t, dir, "refs/bugs", "refs/identities", "refs/remotes"); got != before {
		t.Errorf("git-bug refs\n%s\nwant\n%s", got, before)
	}
	snaps := importedSnapshots(t, dir)
	for _, id := range []string{a, b} {
		if _, ok := snaps[id]; !ok {
			t.Errorf("%s is not on the board after the interrupted move", id)
		}
	}
	SetImportStepForTest(t, func(string) error { return nil })

	res = importMove(t, dir)
	if res.Tickets != 0 || res.Already != 2 || !res.Deleted {
		t.Errorf("rerun result = %+v, want 2 already there and the refs deleted", res)
	}
	if left := gitBugRefNames(t, dir); left != "" {
		t.Errorf("refs left after the rerun:\n%s", left)
	}
}

// An identity edited on the board after a copy still holds git-bug's head in
// its history: a move counts it as no change and deletes the refs.
func TestMoveAfterBoardEditOfAnIdentity(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "A", "")
	me := runGit(t, dir, "config", "git-bug.identity")
	importCopy(t, dir)
	r := openImported(t, dir)
	copied, err := r.BoardHeadForTest("identities", me)
	if err != nil {
		t.Fatal(err)
	}
	ident, err := r.cache.Identities().Resolve(t.Context(), entity.Id(me))
	if err != nil {
		t.Fatal(err)
	}
	if err := ident.Mutate(r.git, func(m *gbidentity.Mutator) { m.Name = "Renamed on the board" }); err != nil {
		t.Fatal(err)
	}
	if err := ident.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	if edited, err := r.BoardHeadForTest("identities", me); err != nil || edited == copied {
		t.Fatalf("board identity head = %s, %v; want an edit on top of %s", edited, err, copied)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}

	res := importMove(t, dir)
	if len(res.Changed) != 0 || !res.Deleted {
		t.Errorf("result = %+v, want nothing changed and the refs deleted", res)
	}
	if left := gitBugRefNames(t, dir); left != "" {
		t.Errorf("refs left after the move:\n%s", left)
	}
}

// A readable local ticket that git-bug's cache index lacks (its ref written
// after the cache loaded) is still merged with its remote edit, and moved.
func TestMoveMergesUnindexedEntities(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	local := gitbugtest.Head(t, dir, "bugs", id)
	gitbugtest.Comment(t, dir, id, "the remote edit")
	remote := gitbugtest.Head(t, dir, "bugs", id)
	runGit(t, dir, "update-ref", "refs/remotes/origin/bugs/"+id, remote)
	runGit(t, dir, "update-ref", "-d", "refs/bugs/"+id)

	// Opened as mergeTracking opens it.
	o, err := openObjects(dir, oldNamespace)
	if err != nil {
		t.Fatal(err)
	}
	filter := &mergeFilter{RepoData: o.objects}
	o.composed.RepoData = filter
	old, err := openCache(o.composed, o.gitDir, func(string) repository.ChangeSource { return nil })
	if err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "update-ref", "refs/bugs/"+id, local)
	if slices.Contains(old.cache.Bugs().AllIds(), entity.Id(id)) {
		t.Fatalf("the cache index holds %s; the test needs it unindexed", id)
	}

	if err := merge(t.Context(), old, filter, o.gitDir); err != nil {
		t.Fatalf("merge: %v", err)
	}
	if got := gitbugtest.Head(t, dir, "bugs", id); got != remote {
		t.Errorf("refs/bugs/%s = %s, want the remote edit %s merged", id, got, remote)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}

	if res := importMove(t, dir); res.Tickets != 1 || !res.Deleted {
		t.Errorf("result = %+v, want 1 ticket moved", res)
	}
	s, ok := importedSnapshots(t, dir)[id]
	if !ok || len(s.Comments) != 1 || s.Comments[0].Body != "the remote edit" {
		t.Errorf("board ticket = %+v (found %v), want the remote edit", s, ok)
	}
}

// A successful move sweeps the backup temporaries an interrupted run left,
// whatever their age, but not one changed after it started; an earlier
// bundle is named in the result.
func TestImportMoveSweepsLeftoversAndNamesEarlierBackups(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "A", "")
	folder := filepath.Join(dir, ".git", "tasker")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	left := []string{filepath.Join(folder, "backup-x.tmp"), filepath.Join(folder, "backup-x.tmp.lock")}
	for _, f := range left {
		writeAged(t, f, time.Minute)
	}
	later := filepath.Join(folder, "backup-y.tmp")
	writeAged(t, later, -time.Hour)
	earlier := filepath.Join(folder, "backup-20260101-000000.bundle")
	writeAged(t, earlier, time.Minute)

	res := importMove(t, dir)

	for _, f := range left {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", f, err)
		}
	}
	if _, err := os.Stat(later); err != nil {
		t.Errorf("%s, changed after the run started, is gone: %v", later, err)
	}
	if !slices.Equal(res.EarlierBackups, []string{earlier}) {
		t.Errorf("EarlierBackups = %v, want [%s]", res.EarlierBackups, earlier)
	}
}

// The sweep and the listing are housekeeping after a finished move: a
// leftover that cannot be removed does not fail the move, and an empty
// reserved bundle, from a run stopped before writing it, is no backup.
func TestImportMoveSweepFailureStillSucceeds(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "A", "")
	folder := filepath.Join(dir, ".git", "tasker")
	stuck := filepath.Join(folder, "backup-w.tmp")
	if err := os.MkdirAll(stuck, 0o755); err != nil {
		t.Fatal(err)
	}
	writeAged(t, filepath.Join(stuck, "inside"), time.Minute)
	then := time.Now().Add(-time.Minute)
	if err := os.Chtimes(stuck, then, then); err != nil {
		t.Fatal(err)
	}
	empty := filepath.Join(folder, "backup-20260101-000000.bundle")
	if err := os.WriteFile(empty, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	res := importMove(t, dir)

	if !res.Deleted || len(res.EarlierBackups) != 0 {
		t.Errorf("Deleted %v, EarlierBackups %v; want deleted and none", res.Deleted, res.EarlierBackups)
	}
}
