package cli

import (
	"bytes"
	"strings"
	"testing"
)

func TestTUIRefusesWithoutATerminal(t *testing.T) {
	t.Parallel()

	var out, errb bytes.Buffer
	// Not a repository: had the command opened one, the error would differ.
	if code := Run([]string{"tui"}, &out, &errb, t.TempDir()); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if errb.String() != "tasker: tui needs a terminal\n" {
		t.Errorf("stderr = %q", errb.String())
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q, want empty", out.String())
	}
}

func TestTUIRejectsArguments(t *testing.T) {
	t.Parallel()

	var out, errb bytes.Buffer
	if code := Run([]string{"tui", "x"}, &out, &errb, t.TempDir()); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if !strings.Contains(errb.String(), "unknown command") && !strings.Contains(errb.String(), "accepts 0 arg") {
		t.Errorf("stderr = %q, want cobra's argument error", errb.String())
	}
}

func TestTUIHelpIsNoLongerReadOnly(t *testing.T) {
	t.Parallel()

	var out, errb bytes.Buffer
	if code := Run([]string{"tui", "--help"}, &out, &errb, t.TempDir()); code != 0 {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	if strings.Contains(out.String(), "read-only") {
		t.Errorf("help still says read-only:\n%s", out.String())
	}
}
