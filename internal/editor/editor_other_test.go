//go:build !windows

package editor

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Off Windows there is no Git vim to fall back to: a missing vi is refused by
// name, so the hint tells the user to set an editor.
func TestViNotFoundOffWindowsNamesVi(t *testing.T) {
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("git is not on PATH")
	}
	dir := commandEnv(t, "vi")
	bin := t.TempDir()
	if err := os.Symlink(git, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)

	_, err = Command(dir)
	var nf *NotFoundError
	if !errors.As(err, &nf) || nf.Name != "vi" {
		t.Fatalf("err = %v, want NotFoundError for vi", err)
	}
	if msg := err.Error(); !strings.Contains(msg, `"vi"`) || !strings.Contains(msg, "core.editor") {
		t.Errorf("hint = %q, want it to name vi and how to set an editor", msg)
	}
}
