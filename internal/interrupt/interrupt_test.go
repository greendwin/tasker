package interrupt

import (
	"bytes"
	"os"
	"sync"
	"syscall"
	"testing"
	"time"
)

// fakes replaces the seams for one test: notify captures the channel the hold
// listens on, stop records that it was called, exit records each status, and
// took lets send wait until the hold has handled the signal; stderr collects
// the notices.
type fakes struct {
	mu       sync.Mutex
	ch       chan<- os.Signal
	notified int
	stopped  int
	exits    []int
	exited   chan int
	handled  chan struct{}
	errOut   bytes.Buffer
}

// Write is the stderr seam: watch may write from its own goroutine.
func (f *fakes) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.errOut.Write(p)
}

func (f *fakes) stderrText() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.errOut.String()
}

func useFakes(t *testing.T) *fakes {
	t.Helper()
	f := &fakes{exited: make(chan int, 4), handled: make(chan struct{}, 4)}
	oldNotify, oldStop, oldExit, oldStderr := notify, stop, exit, stderr
	stderr = f
	took = func() { f.handled <- struct{}{} }
	notify = func(c chan<- os.Signal, _ ...os.Signal) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.ch = c
		f.notified++
	}
	stop = func(chan<- os.Signal) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.stopped++
	}
	exit = func(code int) {
		f.mu.Lock()
		f.exits = append(f.exits, code)
		f.mu.Unlock()
		f.exited <- code
	}
	t.Cleanup(func() {
		notify, stop, exit, took, stderr = oldNotify, oldStop, oldExit, nil, oldStderr
		if Held() {
			t.Error("a hold is still open after the test")
		}
	})
	return f
}

func (f *fakes) send(t *testing.T, sig os.Signal) {
	t.Helper()
	f.mu.Lock()
	c := f.ch
	f.mu.Unlock()
	if c == nil {
		t.Fatal("no channel was registered for signals")
	}
	c <- sig
	select {
	case <-f.handled:
	case <-time.After(5 * time.Second):
		t.Fatal("the hold never handled the signal")
	}
}

func (f *fakes) exitCodes() []int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]int(nil), f.exits...)
}

func sameCodes(got []int, want ...int) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestHoldExitsAfterReleaseWhenSignalled(t *testing.T) {
	f := useFakes(t)
	release := Hold()
	f.send(t, os.Interrupt)
	if got := f.exitCodes(); len(got) != 0 {
		t.Fatalf("exit called during the hold: %v", got)
	}
	if got := f.stderrText(); got != "" {
		t.Errorf("stderr during the hold = %q, want nothing", got)
	}
	release()
	if got := f.exitCodes(); !sameCodes(got, 130) {
		t.Errorf("exits = %v, want [130]", got)
	}
	release()
	if got := f.exitCodes(); !sameCodes(got, 130) {
		t.Errorf("a second release changed exits to %v, want [130]", got)
	}
	if got, want := f.stderrText(), "tasker: interrupted after the write finished\n"; got != want {
		t.Errorf("stderr = %q, want %q", got, want)
	}
}

func TestHoldExitsWith143OnSIGTERM(t *testing.T) {
	f := useFakes(t)
	release := Hold()
	f.send(t, syscall.SIGTERM)
	if got := f.exitCodes(); len(got) != 0 {
		t.Fatalf("exit called during the hold: %v", got)
	}
	release()
	if got := f.exitCodes(); !sameCodes(got, 143) {
		t.Errorf("exits = %v, want [143]", got)
	}
}

func TestReleaseWithoutSignalDoesNotExit(t *testing.T) {
	f := useFakes(t)
	release := Hold()
	if !Held() {
		t.Error("Held() = false during a hold")
	}
	release()
	if got := f.exitCodes(); len(got) != 0 {
		t.Errorf("exits = %v, want none", got)
	}
	if f.stopped != 1 {
		t.Errorf("stop called %d times, want 1", f.stopped)
	}
	if got := f.stderrText(); got != "" {
		t.Errorf("stderr = %q, want nothing", got)
	}
	if Held() {
		t.Error("Held() = true after release")
	}
}

func TestSecondSignalExitsAtOnce(t *testing.T) {
	f := useFakes(t)
	release := Hold()
	defer release()
	f.send(t, os.Interrupt)
	if got := f.exitCodes(); len(got) != 0 {
		t.Fatalf("the first signal exited: %v", got)
	}
	f.send(t, os.Interrupt)
	select {
	case code := <-f.exited:
		if code != 130 {
			t.Errorf("exit(%d), want exit(130)", code)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("a second signal during a hold did not exit")
	}
	release()
	if got := f.exitCodes(); !sameCodes(got, 130) {
		t.Errorf("exits = %v after release, want [130] alone", got)
	}
	// The second signal ended the write: no "after the write finished".
	if got, want := f.stderrText(), "tasker: interrupted\n"; got != want {
		t.Errorf("stderr = %q, want %q alone", got, want)
	}
}

func TestNestedHoldExitsAtOuterRelease(t *testing.T) {
	f := useFakes(t)
	outer := Hold()
	inner := Hold()
	f.send(t, os.Interrupt)
	inner()
	inner()
	if got := f.exitCodes(); len(got) != 0 {
		t.Fatalf("exit called at the inner release: %v", got)
	}
	if !Held() {
		t.Error("Held() = false while the outer hold is open")
	}
	outer()
	if got := f.exitCodes(); !sameCodes(got, 130) {
		t.Errorf("exits = %v, want [130]", got)
	}
}

func TestHoldRegistersAndStopsOnce(t *testing.T) {
	f := useFakes(t)
	Hold()()
	if f.notified != 1 || f.stopped != 1 {
		t.Errorf("notify %d, stop %d after one hold, want 1 and 1", f.notified, f.stopped)
	}
}

func TestFakeForTestRestorePanicsOnAnOpenHold(t *testing.T) {
	_, restore := FakeForTest(func(int) {})
	release := Hold()
	defer func() {
		if recover() == nil {
			t.Error("restore did not panic with a hold open")
		}
		release() // the fakes are restored; stop on a channel never registered is harmless
	}()
	restore()
}

func TestFakeForTestSilencesTheNotice(t *testing.T) {
	var buf bytes.Buffer
	old := stderr
	stderr = &buf
	defer func() { stderr = old }()
	send, restore := FakeForTest(func(int) {})
	release := Hold()
	send(os.Interrupt)
	release()
	restore()
	if buf.Len() != 0 {
		t.Errorf("notice reached the real stderr: %q", buf.String())
	}
	if stderr != &buf {
		t.Error("restore did not put stderr back")
	}
}

func TestCallerExitsReleaseIsSilent(t *testing.T) {
	f := useFakes(t)
	defer CallerExits()()
	release := Hold()
	f.send(t, os.Interrupt)
	release()
	if got := f.exitCodes(); len(got) != 0 {
		t.Errorf("exits = %v, want none", got)
	}
	if s := f.stderrText(); s != "" {
		t.Errorf("stderr = %q, want nothing", s)
	}
}

func TestCallerExitsSecondSignalStillExits(t *testing.T) {
	f := useFakes(t)
	defer CallerExits()()
	release := Hold()
	f.send(t, os.Interrupt)
	f.send(t, os.Interrupt)
	if got := f.exitCodes(); !sameCodes(got, 130) {
		t.Errorf("exits = %v, want [130]", got)
	}
	if s := f.stderrText(); s != "tasker: interrupted\n" {
		t.Errorf("stderr = %q", s)
	}
	release()
}

func TestCallerExitsRestore(t *testing.T) {
	f := useFakes(t)
	restore := CallerExits()
	restore()
	restore()
	release := Hold()
	f.send(t, syscall.SIGTERM)
	release()
	if got := f.exitCodes(); !sameCodes(got, 143) {
		t.Errorf("exits = %v, want [143]", got)
	}
}
