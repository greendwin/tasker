package interrupt

import (
	"os"
	"sync"
	"syscall"
	"testing"
	"time"
)

// fakes replaces the seams for one test: notify captures the channel the hold
// listens on, stop records that it was called, exit records each status, and
// took lets send wait until the hold has handled the signal.
type fakes struct {
	mu       sync.Mutex
	ch       chan<- os.Signal
	notified int
	stopped  int
	exits    []int
	exited   chan int
	handled  chan struct{}
}

func useFakes(t *testing.T) *fakes {
	t.Helper()
	f := &fakes{exited: make(chan int, 4), handled: make(chan struct{}, 4)}
	oldNotify, oldStop, oldExit := notify, stop, exit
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
		notify, stop, exit, took = oldNotify, oldStop, oldExit, nil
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
	release()
	if got := f.exitCodes(); !sameCodes(got, 130) {
		t.Errorf("exits = %v, want [130]", got)
	}
	release()
	if got := f.exitCodes(); !sameCodes(got, 130) {
		t.Errorf("a second release changed exits to %v, want [130]", got)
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

func TestNoHoldOutsideWrites(t *testing.T) {
	f := useFakes(t)
	if Held() {
		t.Error("Held() = true with no hold open")
	}
	if f.notified != 0 {
		t.Errorf("notify called %d times with no hold open", f.notified)
	}
	Hold()()
	if f.notified != 1 || f.stopped != 1 {
		t.Errorf("notify %d, stop %d after one hold, want 1 and 1", f.notified, f.stopped)
	}
}
