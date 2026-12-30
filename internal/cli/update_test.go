package cli

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	xansi "github.com/charmbracelet/x/ansi"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/testrepo"
	"github.com/greendwin/tasker/internal/tui"
	"github.com/greendwin/tasker/internal/update"
)

// stubUpdates makes tasker a 0.7.1 that asks a server of the test's own, with
// a kept file of its own, and returns the number of requests.
func stubUpdates(t *testing.T, answer http.HandlerFunc) *atomic.Int32 {
	t.Helper()
	var n atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n.Add(1)
		answer(w, r)
	}))
	t.Cleanup(srv.Close)
	file := filepath.Join(t.TempDir(), "update.json")
	old := newUpdateChecker
	t.Cleanup(func() { newUpdateChecker = old })
	newUpdateChecker = func(dir string) update.Checker {
		// A busy machine can take longer than the real limit to answer.
		return update.Checker{Current: "0.7.1", Dir: dir, File: file, URL: srv.URL, Limit: time.Minute}
	}
	return &n
}

func released080(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Location", "https://github.com/greendwin/tasker/releases/tag/v0.8.0")
	w.WriteHeader(http.StatusFound)
}

func hang(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }

func TestSyncPrintsTheUpdateHint(t *testing.T) {
	requests := stubUpdates(t, released080)
	synced := syncReturns(gitbug.SyncResult{Remote: "origin", Warnings: []string{"a warning"}}, nil)
	oldVersion := version
	t.Cleanup(func() { version = oldVersion })
	dir := testrepo.New(t)
	for _, c := range []struct{ stamp, get string }{
		{"", goInstall},
		{"0.7.1", "https://github.com/greendwin/tasker/releases/latest"},
	} {
		version = c.stamp
		var out, errOut bytes.Buffer
		if code := runAs(&env{terminal: terminals(&errOut), syncBoard: synced}, []string{"sync"}, &out, &errOut, dir); code != 0 {
			t.Errorf("exit %d", code)
		}
		want := "tasker 0.8.0 is available (this is 0.7.1)\n\nTo update:\n    " + c.get + "\n"
		if got := xansi.Strip(errOut.String()); !strings.HasSuffix(got, want) || !strings.Contains(got, "a warning") {
			t.Errorf("stderr = %q, want the warning, then %q", got, want)
		}
		if got := out.String(); got != "Up to date with origin.\n" {
			t.Errorf("stdout = %q", got)
		}
	}
	if n := requests.Load(); n != 1 {
		t.Errorf("%d requests in two syncs, want 1", n)
	}
}

func TestSyncUpdateHintNeedsATerminal(t *testing.T) {
	requests := stubUpdates(t, released080)
	dir, _ := syncedClone(t)
	var out, errOut bytes.Buffer
	// Standard error is not a terminal.
	runAs(&env{terminal: terminals(&out)}, []string{"sync"}, &out, &errOut, dir)
	runAs(&env{terminal: terminals(&out, &errOut)}, []string{"sync", "--status"}, &out, &errOut, dir)
	if n := requests.Load(); n != 0 || strings.Contains(errOut.String(), "available") {
		t.Errorf("%d requests, stderr %q; want none", n, &errOut)
	}
}

func TestFailedSyncDoesNotWaitForTheCheck(t *testing.T) {
	stubUpdates(t, hang)
	syncFails := syncReturns(gitbug.SyncResult{}, errors.New("tasker: cannot reach origin: connection refused"))
	dir := testrepo.New(t)
	var out, errOut bytes.Buffer
	start := time.Now()
	code := runAs(&env{terminal: terminals(&errOut), syncBoard: syncFails}, []string{"sync"}, &out, &errOut, dir)
	line := newTUISync(&env{dir: dir, syncBoard: syncFails}).run()
	if took := time.Since(start); took > 1500*time.Millisecond {
		t.Errorf("two failed syncs took %v", took)
	}
	if code != 1 || xansi.Strip(errOut.String()) != "tasker: cannot reach origin: connection refused\n" || !line.Warn {
		t.Errorf("exit %d, stderr %q, status line %+v", code, &errOut, line)
	}
}

// The TUI shows what is known at its start without asking, and F5's sync asks.
func TestTUINewVersion(t *testing.T) {
	requests := stubUpdates(t, released080)
	synced := syncReturns(gitbug.SyncResult{Remote: "origin"}, nil)
	program := func(_ tui.Source, o tui.Options, _ io.Reader, _ io.Writer) error {
		if got := o.NewVersion(); got != "" || requests.Load() != 0 {
			t.Errorf("before a sync: %q after %d requests", got, requests.Load())
		}
		o.Sync()
		if got := o.NewVersion(); got != "0.8.0" || requests.Load() != 1 {
			t.Errorf("after a sync: %q after %d requests", got, requests.Load())
		}
		return nil
	}
	var out, errOut bytes.Buffer
	if code := runAs(&env{terminal: terminals(&out), syncBoard: synced, tuiProgram: program}, []string{"tui"}, &out, &errOut, testrepo.New(t)); code != 0 {
		t.Errorf("exit %d: %s", code, &errOut)
	}
}
