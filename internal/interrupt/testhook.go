package interrupt

import "os"

// FakeForTest stops Hold from catching real signals and makes exitFn stand in
// for os.Exit, until restore is called. send delivers sig as the OS would: to
// the open hold, or, with none open, by ending the process at once; it returns
// once the hold has handled sig. send must not race the release of the hold
// it delivers to. Tests only.
func FakeForTest(exitFn func(int)) (send func(os.Signal), restore func()) {
	oldNotify, oldStop, oldExit := notify, stop, exit
	notify = func(chan<- os.Signal, ...os.Signal) {}
	stop = func(chan<- os.Signal) {}
	exit = exitFn
	handled := make(chan struct{}, 1)
	took = func() { handled <- struct{}{} }
	send = func(sig os.Signal) {
		mu.Lock()
		s := cur
		mu.Unlock()
		if s == nil {
			exitFn(status(sig))
			return
		}
		s.ch <- sig
		<-handled
	}
	restore = func() { notify, stop, exit, took = oldNotify, oldStop, oldExit, nil }
	return send, restore
}
