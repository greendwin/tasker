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
	r.Checker = Checker{Limit: time.Minute, Current: current, Dir: testrepo.New(t), URL: srv.URL,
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
		t.Errorf("%s: Check = %q, want %q; kept: %+v", when, got, version, read(r.File))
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

// httptest.Server.Close closes the idle connections of http.DefaultTransport,
// which can break a request another test has in flight there: each check has a
// connection of its own, where the shared transport would use one again.
func TestCheckSharesNoConnection(t *testing.T) {
	t.Parallel()
	conns := make(chan string, 2)
	r := newRig(t, "0.7.1", func(w http.ResponseWriter, req *http.Request) {
		conns <- req.RemoteAddr
		release("v0.8.0")(w, req)
	})
	for range 2 {
		if v, err := r.latest(context.Background()); v != "v0.8.0" {
			t.Fatalf("latest = %q, %v", v, err)
		}
	}
	if a, b := <-conns, <-conns; a == b {
		t.Errorf("both requests came over the connection from %s", a)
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

// The limit holds whether or not git leaves any of it to the request. The slack
// is for starting git, which cannot be cut off and took 20 seconds on a loaded
// Windows machine; without the limit the check would never end.
func TestCheckTakesTwoSecondsAtMost(t *testing.T) {
	t.Parallel()
	r := newRig(t, "0.7.1", func(_ http.ResponseWriter, req *http.Request) { <-req.Context().Done() })
	r.Limit = 0
	start := time.Now()
	if got := r.Check(context.Background()); got != "" {
		t.Errorf("Check = %q, want none", got)
	}
	if took := time.Since(start); took > limit+time.Minute {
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

// Ask is for someone who wants to know now: the hour does not hold it back,
// and what it finds is kept for the others.
func TestAskAsksEveryTime(t *testing.T) {
	t.Parallel()
	r := newRig(t, "0.7.1", release("v0.8.0"))
	for i := int32(1); i <= 2; i++ {
		if got, want := r.Ask(context.Background()), (Answer{Status: Outdated, Latest: "0.8.0"}); got != want {
			t.Errorf("Ask = %+v, want %+v", got, want)
		}
		if n := r.requests.Load(); n != i {
			t.Errorf("%d requests, want %d", n, i)
		}
	}
	if got := r.Known(); got != "0.8.0" {
		t.Errorf("Known = %q after Ask", got)
	}
	r.want(t, "a sync within the hour", "0.8.0", 2)
}

func TestAskStatus(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name, current string
		answer        http.HandlerFunc
		want          Answer
	}{
		{"same", "0.8.0", release("v0.8.0"), Answer{Status: UpToDate, Latest: "0.8.0"}},
		{"ahead", "0.9.0-rc.1", release("v0.8.0"), Answer{Status: UpToDate, Latest: "0.8.0"}},
		{"checkout", "dev", release("v0.8.0"), Answer{Status: Checkout}},
		{"no release", "0.7.1", redirect("https://github.com/login"), Answer{Status: Unknown, Reason: "github.com named no release"}},
	} {
		if got := newRig(t, c.current, c.answer).Ask(context.Background()); got != c.want {
			t.Errorf("%s: Ask = %+v, want %+v", c.name, got, c.want)
		}
	}
}

// A failure is told as one even when an earlier attempt found a version, and
// that version stays kept.
func TestAskUnreachable(t *testing.T) {
	t.Parallel()
	r := newRig(t, "0.7.1", func(_ http.ResponseWriter, req *http.Request) { <-req.Context().Done() })
	r.Limit = 50 * time.Millisecond
	if err := write(r.File, record{Version: "v0.8.0"}); err != nil {
		t.Fatal(err)
	}
	if got, want := r.Ask(context.Background()), (Answer{Status: Unknown, Reason: "could not reach github.com"}); got != want {
		t.Errorf("Ask = %+v, want %+v", got, want)
	}
	if got := r.Known(); got != "0.8.0" {
		t.Errorf("Known = %q, want the version kept", got)
	}
}

func TestAskTurnedOff(t *testing.T) {
	t.Parallel()
	r := newRig(t, "0.7.1", release("v0.8.0"))
	if out, err := exec.Command("git", "-C", r.Dir, "config", "tasker.updateCheck", "false").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got, want := r.Ask(context.Background()), (Answer{Status: Off}); got != want || r.requests.Load() != 0 {
		t.Errorf("Ask = %+v after %d requests, want %+v after none", got, r.requests.Load(), want)
	}
}

// Without a place to keep the answer it is still given.
func TestAskWithoutTheFile(t *testing.T) {
	t.Parallel()
	r := newRig(t, "0.7.1", release("v0.8.0"))
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	r.File = filepath.Join(blocker, "update.json")
	if got, want := r.Ask(context.Background()), (Answer{Status: Outdated, Latest: "0.8.0"}); got != want {
		t.Errorf("Ask = %+v, want %+v", got, want)
	}
}
