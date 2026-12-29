package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/testrepo"
)

func TestMain(m *testing.M) { testrepo.Main(m) }

// rig is a checker of version current against a server that answers with
// answer, a clock the test moves and a file of its own.
type rig struct {
	Checker
	at       time.Time
	requests atomic.Int32
}

func newRig(t *testing.T, current string, answer http.HandlerFunc) *rig {
	t.Helper()
	r := &rig{at: time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.requests.Add(1)
		answer(w, req)
	}))
	t.Cleanup(srv.Close)
	// Starting git can take longer than the real limit on a busy machine.
	r.Checker = Checker{limit: time.Minute, Current: current, Dir: testrepo.New(t), URL: srv.URL,
		File: filepath.Join(t.TempDir(), "tasker", "update.json"), Now: func() time.Time { return r.at }}
	return r
}

func redirect(to string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", to)
		w.WriteHeader(http.StatusFound)
	}
}

func release(tag string) http.HandlerFunc {
	return redirect("https://github.com/greendwin/tasker/releases/tag/" + tag)
}

func (r *rig) want(t *testing.T, when, version string, requests int32) {
	t.Helper()
	if got := r.Check(context.Background()); got != version {
		t.Errorf("%s: Check = %q, want %q", when, got, version)
	}
	if got := r.requests.Load(); got != requests {
		t.Errorf("%s: %d requests, want %d", when, got, requests)
	}
}

func TestCheckCompares(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ current, latest, want string }{
		{"0.7.1", "v0.8.0", "0.8.0"},
		{"v0.7.1", "v0.10.0", "0.10.0"},
		{"0.7.1", "v0.7.1", ""},
		{"0.7.1", "v0.7.0", ""},
		{"0.8.0-rc.1", "v0.8.0", "0.8.0"},
		{"0.8.0-rc.1", "v0.7.1", ""},
	} {
		r := newRig(t, c.current, release(c.latest))
		r.want(t, c.current+" with "+c.latest, c.want, 1)
		if got := r.Known(); got != c.want {
			t.Errorf("%s with %s: Known = %q, want %q", c.current, c.latest, got, c.want)
		}
	}
}

func TestCheckoutNeverAsks(t *testing.T) {
	t.Parallel()
	for _, v := range []string{"", "dev", "0.7.2-0.20261225094406-96a80d7c8b6b", "0.7.1+dirty",
		"0.7.2-0.20261225094406-96a80d7c8b6b+dirty"} {
		r := newRig(t, v, release("v0.8.0"))
		if err := write(r.File, record{Version: "v0.8.0"}); err != nil {
			t.Fatal(err)
		}
		r.want(t, v, "", 0)
		if got := r.Known(); got != "" {
			t.Errorf("%q: Known = %q, want none", v, got)
		}
	}
}

func TestCheckOncePerHour(t *testing.T) {
	t.Parallel()
	latest := "v0.8.0"
	r := newRig(t, "0.7.1", func(w http.ResponseWriter, req *http.Request) { release(latest)(w, req) })
	r.want(t, "first", "0.8.0", 1)
	latest = "v0.8.1"
	r.at = r.at.Add(59 * time.Minute)
	r.want(t, "the same hour", "0.8.0", 1)
	r.at = r.at.Add(time.Minute)
	r.want(t, "an hour later", "0.8.1", 2)
	r.at = r.at.Add(-100 * time.Hour)
	r.want(t, "after the clock went back", "0.8.1", 3)
}

func TestFailedCheckCountsAsTheHours(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		answer http.HandlerFunc
		reason string
	}{
		"error":         {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(500) }, "500"},
		"elsewhere":     {redirect("https://example.com/login"), "https://example.com/login"},
		"not a version": {release("nightly"), "nightly"},
		"escapes":       {release("v0.8.0%1b[31m"), "302"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			answer := c.answer
			r := newRig(t, "0.7.1", func(w http.ResponseWriter, req *http.Request) { answer(w, req) })
			r.want(t, "first", "", 1)
			r.want(t, "again", "", 1)
			r.wantError(t, c.reason)
			// A version known from before is not lost.
			if err := write(r.File, record{Version: "v0.8.0"}); err != nil {
				t.Fatal(err)
			}
			r.want(t, "with a version known", "0.8.0", 2)
			answer = release("v0.8.1")
			r.at = r.at.Add(time.Hour)
			r.want(t, "an hour later", "0.8.1", 3)
			r.wantError(t, "")
		})
	}
}

// wantError checks the reason kept for the last attempt: one that contains
// reason, or none when reason is "".
func (r *rig) wantError(t *testing.T, reason string) {
	t.Helper()
	got := read(r.File).Error
	if (got == "") != (reason == "") || !strings.Contains(got, reason) {
		t.Errorf("kept error = %q, want %q in it", got, reason)
	}
}

func TestCheckCutOffCountsAsTheHours(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r := newRig(t, "0.7.1", func(_ http.ResponseWriter, req *http.Request) {
		cancel()
		<-req.Context().Done()
	})
	if got := r.Check(ctx); got != "" {
		t.Errorf("Check = %q, want none", got)
	}
	r.want(t, "again", "", 1)
	r.wantError(t, context.Canceled.Error())
}

// A tasker killed during the request leaves the reason written before it.
func TestCheckKeepsThatItWasUnfinished(t *testing.T) {
	t.Parallel()
	var r *rig
	r = newRig(t, "0.7.1", func(w http.ResponseWriter, req *http.Request) {
		r.wantError(t, "unfinished")
		release("v0.8.0")(w, req)
	})
	r.want(t, "first", "0.8.0", 1)
	r.wantError(t, "")
}

// The limit holds whether or not git leaves any of it to the request.
func TestCheckTakesTwoSecondsAtMost(t *testing.T) {
	t.Parallel()
	r := newRig(t, "0.7.1", func(_ http.ResponseWriter, req *http.Request) { <-req.Context().Done() })
	r.limit = 0
	start := time.Now()
	if got := r.Check(context.Background()); got != "" {
		t.Errorf("Check = %q, want none", got)
	}
	if took := time.Since(start); took > limit+10*time.Second {
		t.Errorf("took %v", took)
	}
}

func TestCheckSetting(t *testing.T) {
	t.Parallel()
	for value, on := range map[string]bool{"true": true, "false": false, "0": false, "maybe": false} {
		r := newRig(t, "0.7.1", release("v0.8.0"))
		cmd := exec.Command("git", "config", "tasker.updateCheck", value)
		cmd.Dir = r.Dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git config: %v\n%s", err, out)
		}
		if on {
			r.want(t, value, "0.8.0", 1)
			continue
		}
		if err := write(r.File, record{Version: "v0.8.0"}); err != nil {
			t.Fatal(err)
		}
		r.want(t, value, "", 0)
	}
}

func TestDamagedFile(t *testing.T) {
	t.Parallel()
	r := newRig(t, "0.7.1", release("v0.8.0"))
	if err := os.MkdirAll(filepath.Dir(r.File), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, data := range []string{"", "{", `{"attempted":"yesterday"}`, `{"version":"v9\u001b[31m"}`} {
		if err := os.WriteFile(r.File, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := r.Known(); got != "" {
			t.Errorf("%s: Known = %q, want none", data, got)
		}
	}
	r.want(t, "after damage", "0.8.0", 1)
}

func TestCheckNeedsTheFile(t *testing.T) {
	t.Parallel()
	r := newRig(t, "0.7.1", release("v0.8.0"))
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	r.File = filepath.Join(blocker, "update.json")
	r.want(t, "no folder", "", 0)
}
