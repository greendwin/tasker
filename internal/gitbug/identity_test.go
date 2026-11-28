package gitbug_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestIdentityCreatedFromGitConfig(t *testing.T) {
	dir := testrepo.New(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	first, err := r.Identity()
	if err != nil {
		t.Fatal(err)
	}
	second, err := r.Identity()
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Errorf("identity not reused: %q then %q", first, second)
	}
}

func TestIdentityWithoutGitConfigFails(t *testing.T) {
	dir := testrepo.NewBare(t)
	r, err := gitbug.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	_, err = r.Identity()
	if !errors.Is(err, gitbug.ErrNoIdentity) {
		t.Fatalf("err = %v, want ErrNoIdentity", err)
	}
	if !strings.Contains(err.Error(), `git config user.email`) {
		t.Errorf("error must point at the fix, got: %v", err)
	}
}
