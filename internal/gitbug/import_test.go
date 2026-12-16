package gitbug

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gbidentity "github.com/git-bug/git-bug/entities/identity"
	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"

	"github.com/greendwin/tasker/internal/gitbugtest"
	"github.com/greendwin/tasker/internal/task"
	"github.com/greendwin/tasker/internal/testrepo"
)

// openImported opens dir's board at refs/tasker/data with the board's own
// cache namespace, closed when the test ends.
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

func TestCountTicketsCountsLocalTrackingOnlyAndIdentities(t *testing.T) {
	dir := testrepo.New(t)
	trackingOnlyTicket(t, dir)

	local, trackingOnly, identities, err := CountTickets(dir)
	if err != nil || local != 1 || trackingOnly != 1 || identities != 1 {
		t.Errorf("CountTickets = %d, %d, %d, %v; want 1, 1, 1", local, trackingOnly, identities, err)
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

// backups lists the backup bundles in dir's git directory.
func backups(t *testing.T, dir string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(dir, ".git", "tasker", "backup-*.bundle"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// refValues is every ref of dir under patterns with its commit, one per line.
func refValues(t *testing.T, dir string, patterns ...string) string {
	t.Helper()
	return runGit(t, dir, append([]string{"for-each-ref", "--format=%(refname) %(objectname)"}, patterns...)...)
}

// damagedOnTop stores a commit whose tree holds junk, with head as its
// parent, and returns its hash: an entity at it cannot be read.
func damagedOnTop(t *testing.T, dir, head string) string {
	t.Helper()
	junk := runGitIn(t, dir, "junk\n", "hash-object", "-w", "--stdin")
	tree := runGitIn(t, dir, "100644 blob "+junk+"\tjunk\n", "mktree")
	return runGit(t, dir, "commit-tree", tree, "-p", head, "-m", "test: damage")
}

// damage moves refs/<ns>/<id> onto a damaged commit and drops git-bug's
// cache, so git-bug reads the entity afresh and finds it unreadable.
func damage(t *testing.T, dir, ns, id string) {
	t.Helper()
	head := runGit(t, dir, "rev-parse", "refs/"+ns+"/"+id)
	runGit(t, dir, "update-ref", "refs/"+ns+"/"+id, damagedOnTop(t, dir, head), head)
	if err := os.RemoveAll(filepath.Join(dir, ".git", oldNamespace)); err != nil {
		t.Fatal(err)
	}
}

// branchLikeOldRef is a branch of remote origin named like a tracking ref; it
// is not an old ref: its key is no entity id.
const branchLikeOldRef = "refs/remotes/origin/bugs/fix-login"

func TestImportMoveLeavesABranchNamedLikeAnOldRef(t *testing.T) {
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

func TestParseOldRef(t *testing.T) {
	id := strings.Repeat("ab", 32)
	for name, want := range map[string][3]string{
		"refs/bugs/" + id:                  {"", bugsNamespace, id},
		"refs/identities/" + id:            {"", "identities", id},
		"refs/remotes/origin/bugs/" + id:   {"origin", bugsNamespace, id},
		"refs/remotes/up/identities/" + id: {"up", "identities", id},
		"refs/bugs/fix-login":              {},
		"refs/bugs/" + id[:40]:             {},
		"refs/bugs/" + strings.ToUpper(id): {},
		"refs/bugs/" + id + "/x":           {},
		branchLikeOldRef:                   {},
		"refs/remotes/origin/heads/" + id:  {},
		"refs/remotes/a/b/bugs/" + id:      {},
		"refs/remotes//bugs/" + id:         {},
		"refs/heads/" + id:                 {},
		"bugs/" + id:                       {},
	} {
		remote, ns, key, ok := parseOldRef(name)
		if ok != (want != [3]string{}) || [3]string{remote, ns, key} != want {
			t.Errorf("parseOldRef(%s) = %q, %q, %q, %v; want %q", name, remote, ns, key, ok, want)
		}
	}
}

// A tracking ref that cannot be merged into a readable local ticket stops a
// move before the import: nothing is written or deleted.
func TestImportMoveMergeFailureChangesNothing(t *testing.T) {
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
	for _, want := range []string{tracking, "git update-ref -d <ref>", "merged already: none"} {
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

func TestBackupNeverReplacesAFile(t *testing.T) {
	folder := t.TempDir()
	taken := filepath.Join(folder, "backup-20261209-120000.bundle")
	if err := os.WriteFile(taken, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"backup-20261209-120000-2.bundle", "backup-20261209-120000-3.bundle"} {
		got, err := reserveBackup(folder, "20261209-120000")
		if err != nil {
			t.Fatal(err)
		}
		if got != filepath.Join(folder, want) {
			t.Errorf("reserved %s, want %s", got, want)
		}
	}
	if b, _ := os.ReadFile(taken); string(b) != "keep" {
		t.Errorf("the existing backup holds %q", b)
	}
}

// The bundle is written under a temporary name and renamed when complete, so
// a backup-*.bundle is always a whole backup; a failed one leaves nothing.
func TestBackupLeavesOnlyWholeBundles(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	gitDir := filepath.Join(dir, ".git")
	folder := filepath.Join(gitDir, "tasker")

	if _, err := backupOldRefs(gitDir, []string{"refs/bugs/" + strings.Repeat("c", 64)}); err == nil {
		t.Fatal("a backup of a missing ref succeeded")
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 0 {
		t.Errorf("a failed backup left %v", entries)
	}

	// A step failing after git has written the bundle, before the rename.
	bundled := errors.New("test: stop after the bundle")
	prev := bundleHook
	t.Cleanup(func() { bundleHook = prev })
	bundleHook = func(tmpPath string) error {
		if _, err := os.Stat(tmpPath); err != nil {
			t.Errorf("the hook ran with no bundle at %s: %v", tmpPath, err)
		}
		return bundled
	}
	_, err := backupOldRefs(gitDir, []string{"refs/bugs/" + id})
	bundleHook = prev
	if !errors.Is(err, bundled) {
		t.Fatalf("backup: %v, want the hook's error", err)
	}
	if entries, _ := os.ReadDir(folder); len(entries) != 0 {
		t.Errorf("a backup stopped before the rename left %v", entries)
	}

	path, err := backupOldRefs(gitDir, []string{"refs/bugs/" + id})
	if err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || filepath.Join(folder, entries[0].Name()) != path {
		t.Errorf("the backup folder holds %v, want %s alone", entries, path)
	}
	runGit(t, dir, "bundle", "verify", "--quiet", path)
}

// writeAged writes "old" to path and sets its times age ago.
func writeAged(t *testing.T, path string, age time.Duration) {
	t.Helper()
	if err := os.WriteFile(path, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	then := time.Now().Add(-age)
	if err := os.Chtimes(path, then, then); err != nil {
		t.Fatal(err)
	}
}

// A backup-*.tmp an interrupted backup left more than staleBackupAge ago is
// removed by the next one; the bundles stay.
func TestBackupRemovesStaleTemporaries(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	gitDir := filepath.Join(dir, ".git")
	folder := filepath.Join(gitDir, "tasker")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(folder, "backup-20260101-000000-123.tmp")
	staleLock := filepath.Join(folder, "backup-20260101-000000-123.tmp.lock")
	kept := filepath.Join(folder, "backup-20260101-000000.bundle")
	for _, f := range []string{stale, staleLock, kept} {
		writeAged(t, f, staleBackupAge+time.Hour)
	}

	if _, err := backupOldRefs(gitDir, []string{"refs/bugs/" + id}); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{stale, staleLock} {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", f, err)
		}
	}
	if b, err := os.ReadFile(kept); err != nil || string(b) != "old" {
		t.Errorf("%s holds %q, %v; want it untouched", kept, b, err)
	}
}

// The stale backup-*.tmp files are found by name, not by a glob over the
// whole path: a repository whose path holds an unclosed [ (a bad pattern)
// still backs up and still loses its stale temporaries.
func TestBackupRemovesStaleTemporariesUnderAPatternPath(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	moved := filepath.Join(t.TempDir(), "proj[old")
	if err := os.Rename(dir, moved); err != nil {
		t.Fatal(err)
	}
	gitDir := filepath.Join(moved, ".git")
	folder := filepath.Join(gitDir, "tasker")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(folder, "backup-x.tmp")
	writeAged(t, stale, staleBackupAge+time.Hour)

	if _, err := backupOldRefs(gitDir, []string{"refs/bugs/" + id}); err != nil {
		t.Fatalf("backup under %s: %v", moved, err)
	}
	if _, err := os.Stat(stale); !os.IsNotExist(err) {
		t.Errorf("%s is still there: %v", stale, err)
	}
}

func TestUserIdentityErrorWording(t *testing.T) {
	broken := errors.New("broken")
	for _, tc := range []struct {
		name string
		ids  []string
		err  error
		has  []string
	}{
		{"one id", []string{"abc"}, broken, []string{
			"cannot read your git-bug identity abc (git-bug.identity)", "broken", "git config --unset git-bug.identity"}},
		{"no id", nil, broken, []string{"reading git config failed: broken", "git config --get-all git-bug.identity"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := userIdentityError(tc.ids, tc.err)
			for _, h := range tc.has {
				if !strings.Contains(got.Error(), h) {
					t.Errorf("%q does not hold %q", got, h)
				}
			}
			if !errors.Is(got, tc.err) {
				t.Errorf("%v does not wrap %v", got, tc.err)
			}
		})
	}
	t.Run("several ids, none read", func(t *testing.T) {
		got := userIdentityError(nil, gbidentity.ErrMultipleIdentitiesSet)
		if !strings.HasPrefix(got.Error(), "tasker: git-bug.identity is set more than once, and") {
			t.Errorf("got %q", got)
		}
	})
	t.Run("several ids", func(t *testing.T) {
		got := userIdentityError([]string{"a", "b"}, gbidentity.ErrMultipleIdentitiesSet)
		want := "tasker: git-bug.identity is set more than once (a, b), and merging the remotes' tasks needs one: multiple user identities set\n" +
			"Keep one with git config --unset-all git-bug.identity and git config git-bug.identity <id>, then run tasker upgrade again."
		if got.Error() != want {
			t.Errorf("got\n%s\nwant\n%s", got, want)
		}
		if strings.Contains(got.Error(), "cannot read") {
			t.Errorf("%q says cannot read", got)
		}
		if !errors.Is(got, gbidentity.ErrMultipleIdentitiesSet) {
			t.Errorf("%v does not wrap ErrMultipleIdentitiesSet", got)
		}
	})
}

func TestImportKeepsTaskerParentAndCategory(t *testing.T) {
	dir := testrepo.New(t)
	cat := gitbugtest.Ticket(t, dir, "Features", "")
	gitbugtest.Label(t, dir, cat, task.KindPrefix+task.KindCategory)
	story := gitbugtest.Ticket(t, dir, "Story", "")
	gitbugtest.Label(t, dir, story, task.CatPrefix+cat)
	child := gitbugtest.Ticket(t, dir, "Child", "")
	gitbugtest.Label(t, dir, child, task.ParentPrefix+story)

	importCopy(t, dir)

	snaps := importedSnapshots(t, dir)
	if got := task.ParseLabels(snaps[child].Labels).Parent; got != story {
		t.Errorf("child parent = %q, want %s", got, story)
	}
	if got := task.ParseLabels(snaps[story].Labels).Cat; got != cat {
		t.Errorf("story category = %q, want %s", got, cat)
	}
	if got := task.ParseLabels(snaps[cat].Labels).Kind; got != task.KindCategory {
		t.Errorf("category kind = %q, want %s", got, task.KindCategory)
	}
}

func TestImportMoveAfterACarriedIdentity(t *testing.T) {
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

func TestImportRefusesAStagingRefHoldingTheOnlyCopy(t *testing.T) {
	dir := testrepo.New(t)
	// A commit to stand for the staged board.
	commit := runGit(t, dir, "commit-tree", "-m", "staged", "4b825dc642cb6eb9a060e54bf8d69288fbee4904")
	runGit(t, dir, "update-ref", "refs/tasker/upgrade", strings.TrimSpace(commit))

	_, err := Import(dir, ImportCopy)
	want := "tasker: refs/tasker/upgrade holds an unfinished tasker 0.5 upgrade and there is no board; run tasker 0.5's tasker upgrade to finish it, or delete the ref by hand"
	if err == nil || err.Error() != want {
		t.Fatalf("Import: %v, want %q", err, want)
	}
	if got := gitbugtest.Head(t, dir, "tasker", "upgrade"); got != strings.TrimSpace(commit) {
		t.Errorf("refs/tasker/upgrade = %q, want it kept", got)
	}
	if got := boardTip(t, dir); got != "" {
		t.Errorf("board = %s, want none", got)
	}
}

// A ticket's author whose identity only a fetch brought, under
// refs/remotes/origin/identities, comes along with copy.
func TestImportCopyBringsIdentitiesOnlyInTrackingRefs(t *testing.T) {
	first := testrepo.New(t)
	id := gitbugtest.Ticket(t, first, "Shared", "")
	gitbugtest.Comment(t, first, id, "by the author")
	author := runGit(t, first, "config", "git-bug.identity")

	second := testrepo.New(t)
	runGit(t, second, "fetch", "--quiet", first,
		"+refs/identities/*:refs/remotes/origin/identities/*", "+refs/bugs/*:refs/bugs/*")

	res := importCopy(t, second)
	if res.Tickets != 1 || res.Identities != 1 {
		t.Errorf("result = %+v, want 1 ticket and 1 identity", res)
	}
	r := openImported(t, second)
	if _, err := r.board.ResolveRef(t.Context(), "identities", author); err != nil {
		t.Errorf("identity %s on the board: %v", author, err)
	}
	snap, ok := importedSnapshots(t, second)[id]
	if !ok || len(snap.Comments) != 1 || snap.Comments[0].Author == "" {
		t.Errorf("board ticket = %+v (found %v), want its comment with an author", snap, ok)
	}
}

func TestTrackingIdentitiesLocalWinsThenFirstRemoteByName(t *testing.T) {
	heads := oldHeads{"identities": {"local": "l0"}}
	remotes := map[string]oldHeads{
		"upstream": {"identities": {"local": "l1", "both": "u", "only-up": "u2"}},
		"origin":   {"identities": {"both": "o", "bugs-less": "o2"}},
	}
	got := trackingIdentities(heads, remotes)
	want := map[string]repository.Hash{"both": "o", "only-up": "u2", "bugs-less": "o2"}
	if !maps.Equal(got, want) {
		t.Errorf("trackingIdentities = %v, want %v", got, want)
	}
}

// A merge failure stops the move before the import; a remote merged before it
// stays merged into refs/bugs, as with git bug pull, and the error says so.
func TestMoveMergeFailureNamesTheMergedRemotes(t *testing.T) {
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
	for _, want := range []string{bad, "merged already: origin\n"} {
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

// Another run's backup-*.tmp and its lock, younger than staleBackupAge, may
// be a backup in progress: they stay. Older ones go.
func TestBackupKeepsAnotherRunsFreshTemporaries(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	gitDir := filepath.Join(dir, ".git")
	folder := filepath.Join(gitDir, "tasker")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	fresh := []string{filepath.Join(folder, "backup-x.tmp"), filepath.Join(folder, "backup-x.tmp.lock")}
	stale := []string{filepath.Join(folder, "backup-y.tmp"), filepath.Join(folder, "backup-y.tmp.lock")}
	for _, f := range fresh {
		writeAged(t, f, 0)
	}
	for _, f := range stale {
		writeAged(t, f, 25*time.Hour)
	}

	if _, err := backupOldRefs(gitDir, []string{"refs/bugs/" + id}); err != nil {
		t.Fatal(err)
	}
	for _, f := range fresh {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("%s is gone: %v", f, err)
		}
	}
	for _, f := range stale {
		if _, err := os.Stat(f); !os.IsNotExist(err) {
			t.Errorf("%s is still there: %v", f, err)
		}
	}
}

// A failed backup removes its own temporary bundle and the lock git bundle
// left beside it, and leaves another run's alone.
func TestBackupRemovesItsOwnTemporaryOnFailure(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	gitDir := filepath.Join(dir, ".git")
	folder := filepath.Join(gitDir, "tasker")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(folder, "backup-other.tmp")
	writeAged(t, other, 0)
	stop := errors.New("test: stop after the bundle")
	prev := bundleHook
	t.Cleanup(func() { bundleHook = prev })
	bundleHook = func(tmpPath string) error {
		// As git bundle leaves it when interrupted.
		if err := os.WriteFile(tmpPath+".lock", nil, 0o644); err != nil {
			t.Fatal(err)
		}
		return stop
	}

	if _, err := backupOldRefs(gitDir, []string{"refs/bugs/" + id}); !errors.Is(err, stop) {
		t.Fatalf("backup: %v, want the hook's error", err)
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != filepath.Base(other) {
		t.Errorf("the backup folder holds %v, want %s alone", entries, other)
	}
}

// A ref in git-bug's outdated 40-hex id format is listed, and left by a move.
func TestMoveLeavesOutdatedRefs(t *testing.T) {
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
	defer func() { _ = old.Close() }()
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

func TestCountTicketsCountsIdentitiesOnlyUnderATrackingRef(t *testing.T) {
	dir := testrepo.New(t)
	id := gitbugtest.Ticket(t, dir, "A", "")
	ident := strings.TrimSpace(runGit(t, dir, "for-each-ref", "--format=%(refname)", "refs/identities/"))
	runGit(t, dir, "update-ref", "refs/remotes/origin/identities/"+strings.TrimPrefix(ident, "refs/identities/"), ident)
	runGit(t, dir, "update-ref", "-d", ident)
	runGit(t, dir, "update-ref", "-d", "refs/bugs/"+id)

	if _, _, identities, err := CountTickets(dir); err != nil || identities != 1 {
		t.Errorf("identities = %d, %v; want 1", identities, err)
	}
}
