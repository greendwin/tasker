package interrupt

import "os"

// FakeForTest stops Hold from catching real signals and makes exitFn stand in
// for os.Exit, until restore is called. send delivers sig as the OS would: to
// the open hold, or, with none open, by ending the process at once. Tests only.
func FakeForTest(exitFn func(int)) (send func(os.Signal), restore func()) {
	oldNotify, oldStop, oldExit := notify, stop, exit
	notify = func(chan<- os.Signal, ...os.Signal) {}
	stop = func(chan<- os.Signal) {}
	exit = exitFn
	send = func(sig os.Signal) {
		mu.Lock()
		s := cur
		mu.Unlock()
		if s == nil {
			exitFn(status(sig))
			return
		}
		s.ch <- sig
	}
	restore = func() { notify, stop, exit = oldNotify, oldStop, oldExit }
	return send, restore
}
