// This file reads what git says on standard error while it talks to a remote:
// failures it knows become one line, everything else passes through live.
package gitbug

import (
	"io"
	"strings"
	"sync"
	"time"
)

// failKind is a kind of failure sync has a line of its own for.
type failKind int

const (
	failNone        failKind = iota // not one we know: git's text stays
	failUnreachable                 // the remote's host did not answer
	failCredentials                 // no credentials, or refused ones
	failHostKey                     // ssh does not trust the host's key
	failNotFound                    // no such repository, or no access to it
)

// netFailure is a recognised failure; reason says why for failUnreachable.
type netFailure struct {
	kind   failKind
	reason string
}

// line says the failure in one line, without the "tasker: " prefix.
func (f netFailure) line(remote string) string {
	switch f.kind {
	case failUnreachable:
		return "cannot reach " + remote + ": " + f.reason
	case failCredentials:
		return remote + " refused your credentials"
	case failHostKey:
		return remote + "'s ssh host key is not trusted"
	case failNotFound:
		return remote + " was not found, or you have no access to it"
	}
	return ""
}

// knownFailures are the texts of git, curl and ssh, in the C locale, that
// tell a failure.
var knownFailures = []struct {
	text string
	is   netFailure
}{
	{"Could not resolve host", netFailure{failUnreachable, "could not resolve host"}},
	{"Name or service not known", netFailure{failUnreachable, "could not resolve host"}},
	{"Temporary failure in name resolution", netFailure{failUnreachable, "could not resolve host"}},
	{"Connection refused", netFailure{failUnreachable, "connection refused"}},
	// curl says these of a refused connection and of a silent host alike.
	{"Could not connect to server", netFailure{failUnreachable, "could not connect"}},
	{"Couldn't connect to server", netFailure{failUnreachable, "could not connect"}},
	{"Connection timed out", netFailure{failUnreachable, "connection timed out"}},
	{"Operation timed out", netFailure{failUnreachable, "connection timed out"}},
	{"No route to host", netFailure{failUnreachable, "no route to host"}},
	{"Network is unreachable", netFailure{failUnreachable, "network is unreachable"}},
	{"Authentication failed for", netFailure{kind: failCredentials}},
	{"could not read Username", netFailure{kind: failCredentials}},
	{"could not read Password", netFailure{kind: failCredentials}},
	{"Permission denied (", netFailure{kind: failCredentials}},
	{"Host key verification failed", netFailure{kind: failHostKey}},
	{"REMOTE HOST IDENTIFICATION HAS CHANGED", netFailure{kind: failHostKey}},
	{"does not appear to be a git repository", netFailure{kind: failNotFound}},
	{repositoryNotFound, netFailure{kind: failNotFound}},
}

const repositoryNotFound = "Repository not found"

// stockLines are what git adds after any failure over ssh or a local path.
var stockLines = []string{
	"Could not read from remote repository.",
	"Please make sure you have the correct access rights",
	"and the repository exists.",
}

// classifyLine says which failure a line of git's standard error tells, and
// whether to hold the line back until git exits: one that tells a failure,
// or a stock line.
func classifyLine(line string) (f netFailure, held bool) {
	if said, ok := strings.CutPrefix(line, "remote:"); ok {
		// The remote's own words, a hook's included: only a host's "not
		// found", which is the whole line, is about this connection.
		if strings.TrimSuffix(strings.TrimSpace(said), ".") == repositoryNotFound {
			return netFailure{kind: failNotFound}, true
		}
		return netFailure{}, false
	}
	for _, k := range knownFailures {
		if strings.Contains(line, k.text) {
			return k.is, true
		}
	}
	if strings.HasPrefix(line, "fatal: repository '") && strings.HasSuffix(line, "' not found") {
		return netFailure{kind: failNotFound}, true
	}
	for _, s := range stockLines {
		if strings.Contains(line, s) {
			return netFailure{}, true
		}
	}
	return netFailure{}, false
}

// stderrIdle is how long an unfinished line waits for its end before it is
// passed on: it may be a prompt.
var stderrIdle = 100 * time.Millisecond

// stderrFilter passes git's standard error on to out as it comes, except the
// lines classifyLine holds; finish says what they told.
type stderrFilter struct {
	mu   sync.Mutex
	out  io.Writer // nil discards
	line []byte    // the unfinished line
	sent int       // how much of line is already passed on
	// timed is whether the idle timer of line runs; gen counts lines, so that
	// the timer of an earlier one does nothing.
	timed bool
	gen   int
	held  []byte // the lines held back
	// heldLast is whether the last line was held back: a blank line after it
	// belongs to it.
	heldLast  bool
	failure   netFailure // the first one told
	lastError string     // git's last "fatal:" or "error:" line
}

func newStderrFilter(out io.Writer) *stderrFilter { return &stderrFilter{out: out} }

// Write never fails: an output that is gone must not stop git.
func (f *stderrFilter) Write(p []byte) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, b := range p {
		f.line = append(f.line, b)
		if b == '\n' || b == '\r' {
			f.endLine()
		}
	}
	switch {
	case len(f.line) == 0:
	case f.sent > 0:
		f.passLine()
	case !f.timed:
		f.timed = true
		gen := f.gen
		time.AfterFunc(stderrIdle, func() {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.gen == gen {
				f.passLine()
			}
		})
	}
	return len(p), nil
}

// passLine passes on what out has not seen of the current line.
func (f *stderrFilter) passLine() {
	f.pass(f.line[f.sent:])
	f.sent = len(f.line)
}

func (f *stderrFilter) pass(p []byte) {
	if f.out != nil && len(p) > 0 {
		_, _ = f.out.Write(p)
	}
}

// endLine classifies the current line, then holds it or passes it on.
func (f *stderrFilter) endLine() {
	text := strings.TrimRight(string(f.line), "\r\n")
	told, hold := classifyLine(text)
	if f.failure.kind == failNone {
		f.failure = told
	}
	if strings.HasPrefix(text, "fatal:") || strings.HasPrefix(text, "error:") {
		f.lastError = text
	}
	if text == "" {
		hold = f.heldLast
	}
	hold = hold && f.sent == 0
	if hold {
		f.held = append(f.held, f.line...)
	} else {
		f.passLine()
	}
	f.heldLast = hold
	f.line, f.sent, f.timed = nil, 0, false
	f.gen++
}

// finish ends the filter once git has exited. The held lines are dropped when
// git failed and they told how; otherwise they are passed on.
func (f *stderrFilter) finish(failed bool) (failure netFailure, lastError string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.line) > 0 {
		f.endLine()
	}
	if !failed || f.failure.kind == failNone {
		f.pass(f.held)
	}
	f.held = nil
	return f.failure, f.lastError
}
