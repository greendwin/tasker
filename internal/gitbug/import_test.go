package gitbug

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// openImported opens dir's board at refs/tasker/data with the board's own
// cache namespace, whatever tasker.storage says and beside refs/bugs, closed
// when the test ends.
func openImported(t *testing.T, dir string) *Repo {
	t.Helper()
	r, err := openBoard(dir, openBoardRef, boardNamespace)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	return r
}

// importedSnapshots reads the board's snapshots back by id, failing on any
// unreadable task.
func importedSnapshots(t *testing.T, dir string) map[string]task.Snapshot {
	t.Helper()
	r := openImported(t, dir)
	snaps, unreadable, err := r.Snapshots()
	if err != nil {
		t.Fatal(err)
	}
	if len(unreadable) > 0 {
		t.Errorf("unreadable = %+v, want none", unreadable)
	}
	byID := map[string]task.Snapshot{}
	for _, s := range snaps {
		byID[s.ID] = s
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	return byID
}

// boardTip is the commit refs/tasker/data points at, "" when it is absent.
func boardTip(t *testing.T, dir string) string {
	t.Helper()
	return gitbugtest.Head(t, dir, "tasker", "data")
}

func importCopy(t *testing.T, dir string) ImportResult {
	t.Helper()
	res, err := Import(dir, ImportCopy)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	return res
}

func TestImportCopyBringsTicketsAndIdentities(t *testing.T) {
	dir := testrepo.New(t)
	closed := gitbugtest.Ticket(t, dir, "Closed ticket", "")
	gitbugtest.Close(t, dir, closed)
	commented := gitbugtest.Ticket(t, dir, "Commented ticket", "body")
	gitbugtest.Comment(t, dir, commented, "a comment")
	before := map[string]string{
		closed:    gitbugtest.Head(t, dir, "bugs", closed),
		commented: gitbugtest.Head(t, dir, "bugs", commented),
	}

	res := importCopy(t, dir)
	if res.Tickets != 2 || res.Identities != 1 || res.Already != 0 || len(res.Changed) != 0 {
		t.Errorf("result = %+v, want 2 tickets and 1 identity imported", res)
	}

	snaps := importedSnapshots(t, dir)
	if s, ok := snaps[closed]; !ok || s.Title != "Closed ticket" || !s.Closed {
		t.Errorf("closed ticket on the board = %+v (found %v)", s, ok)
	}
	if s, ok := snaps[commented]; !ok || s.Title != "Commented ticket" || s.Closed {
		t.Errorf("commented ticket on the board = %+v (found %v)", s, ok)
	}
	if msg := runGit(t, dir, "log", "-1", "--format=%B", "refs/tasker/data"); msg != "tasker upgrade: 2 tickets, 1 identities from refs/bugs" {
		t.Errorf("board commit message = %q", msg)
	}
	for id, head := range before {
		if got := gitbugtest.Head(t, dir, "bugs", id); got != head {
			t.Errorf("refs/bugs/%s = %s, want it unchanged at %s", id, got, head)
		}
	}
}

func TestImportCopyRerunSkips(t *testing.T) {
	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "A", "")
	gitbugtest.Ticket(t, dir, "B", "")
	importCopy(t, dir)
	tip := boardTip(t, dir)

	res := importCopy(t, dir)
	if res.Tickets != 0 || res.Identities != 0 || res.Already != 2 || len(res.Changed) != 0 {
		t.Errorf("rerun result = %+v, want nothing imported and 2 already there", res)
	}
	if got := boardTip(t, dir); got != tip {
		t.Errorf("board tip = %s after the rerun, want it unchanged at %s", got, tip)
	}
}

func TestImportReportsATicketChangedSinceTheLastImport(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	importCopy(t, dir)
	r := openImported(t, dir)
	first, err := r.board.ResolveRef(t.Context(), bugsNamespace, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	gitbugtest.Comment(t, dir, id, "later")

	res := importCopy(t, dir)
	if want := []string{"bugs/" + id}; !slices.Equal(res.Changed, want) {
		t.Errorf("Changed = %v, want %v", res.Changed, want)
	}
	if res.Tickets != 0 || res.Already != 0 {
		t.Errorf("result = %+v, want nothing imported or already there", res)
	}
	r = openImported(t, dir)
	if got, err := r.board.ResolveRef(t.Context(), bugsNamespace, id); err != nil || got != first {
		t.Errorf("board head = %s, %v; want the first import's %s", got, err, first)
	}
}

// Review Focus 1: an import written beside the board's warm cache must show up
// when the board is opened again.
func TestImportBesideExistingTasksWithAWarmCache(t *testing.T) {
	dir := testrepo.New(t)
	r := openImported(t, dir)
	taskID, err := r.Create("Tasker task", "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.Snapshots(); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	// The task set git-bug.identity to its board identity, which git-bug
	// cannot find under refs/identities; git-bug would make its own.
	runGit(t, dir, "config", "--unset", "git-bug.identity")
	ticket := gitbugtest.Ticket(t, dir, "Ticket", "")

	if res := importCopy(t, dir); res.Tickets != 1 {
		t.Errorf("Tickets = %d, want 1", res.Tickets)
	}

	snaps := importedSnapshots(t, dir)
	for _, id := range []string{taskID, ticket} {
		if _, ok := snaps[id]; !ok {
			t.Errorf("%s is not on the board after the import; snapshots %v", id, snaps)
		}
	}
}

func TestImportRefusesSignedHistory(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "Signed", "")
	signTask(t, dir, id, pgpSig)

	_, err := Import(dir, ImportCopy)
	if !errors.Is(err, ErrSignedHistory) {
		t.Fatalf("Import: %v, want ErrSignedHistory", err)
	}
	if tip := boardTip(t, dir); tip != "" {
		t.Errorf("refs/tasker/data = %s, want no board", tip)
	}
}

// trackingOnlyTicket makes a ticket that only refs/remotes/origin/bugs has,
// as a fetch never merged leaves it, beside one local ticket. It returns both.
func trackingOnlyTicket(t *testing.T, dir string) (local, tracking string) {
	t.Helper()
	local = gitbugtest.Ticket(t, dir, "Local", "")
	tracking = gitbugtest.Ticket(t, dir, "Fetched", "")
	runGit(t, dir, "update-ref", "refs/remotes/origin/bugs/"+tracking, "refs/bugs/"+tracking)
	runGit(t, dir, "update-ref", "-d", "refs/bugs/"+tracking)
	// The same local ticket under the remote is no tracking-only one.
	runGit(t, dir, "update-ref", "refs/remotes/origin/bugs/"+local, "refs/bugs/"+local)
	return local, tracking
}

func TestCountTicketsCountsLocalAndTrackingOnly(t *testing.T) {
	dir := testrepo.New(t)
	trackingOnlyTicket(t, dir)

	local, trackingOnly, err := CountTickets(dir)
	if err != nil || local != 1 || trackingOnly != 1 {
		t.Errorf("CountTickets = %d, %d, %v; want 1, 1", local, trackingOnly, err)
	}
}

func TestImportCopyCountsTrackingOnly(t *testing.T) {
	dir := testrepo.New(t)
	local, tracking := trackingOnlyTicket(t, dir)

	res := importCopy(t, dir)
	if res.TrackingOnly != 1 || res.Tickets != 1 {
		t.Errorf("result = %+v, want 1 ticket imported and 1 tracking-only", res)
	}
	snaps := importedSnapshots(t, dir)
	if _, ok := snaps[local]; !ok {
		t.Errorf("local ticket %s is not on the board", local)
	}
	if _, ok := snaps[tracking]; ok {
		t.Errorf("tracking-only ticket %s was imported", tracking)
	}
}

// A ref in git-bug's outdated 40-hex id format is listed and left alone.
func TestImportLeavesOutdatedRefs(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	outdated := "refs/bugs/" + id[:40]
	runGit(t, dir, "update-ref", outdated, "refs/bugs/"+id)

	res := importCopy(t, dir)
	if res.Tickets != 1 || !slices.Equal(res.Outdated, []string{outdated}) {
		t.Errorf("result = %+v, want 1 ticket imported and %s outdated", res, outdated)
	}
	if snaps := importedSnapshots(t, dir); len(snaps) != 1 {
		t.Errorf("board holds %d tasks, want 1", len(snaps))
	}
}

func importMove(t *testing.T, dir string) ImportResult {
	t.Helper()
	res, err := Import(dir, ImportMove)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	return res
}

// gitBugRefNames lists, one per line, the refs under refs/bugs, refs/identities
// and refs/remotes.
func gitBugRefNames(t *testing.T, dir string) string {
	t.Helper()
	return runGit(t, dir, "for-each-ref", "--format=%(refname)", "refs/bugs/", "refs/identities/", "refs/remotes/")
}

func TestImportMoveDeletesOldRefsAndKeepsABackup(t *testing.T) {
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
	if want := "Run tasker upgrade --copy to keep refs/bugs as it is."; !strings.HasSuffix(err.Error(), want) {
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

func TestImportRemovesALeftoverStagingRef(t *testing.T) {
	dir := testrepo.New(t)
	gitbugtest.Ticket(t, dir, "A", "")
	runGit(t, dir, "update-ref", "refs/tasker/upgrade", "refs/bugs/"+gitbugtest.Ticket(t, dir, "B", ""))

	if res := importCopy(t, dir); !res.StagingRemoved {
		t.Errorf("result = %+v, want StagingRemoved", res)
	}
	if got := gitbugtest.Head(t, dir, "tasker", "upgrade"); got != "" {
		t.Errorf("refs/tasker/upgrade = %s, want it deleted", got)
	}
}

// identitiesOnly leaves dir with a git-bug identity, also under
// refs/remotes/origin/identities, and no ticket. It returns the identity.
func identitiesOnly(t *testing.T, dir string) string {
	t.Helper()
	ticket := gitbugtest.Ticket(t, dir, "Gone", "")
	runGit(t, dir, "update-ref", "-d", "refs/bugs/"+ticket)
	id := runGit(t, dir, "config", "git-bug.identity")
	runGit(t, dir, "update-ref", "refs/remotes/origin/identities/"+id, "refs/identities/"+id)
	return id
}

func TestImportCopyBringsIdentitiesWithoutTickets(t *testing.T) {
	dir := testrepo.New(t)
	id := identitiesOnly(t, dir)

	if res := importCopy(t, dir); res.Identities != 1 {
		t.Errorf("result = %+v, want 1 identity imported", res)
	}
	r := openImported(t, dir)
	if _, err := r.board.ResolveRef(t.Context(), "identities", id); err != nil {
		t.Errorf("identity %s on the board: %v", id, err)
	}
}

func TestImportMoveIdentitiesWithoutTickets(t *testing.T) {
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
