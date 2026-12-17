package interrupt

import (
	"io"
	"os"
)

// FakeForTest stops Hold from catching real signals, makes exitFn stand in
// for os.Exit and sends the exit notices to io.Discard, until restore is
// called. send delivers sig as the OS would: to the open hold, or, with none
// open, by ending the process at once; it returns once the hold has handled
// sig. send must not race the release of the hold it delivers to.
//
// The seams are package state, so tests that use FakeForTest must not run in
// parallel. restore puts every seam back, then panics if a hold is still
// open, so a test that leaks a hold fails. Tests only.
func FakeForTest(exitFn func(int)) (send func(os.Signal), restore func()) {
	oldNotify, oldStop, oldExit, oldStderr := notify, stop, exit, stderr
	notify = func(chan<- os.Signal, ...os.Signal) {}
	stop = func(chan<- os.Signal) {}
	exit = exitFn
	stderr = io.Discard
	handled := make(chan struct{}, 1)
	took = func() { handled <- struct{}{} }
	send = func(sig os.Signal) {
		mu.Lock()
		s := cur
		mu.Unlock()
		if s == nil {
			exitFn(ExitStatus(sig))
			return
		}
		s.ch <- sig
		<-handled
	}
	restore = func() {
		notify, stop, exit, took, stderr = oldNotify, oldStop, oldExit, nil, oldStderr
		if Held() {
			panic("interrupt: a hold is still open at restore")
		}
	}
	return send, restore
}

// NoticesToForTest sends the exit notices to w until restore is called. Call
// it after FakeForTest and restore it before FakeForTest's restore. Tests only.
func NoticesToForTest(w io.Writer) (restore func()) {
	old := stderr
	stderr = w
	return func() { stderr = old }
}
