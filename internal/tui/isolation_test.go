package tui_test

import (
	"os/exec"
	"strings"
	"testing"
)

// TestTUIDoesNotImportApp keeps the TUI reaching the app only through its
// Source interface: importing app would bring app and gitbug into the TUI's
// dependency graph, and the only thing it ever took from app was a sentinel
// error that lives in package task.
func TestTUIDoesNotImportApp(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on PATH, cannot inspect the import graph")
	}

	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	deps := strings.Fields(string(out))
	if len(deps) == 0 {
		t.Fatal("go list reported no dependencies; the check would pass vacuously")
	}
	for _, dep := range deps {
		if strings.HasSuffix(dep, "/internal/app") || strings.HasSuffix(dep, "/internal/gitbug") {
			t.Errorf("internal/tui depends on %s; it must reach the app through Source only", dep)
		}
	}
}
