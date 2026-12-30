package gitbug

import (
	"errors"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

// remoteRepo is a temp repository with the named remotes and the git config
// pairs (key, value, ...) set.
func remoteRepo(t *testing.T, remotes []string, config ...string) string {
	t.Helper()
	dir := testrepo.New(t)
	for _, r := range remotes {
		runGit(t, dir, "remote", "add", r, "https://example.invalid/"+r)
	}
	for i := 0; i+1 < len(config); i += 2 {
		runGit(t, dir, "config", config[i], config[i+1])
	}
	return dir
}

func choose(t *testing.T, dir, flag string) (string, error) {
	t.Helper()
	cfg, err := loadConfig(dir)
	if err != nil {
		t.Fatal(err)
	}
	return chooseRemote(cfg, flag)
}

func TestChooseRemoteFlagWins(t *testing.T) {
	t.Parallel()

	dir := remoteRepo(t, []string{"origin", "b"}, "tasker.sync.remote", "b")
	got, err := choose(t, dir, "origin")
	if err != nil || got != "origin" {
		t.Errorf("chooseRemote = %q, %v; want origin", got, err)
	}
}

func TestChooseRemoteConfigThenOrigin(t *testing.T) {
	t.Parallel()

	dir := remoteRepo(t, []string{"origin", "b"}, "tasker.sync.remote", "b")
	if got, err := choose(t, dir, ""); err != nil || got != "b" {
		t.Errorf("with config: %q, %v; want b", got, err)
	}
	dir = remoteRepo(t, []string{"origin", "b"})
	if got, err := choose(t, dir, ""); err != nil || got != "origin" {
		t.Errorf("without config: %q, %v; want origin", got, err)
	}
}

func TestChooseRemoteOnlyRemote(t *testing.T) {
	t.Parallel()

	dir := remoteRepo(t, []string{"up"})
	if got, err := choose(t, dir, ""); err != nil || got != "up" {
		t.Errorf("chooseRemote = %q, %v; want up", got, err)
	}
}

func TestChooseRemoteErrors(t *testing.T) {
	t.Parallel()

	if _, err := choose(t, remoteRepo(t, nil), ""); !errors.Is(err, ErrNoRemote) {
		t.Errorf("no remotes: err = %v, want ErrNoRemote", err)
	}
	two := remoteRepo(t, []string{"a", "b"})
	_, err := choose(t, two, "")
	want := "tasker: choose a remote with --remote or git config tasker.sync.remote: a, b"
	if err == nil || err.Error() != want {
		t.Errorf("ambiguous: err = %v, want %q", err, want)
	}
	_, err = choose(t, two, "zz")
	want = `tasker: no remote named "zz"; remotes: a, b`
	if err == nil || err.Error() != want {
		t.Errorf("flag: err = %v, want %q", err, want)
	}
	cfgd := remoteRepo(t, []string{"a", "b"}, "tasker.sync.remote", "zz")
	_, err = choose(t, cfgd, "")
	want = `tasker: tasker.sync.remote names no remote: "zz"; remotes: a, b`
	if err == nil || err.Error() != want {
		t.Errorf("config: err = %v, want %q", err, want)
	}
}

func TestRemoteWithoutURLIsNoRemote(t *testing.T) {
	t.Parallel()

	// What a global config's remote.origin.tagopt makes: a section, no remote.
	dir := remoteRepo(t, nil, "remote.origin.tagopt", "--no-tags")
	if _, err := choose(t, dir, ""); !errors.Is(err, ErrNoRemote) {
		t.Errorf("choose = %v, want ErrNoRemote", err)
	}
	r := openJournal(t, dir)
	if has, err := r.HasRemote(); err != nil || has {
		t.Errorf("HasRemote = %v, %v; want false", has, err)
	}

	// Beside a real one it is not chosen, and does not make the choice unclear.
	dir = remoteRepo(t, []string{"backup"}, "remote.origin.tagopt", "--no-tags")
	if got, err := choose(t, dir, ""); err != nil || got != "backup" {
		t.Errorf("choose = %q, %v; want the only remote with a url", got, err)
	}
	if has, err := openJournal(t, dir).HasRemote(); err != nil || !has {
		t.Errorf("HasRemote = %v, %v; want true", has, err)
	}

	// Named by the user, it behaves as before.
	dir = remoteRepo(t, nil, "remote.origin.tagopt", "--no-tags")
	if got, err := choose(t, dir, "origin"); err != nil || got != "origin" {
		t.Errorf("choose by flag = %q, %v; want origin", got, err)
	}
}
