package gitbug

import (
	"context"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/testrepo"
)

// TestCommentMapping covers the part of toTaskSnapshot that maps the comments
// after the first one, which the round-trip test never reaches. It is an
// in-package test because adding a comment is not part of the wrapper's surface
// yet: it has to go through the cache directly.
func TestCommentMapping(t *testing.T) {
	t.Parallel()

	dir := testrepo.New(t)

	r, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer r.Close()

	if _, err := r.Create("A task", "The description", nil); err != nil {
		t.Fatalf("Create: %v", err)
	}

	ctx := context.Background()
	ids := r.cache.Bugs().AllIds()
	if len(ids) != 1 {
		t.Fatalf("got %d tasks, want 1", len(ids))
	}
	cached, err := r.cache.Bugs().Resolve(ctx, ids[0])
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	author, err := r.author()
	if err != nil {
		t.Fatalf("author: %v", err)
	}
	before := time.Now().Add(-time.Minute)
	if _, _, err := cached.AddCommentRaw(author, time.Now().Unix(), "A reply", nil, nil); err != nil {
		t.Fatalf("AddComment: %v", err)
	}
	if err := cached.Commit(ctx); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	after := time.Now().Add(time.Minute)

	snaps, _, err := r.Snapshots()
	if err != nil {
		t.Fatalf("Snapshots: %v", err)
	}
	if len(snaps) != 1 {
		t.Fatalf("got %d snapshots, want 1", len(snaps))
	}
	snap := snaps[0]

	if snap.Description != "The description" {
		t.Errorf("Description = %q, want %q", snap.Description, "The description")
	}
	if len(snap.Comments) != 1 {
		t.Fatalf("got %d comments, want 1", len(snap.Comments))
	}

	comment := snap.Comments[0]
	if comment.Body != "A reply" {
		t.Errorf("Body = %q, want %q", comment.Body, "A reply")
	}
	if comment.Author != "Test User" {
		t.Errorf("Author = %q, want %q", comment.Author, "Test User")
	}
	if comment.At.IsZero() {
		t.Errorf("At is the zero time, want the time the comment was written")
	}
	if comment.At.Before(before) || comment.At.After(after) {
		t.Errorf("At = %v, want a time between %v and %v", comment.At, before, after)
	}
}
