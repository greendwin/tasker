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

// expectAuthor checks that the last board commit has author name want: the
// user.name of the config tasker read.
func expectAuthor(t *testing.T, dir, want string) {
	t.Helper()
	if got := gitOut(t, dir, "log", "-1", "--format=%an", "refs/tasker/data"); got != want {
		t.Errorf("author = %q, want %q", got, want)
	}
}

// includeFile is a config file setting user.name to name, for includeIf.
func includeFile(t *testing.T, name string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "user.conf")
	if err := os.WriteFile(file, []byte("[user]\n\tname = "+name+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestWorktreeAuthorFromWorktreeConfig(t *testing.T) {
	t.Parallel()

	main, wt := newWorktree(t, "")
	git(t, main, "config", "extensions.worktreeConfig", "true")
	git(t, wt, "config", "--worktree", "user.name", "WT User")
	create(t, wt, "x")
	expectAuthor(t, main, "WT User")
}

func TestWorktreeSubdirReadsTheWorktreeConfig(t *testing.T) {
	t.Parallel()

	main, wt := newWorktree(t, "")
	git(t, main, "config", "extensions.worktreeConfig", "true")
	git(t, wt, "config", "--worktree", "user.name", "WT User")
	sub := filepath.Join(wt, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	create(t, sub, "x")
	expectAuthor(t, main, "WT User")
}

func TestIncludeIfOnBranchMatchesTheWorktree(t *testing.T) {
	t.Parallel()

	main, wt := newWorktree(t, "side")
	git(t, main, "config", "includeIf.onbranch:side.path", filepath.ToSlash(includeFile(t, "Side User")))
	create(t, wt, "x")
	expectAuthor(t, main, "Side User")
}

func TestIncludeIfGitdirMatchesTheGitDir(t *testing.T) {
	t.Parallel()

	main, wt := newWorktree(t, "")
	phys, err := filepath.EvalSymlinks(main)
	if err != nil {
		t.Fatal(err)
	}
	// A trailing "/" matches every git directory below it, as git documents.
	git(t, main, "config", "includeIf.gitdir:"+filepath.ToSlash(phys)+"/.path", filepath.ToSlash(includeFile(t, "Included User")))
	create(t, wt, "x")
	expectAuthor(t, main, "Included User")
}

// A start directory that is a symlink into a repository's subfolder is found
// as repository.FindGitDir finds it: through the resolved path.
func TestOpenThroughASymlinkIntoASubfolder(t *testing.T) {
	t.Parallel()

	repo := testrepo.New(t)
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
	t.Parallel()

	src := testrepo.NewBare(t)
	bare := filepath.Join(t.TempDir(), "bare.git")
	git(t, src, "init", "--quiet", "--bare", bare)
	git(t, bare, "config", "user.name", "Test User")
	git(t, bare, "config", "user.email", "test@example.com")
	create(t, bare, "x")
	expectBoardOnly(t, bare)
}

// A git directory nested under a worktree reads its own config, not the outer
// repository's.
func TestNestedBareRepoReadsItsOwnConfig(t *testing.T) {
	t.Parallel()

	outer := testrepo.New(t)
	inner := filepath.Join(outer, "inner.git")
	git(t, outer, "init", "--quiet", "--bare", inner)
	git(t, inner, "config", "user.name", "Inner User")
	git(t, inner, "config", "user.email", "inner@example.com")
	create(t, inner, "x")
	expectBoardOnly(t, inner)
	expectAuthor(t, inner, "Inner User")
}

// A .git folder that is not a git directory is skipped, as git does.
func TestNonGitDotGitFolderIsSkipped(t *testing.T) {
	t.Parallel()

	outer := testrepo.New(t)
	sub := filepath.Join(outer, "sub")
	if err := os.MkdirAll(filepath.Join(sub, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	create(t, sub, "x")
	expectBoardOnly(t, outer)
}
