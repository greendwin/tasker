//go:build windows

package gitbug

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A move cancelled while it waits out a refused rename reports the
// cancellation, not the rename's error.
func TestMoveCancelledDuringRenameRetryReturnsCtxErr(t *testing.T) {
	b, dir := newBoardRef(t)
	tree := emptyTree(t, b)
	bg := context.Background()
	c1, err := b.commit(bg, tree, "", "one", testWho)
	if err != nil {
		t.Fatal(err)
	}
	c2, err := b.commit(bg, tree, c1, "two", testWho)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.move(bg, "", c1); err != nil {
		t.Fatal(err)
	}

	ref := filepath.Join(dir, ".git", "refs", "tasker", "data")
	if err := os.Chmod(ref, 0o444); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(ref, 0o644) })

	ctx, cancel := context.WithCancel(bg)
	defer cancel()
	onRenameRefused = cancel // serial: a package-level seam
	t.Cleanup(func() { onRenameRefused = nil })

	if err := b.move(ctx, c1, c2); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
}
