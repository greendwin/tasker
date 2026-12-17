package gitbug

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/git-bug/git-bug/repository"
)

// commitStoreAt opens the object store of the repository at dir.
func commitStoreAt(t *testing.T, dir string) (commitStore, string) {
	t.Helper()
	gitDir := filepath.Join(dir, ".git")
	repo, err := repository.OpenDefault(gitDir, "git-bug")
	if err != nil {
		t.Fatal(err)
	}
	return repo.(*repository.ComposedRepo).RepoData.(*repository.GoGitRepo), gitDir
}

func toHash(s string) repository.Hash { return repository.Hash(s) }

func TestRelate(t *testing.T) {
	dir := newClone(t, newRemote(t))
	id := writeTask(t, dir, "A")
	c1 := refOf(t, dir, boardRefName)
	editTask(t, dir, id, "A2")
	c2 := refOf(t, dir, boardRefName)
	editTask(t, dir, id, "A3")
	c3 := refOf(t, dir, boardRefName)
	runGit(t, dir, "update-ref", boardRefName, c1)
	editTask(t, dir, id, "A-other")
	c4 := refOf(t, dir, boardRefName)
	_, gitDir := commitStoreAt(t, dir)

	for _, tc := range []struct {
		name          string
		local, remote string
		want          relation
	}{
		{"equal", c2, c2, relEqual},
		{"both absent", "", "", relEqual},
		{"ahead", c2, c1, relAhead},
		{"remote absent", c2, "", relAhead},
		{"behind", c1, c2, relBehind},
		{"local absent", "", c2, relBehind},
		{"diverged", c3, c4, relDiverged},
	} {
		got, err := relate(gitDir, toHash(tc.local), toHash(tc.remote))
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestChangedHeadsNewAndEdited(t *testing.T) {
	dir := newClone(t, newRemote(t))
	a := writeTask(t, dir, "A")
	c1 := refOf(t, dir, boardRefName)
	editTask(t, dir, a, "A edited")
	b := writeTask(t, dir, "B")
	c2 := refOf(t, dir, boardRefName)
	s, _ := commitStoreAt(t, dir)

	got, err := changedHeads(t.Context(), s, toHash(c2), toHash(c1))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{a, b}
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("changedHeads(C2, C1) = %v, want %v", got, want)
	}
	got, err = changedHeads(t.Context(), s, toHash(c1), toHash(c2))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{a}) {
		t.Fatalf("changedHeads(C1, C2) = %v, want [%s]", got, a)
	}
	got, err = changedHeads(t.Context(), s, toHash(c1), "")
	if err != nil || !slices.Equal(got, []string{a}) {
		t.Fatalf("changedHeads(C1, empty) = %v, %v", got, err)
	}
}

func TestDivergedSidesSharedBase(t *testing.T) {
	dir := newClone(t, newRemote(t))
	a := writeTask(t, dir, "A")
	base := refOf(t, dir, boardRefName)
	editTask(t, dir, a, "A here")
	here := refOf(t, dir, boardRefName)
	runGit(t, dir, "update-ref", boardRefName, base)
	r := writeTask(t, dir, "R")
	remote := refOf(t, dir, boardRefName)
	s, gitDir := commitStoreAt(t, dir)

	hereOnly, remoteOnly, err := divergedSides(t.Context(), s, gitDir, toHash(here), toHash(remote))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(hereOnly, []string{a}) || !slices.Equal(remoteOnly, []string{r}) {
		t.Fatalf("hereOnly %v, remoteOnly %v; want [%s], [%s]", hereOnly, remoteOnly, a, r)
	}
}

func TestDivergedSidesUnrelatedChains(t *testing.T) {
	dir := newClone(t, newRemote(t))
	writeTask(t, dir, "S")
	base := refOf(t, dir, boardRefName)
	h := writeTask(t, dir, "H")
	hereTree := runGit(t, dir, "rev-parse", boardRefName+"^{tree}")
	runGit(t, dir, "update-ref", boardRefName, base)
	r := writeTask(t, dir, "R")
	remoteTree := runGit(t, dir, "rev-parse", boardRefName+"^{tree}")
	here := runGit(t, dir, "commit-tree", "-m", "here", hereTree)
	remote := runGit(t, dir, "commit-tree", "-m", "remote", remoteTree)
	s, gitDir := commitStoreAt(t, dir)

	hereOnly, remoteOnly, err := divergedSides(t.Context(), s, gitDir, toHash(here), toHash(remote))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(hereOnly, []string{h}) || !slices.Equal(remoteOnly, []string{r}) {
		t.Fatalf("hereOnly %v, remoteOnly %v; want [%s], [%s]", hereOnly, remoteOnly, h, r)
	}
}

func TestDivergedSidesUnknownCommitErrs(t *testing.T) {
	dir := newClone(t, newRemote(t))
	writeTask(t, dir, "A")
	head := refOf(t, dir, boardRefName)
	s, gitDir := commitStoreAt(t, dir)
	_, _, err := divergedSides(t.Context(), s, gitDir, toHash(head), toHash("0123456789012345678901234567890123456789"))
	if err == nil || !strings.Contains(err.Error(), "exited 128") {
		t.Errorf("err = %v, want exited 128", err)
	}
}
