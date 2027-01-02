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

	gbidentity "github.com/greendwin/tasker/internal/gitbug/engine/entities/identity"
	"github.com/greendwin/tasker/internal/gitbug/engine/repository"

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

	dir := testrepo.New(t)
	trackingOnlyTicket(t, dir)

	local, trackingOnly, identities, err := CountTickets(dir)
	if err != nil || local != 1 || trackingOnly != 1 || identities != 1 {
		t.Errorf("CountTickets = %d, %d, %d, %v; want 1, 1, 1", local, trackingOnly, identities, err)
	}
}

func TestImportCopyCountsTrackingOnly(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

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

func TestImportRemovesALeftoverStagingRef(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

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

func TestParseOldRef(t *testing.T) {
	t.Parallel()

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

func TestUserIdentityErrorWording(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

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

func TestImportRefusesAStagingRefHoldingTheOnlyCopy(t *testing.T) {
	t.Parallel()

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
	t.Parallel()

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
	t.Parallel()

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

func TestCountTicketsCountsIdentitiesOnlyUnderATrackingRef(t *testing.T) {
	t.Parallel()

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
