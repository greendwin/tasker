// Package interrupt holds Ctrl+C while tasker writes. A write cut off midway
// can leave a git lock file or a command's commits unsquashed, so while any
// hold is open SIGINT and SIGTERM are caught instead of ending the process;
// when the last hold is released, a signal that arrived meanwhile ends the
// process as it would have, with status 130 for SIGINT or 143 for SIGTERM,
// after "tasker: interrupted after the write finished" on stderr. A second
// signal during a hold ends the process at once ("tasker: interrupted"), so a
// hung write never traps the user. Outside a hold the signals keep their
// default behaviour.
//
// A hold must never span a wait for the user ($EDITOR, a prompt), so it covers
// each write and a scope's closing squash, never a whole command. A signal
// during write k of a command that writes several times ends the process when
// that write's hold is released: the later writes and the scope's squash do
// not run, and the writes that landed stay separate commits for Heal to
// repair, as they would have without the hold.
//
// A caller with its own handling of the signals switches the held exit off
// with CallerExits: the TUI's writes run inside bubbletea's update, and
// bubbletea itself quits after the running update and restores the terminal.
// A signal held then ends the hold quietly and leaves quitting to the caller.
// A second signal during a hold still ends the process at once, which may
// leave the terminal raw.
package interrupt

import (
	"fmt"
	"io"
	"os"
	"os/signal"
	"sync"
	"syscall"
)

// Seams for tests.
var (
	notify = signal.Notify
	stop   = signal.Stop
	exit   = os.Exit
	// stderr takes the notice printed before an exit.
	stderr io.Writer = os.Stderr
	// took, when set, is called by watch once it has handled each signal.
	took func()
)

// session is the signal handling of one span of open holds, from the first
// Hold to the release of the last.
type session struct {
	ch   chan os.Signal
	done chan struct{}
	// first and exited are written only by watch, and read once done is closed.
	first  os.Signal
	exited bool
}

var (
	mu    sync.Mutex
	holds int
	cur   *session
	// callerExits counts the open CallerExits calls.
	callerExits int
)

// Hold catches SIGINT and SIGTERM until release is called. Holds nest; the
// signal acts when the last open one is released. release is idempotent.
func Hold() (release func()) {
	mu.Lock()
	defer mu.Unlock()
	holds++
	if holds == 1 {
		cur = &session{ch: make(chan os.Signal, 2), done: make(chan struct{})}
		notify(cur.ch, os.Interrupt, syscall.SIGTERM)
		go cur.watch()
	}
	var once sync.Once
	return func() { once.Do(releaseOne) }
}

// Held reports whether a hold is open.
func Held() bool {
	mu.Lock()
	defer mu.Unlock()
	return holds > 0
}

// CallerExits tells the holds that the caller ends the process itself on
// SIGINT and SIGTERM, until restore is called: releasing the last hold after
// one signal then neither exits nor prints. A second signal during a hold
// still exits at once. Calls nest; restore is idempotent.
func CallerExits() (restore func()) {
	mu.Lock()
	callerExits++
	mu.Unlock()
	var once sync.Once
	return func() {
		once.Do(func() {
			mu.Lock()
			callerExits--
			mu.Unlock()
		})
	}
}

// releaseOne closes one hold; the last one stops catching the signals and
// exits if one arrived.
func releaseOne() {
	mu.Lock()
	holds--
	if holds > 0 {
		mu.Unlock()
		return
	}
	s := cur
	cur = nil
	quiet := callerExits > 0
	mu.Unlock()

	stop(s.ch)
	// No signal is sent on ch once stop returns; closing it lets watch take
	// any still buffered and finish.
	close(s.ch)
	<-s.done
	// watch is the only writer of first and exited, and it has finished.
	if s.first != nil && !s.exited && !quiet {
		fmt.Fprintln(stderr, "tasker: interrupted after the write finished")
		exit(ExitStatus(s.first))
	}
}

// watch records the first signal of the session and exits on the second.
func (s *session) watch() {
	defer close(s.done)
	for sig := range s.ch {
		if s.first == nil {
			s.first = sig
		} else if !s.exited {
			s.exited = true
			fmt.Fprintln(stderr, "tasker: interrupted")
			exit(ExitStatus(s.first))
		}
		if took != nil {
			took()
		}
	}
}

// ExitStatus is the exit status of a process ended by sig: 128 plus its
// number, 143 for SIGTERM and 130 for SIGINT or any other signal.
func ExitStatus(sig os.Signal) int {
	if sig == syscall.SIGTERM {
		return 143
	}
	return 130
}
