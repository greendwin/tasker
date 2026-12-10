package gitbug_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

// newWorktree is a repository with one commit and a linked worktree of it.
func newWorktree(t *testing.T, branch string) (main, wt string) {
	t.Helper()
	main = testrepo.New(t)
	git(t, main, "commit", "--allow-empty", "-m", "init")
	wt = filepath.Join(t.TempDir(), "wt")
	args := []string{"worktree", "add"}
	if branch != "" {
		args = append(args, "-b", branch)
	}
	git(t, main, append(args, wt)...)
	return main, wt
}

func expectBoardOnly(t *testing.T, dir string) {
	t.Helper()
	if gitOut(t, dir, "for-each-ref", "refs/tasker/data") == "" {
		t.Error("refs/tasker/data is missing")
	}
	if got := gitOut(t, dir, "for-each-ref", "refs/bugs/"); got != "" {
		t.Errorf("refs/bugs/ was written:\n%s", got)
	}
}

func TestWorktreeConfigPicksTheStorage(t *testing.T) {
	main, wt := newWorktree(t, "")
	setStorage(t, main, "")
	git(t, main, "config", "extensions.worktreeConfig", "true")
	git(t, wt, "config", "--worktree", "tasker.storage", "board")
	create(t, wt, "x")
	expectBoardOnly(t, main)
}

func TestWorktreeSubdirReadsTheWorktreeConfig(t *testing.T) {
	main, wt := newWorktree(t, "")
	setStorage(t, main, "")
	git(t, main, "config", "extensions.worktreeConfig", "true")
	git(t, wt, "config", "--worktree", "tasker.storage", "board")
	sub := filepath.Join(wt, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	create(t, sub, "x")
	expectBoardOnly(t, main)
}

func TestWorktreeAuthorFromWorktreeConfig(t *testing.T) {
	main, wt := newWorktree(t, "")
	setStorage(t, main, "board")
	git(t, main, "config", "extensions.worktreeConfig", "true")
	git(t, wt, "config", "--worktree", "user.name", "WT User")
	create(t, wt, "x")
	if got := gitOut(t, main, "log", "-1", "--format=%an", "refs/tasker/data"); got != "WT User" {
		t.Errorf("author = %q, want %q", got, "WT User")
	}
}

func TestIncludeIfOnBranchMatchesTheWorktree(t *testing.T) {
	main, wt := newWorktree(t, "side")
	setStorage(t, main, "")
	file := filepath.Join(t.TempDir(), "board.conf")
	if err := os.WriteFile(file, []byte("[tasker]\n\tstorage = board\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, main, "config", "includeIf.onbranch:side.path", filepath.ToSlash(file))
	create(t, wt, "x")
	expectBoardOnly(t, main)
}

func TestIncludeIfGitdirMatchesTheGitDir(t *testing.T) {
	main, wt := newWorktree(t, "")
	setStorage(t, main, "")
	file := filepath.Join(t.TempDir(), "board.conf")
	if err := os.WriteFile(file, []byte("[tasker]\n\tstorage = board\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	phys, err := filepath.EvalSymlinks(main)
	if err != nil {
		t.Fatal(err)
	}
	// A trailing "/" matches every git directory below it, as git documents.
	git(t, main, "config", "includeIf.gitdir:"+filepath.ToSlash(phys)+"/.path", filepath.ToSlash(file))
	create(t, wt, "x")
	expectBoardOnly(t, main)
}

// A start directory that is a symlink into a repository's subfolder is found
// as repository.FindGitDir finds it: through the resolved path.
func TestOpenThroughASymlinkIntoASubfolder(t *testing.T) {
	repo := testrepo.New(t)
	setStorage(t, repo, "board")
	sub := filepath.Join(repo, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(sub, link); err != nil {
		t.Skipf("cannot create symlinks: %v", err)
	}
	create(t, link, "x")
	expectBoardOnly(t, repo)
}

// A bare repository reads its own config. NewBare is only the clean git
// environment and a directory to run git init from; the repository under test
// is the bare one made inside a temporary folder.
func TestBareRepoReadsItsConfig(t *testing.T) {
	src := testrepo.NewBare(t)
	bare := filepath.Join(t.TempDir(), "bare.git")
	git(t, src, "init", "--quiet", "--bare", bare)
	git(t, bare, "config", "tasker.storage", "board")
	git(t, bare, "config", "user.name", "Test User")
	git(t, bare, "config", "user.email", "test@example.com")
	create(t, bare, "x")
	expectBoardOnly(t, bare)
}

// A git directory nested under a worktree reads its own config, not the outer
// repository's.
func TestNestedBareRepoReadsItsOwnConfig(t *testing.T) {
	outer := testrepo.New(t)
	setStorage(t, outer, "bogus")
	inner := filepath.Join(outer, "inner.git")
	git(t, outer, "init", "--quiet", "--bare", inner)
	git(t, inner, "config", "tasker.storage", "board")
	git(t, inner, "config", "user.name", "Test User")
	git(t, inner, "config", "user.email", "test@example.com")
	create(t, inner, "x")
	expectBoardOnly(t, inner)
}

// A .git folder that is not a git directory is skipped, as git does.
func TestNonGitDotGitFolderIsSkipped(t *testing.T) {
	outer := testrepo.New(t)
	setStorage(t, outer, "board")
	sub := filepath.Join(outer, "sub")
	if err := os.MkdirAll(filepath.Join(sub, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	create(t, sub, "x")
	expectBoardOnly(t, outer)
}
