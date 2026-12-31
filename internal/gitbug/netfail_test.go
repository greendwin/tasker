package gitbug

import (
	"bytes"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestClassifyLine(t *testing.T) {
	t.Parallel()

	for _, c := range []struct{ line, want string }{
		{"fatal: unable to access 'https://h.invalid/x/': Could not resolve host: h.invalid", "cannot reach origin: could not resolve host"},
		{"ssh: Could not resolve hostname h.invalid: Name or service not known", "cannot reach origin: could not resolve host"},
		{"ssh: Could not resolve hostname h.invalid: Temporary failure in name resolution", "cannot reach origin: could not resolve host"},
		{"fatal: unable to access 'http://127.0.0.1:1/x/': Failed to connect to 127.0.0.1 port 1 after 0 ms: Connection refused", "cannot reach origin: connection refused"},
		{"fatal: unable to access 'http://127.0.0.1:1/x/': Failed to connect to 127.0.0.1 port 1 after 0 ms: Could not connect to server", "cannot reach origin: could not connect"},
		{"fatal: unable to access 'http://127.0.0.1:1/x/': Failed to connect to 127.0.0.1 port 1 after 0 ms: Couldn't connect to server", "cannot reach origin: could not connect"},
		{"ssh: connect to host example.invalid port 22: Connection timed out", "cannot reach origin: connection timed out"},
		{"ssh: connect to host example.invalid port 22: Operation timed out", "cannot reach origin: connection timed out"},
		{"ssh: connect to host example.invalid port 22: No route to host", "cannot reach origin: no route to host"},
		{"ssh: connect to host example.invalid port 22: Network is unreachable", "cannot reach origin: network is unreachable"},
		{"fatal: Authentication failed for 'http://127.0.0.1/x.git/'", "origin refused your credentials"},
		{"fatal: could not read Username for 'http://127.0.0.1': terminal prompts disabled", "origin refused your credentials"},
		{"fatal: could not read Password for 'http://u@127.0.0.1': terminal prompts disabled", "origin refused your credentials"},
		{"git@example.invalid: Permission denied (publickey).", "origin refused your credentials"},
		{"Host key verification failed.", "origin's ssh host key is not trusted"},
		{"@    WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!     @", "origin's ssh host key is not trusted"},
		{"fatal: '/x/missing' does not appear to be a git repository", "origin was not found, or you have no access to it"},
		{"ERROR: Repository not found.", "origin was not found, or you have no access to it"},
		{"remote: Repository not found.", "origin was not found, or you have no access to it"},
		{"remote: Repository not found", "origin was not found, or you have no access to it"},
		{"fatal: repository 'http://127.0.0.1/x.git/' not found", "origin was not found, or you have no access to it"},
		// No kind, not held: git's text stays.
		{"remote: Permission to a/b.git denied to c.", ""},
		{"fatal: unable to access 'https://h/x/': The requested URL returned error: 403", ""},
		{"remote: error: pre-receive hook declined", ""},
		// What a hook on the remote could not reach is not this sync's failure.
		{"remote: curl: (7) Failed to connect to ci port 80: Connection refused", ""},
		{"remote: Repository not found in allow list", ""},
		{"remote: error: Repository not found.", ""},
	} {
		f, held := classifyLine(c.line)
		got := ""
		if f.kind != failNone {
			got = f.line("origin")
		}
		if got != c.want || held != (c.want != "") {
			t.Errorf("classifyLine(%q) = %q, held %v; want %q", c.line, got, held, c.want)
		}
	}
	for _, line := range stockLines {
		if f, held := classifyLine(line); f.kind != failNone || !held {
			t.Errorf("classifyLine(%q) = %v, held %v; want no kind, held", line, f, held)
		}
	}
}

// lockedBuffer is a buffer the filter's idle timer may write to during a read.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

const (
	notARepo  = "fatal: '/x' does not appear to be a git repository\n"
	stockText = "fatal: Could not read from remote repository.\n\n" +
		"Please make sure you have the correct access rights\nand the repository exists.\n"
)

func feed(f *stderrFilter, parts ...string) {
	for _, p := range parts {
		_, _ = f.Write([]byte(p))
	}
}

func TestStderrFilterPassesOtherLinesAtOnce(t *testing.T) {
	t.Parallel()

	var out lockedBuffer
	f := newStderrFilter(&out)
	const text = "To sign in, enter the code ABCD\nWriting objects: 50%\r"
	feed(f, text)
	if out.String() != text {
		t.Errorf("out = %q before finish, want %q", out.String(), text)
	}
	f.finish(false)
	if out.String() != text {
		t.Errorf("out = %q after finish, want %q", out.String(), text)
	}
}

func TestStderrFilterPassesAnUnfinishedPrompt(t *testing.T) {
	t.Parallel()

	var out lockedBuffer
	f := newStderrFilter(&out)
	feed(f, "code: ")
	for end := time.Now().Add(5 * time.Second); out.String() == "" && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	if out.String() != "code: " {
		t.Fatalf("out = %q, want the prompt", out.String())
	}
	feed(f, "ok", "\n")
	f.finish(false)
	if out.String() != "code: ok\n" {
		t.Errorf("out = %q, want the line once", out.String())
	}
}

// A prompt that comes in bursts closer together than the idle time still shows
// before its end.
func TestStderrFilterPassesAPromptThatComesInBursts(t *testing.T) {
	t.Parallel()

	var out lockedBuffer
	f := newStderrFilter(&out)
	for end := time.Now().Add(5 * time.Second); out.String() == "" && time.Now().Before(end); {
		feed(f, ".")
		time.Sleep(stderrIdle / 10)
	}
	if out.String() == "" {
		t.Error("nothing passed on while the line kept growing")
	}
}

// A blank line after a failure's line that was already passed on is passed on
// too.
func TestStderrFilterPassesTheBlankLineAfterAPassedLine(t *testing.T) {
	t.Parallel()

	var out lockedBuffer
	f := newStderrFilter(&out)
	feed(f, "Connection refused")
	for end := time.Now().Add(5 * time.Second); out.String() == "" && time.Now().Before(end); {
		time.Sleep(5 * time.Millisecond)
	}
	feed(f, "\n\nmore\n")
	f.finish(true)
	if want := "Connection refused\n\nmore\n"; out.String() != want {
		t.Errorf("out = %q, want %q", out.String(), want)
	}
}

func TestStderrFilterDropsARecognisedFailure(t *testing.T) {
	t.Parallel()

	for _, eol := range []string{"\n", "\r\n"} {
		var out lockedBuffer
		f := newStderrFilter(&out)
		feed(f, strings.ReplaceAll("a helper's line\n"+notARepo+stockText, "\n", eol))
		got, lastError := f.finish(true)
		if got.kind != failNotFound {
			t.Errorf("failure = %v, want not found", got)
		}
		if lastError != "fatal: Could not read from remote repository." {
			t.Errorf("last error = %q", lastError)
		}
		if out.String() != "a helper's line"+eol {
			t.Errorf("out = %q, want only the helper's line", out.String())
		}
	}
}

func TestStderrFilterPrintsHeldLinesOtherwise(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		text   string
		failed bool
	}{
		{"Connection closed by 127.0.0.1 port 22\n" + stockText, true},
		{notARepo + stockText, false},
	} {
		var out lockedBuffer
		f := newStderrFilter(&out)
		feed(f, c.text)
		f.finish(c.failed)
		if out.String() != c.text {
			t.Errorf("out = %q, want %q", out.String(), c.text)
		}
	}
}

func TestStderrFilterSplitLine(t *testing.T) {
	t.Parallel()

	var out lockedBuffer
	f := newStderrFilter(&out)
	feed(f, notARepo[:12], notARepo[12:len(notARepo)-1])
	if got, _ := f.finish(true); got.kind != failNotFound || out.String() != "" {
		t.Errorf("failure = %v, out = %q; want not found and nothing", got, out.String())
	}
}

func TestStderrFilterWithoutOutput(t *testing.T) {
	t.Parallel()

	f := newStderrFilter(nil)
	feed(f, "error: one\nfatal: two\nthree\n")
	if got, lastError := f.finish(true); got.kind != failNone || lastError != "fatal: two" {
		t.Errorf("finish = %v, %q; want no kind and the fatal line", got, lastError)
	}
}

// statusServer answers every request with code, asking for a password on 401.
func statusServer(t *testing.T, code int) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if code == http.StatusUnauthorized {
			w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
		}
		w.WriteHeader(code)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/x.git"
}

// syncFails syncs a clone of url and returns the error and git's messages.
func syncFails(t *testing.T, url string, o SyncOptions) (error, string) {
	t.Helper()
	dir := newClone(t, url)
	writeTask(t, dir, "A")
	var stderr lockedBuffer
	o.Stderr = &stderr
	_, err := Sync(dir, o)
	if err == nil {
		t.Fatalf("Sync with %s succeeded", url)
	}
	return err, stderr.String()
}

// Serial: it sets the environment.
func TestSyncFailureLines(t *testing.T) {
	t.Setenv("GIT_TERMINAL_PROMPT", "0")
	t.Setenv("GIT_ASKPASS", "")
	unauthorized, notFound, broken := statusServer(t, http.StatusUnauthorized), statusServer(t, http.StatusNotFound), statusServer(t, http.StatusInternalServerError)
	// Last: a server started after it could be given the port that was closed.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	closed := "http://" + ln.Addr().String() + "/x.git"
	_ = ln.Close()

	// curl's versions tell a refused connection in different words.
	const refused, noConnection = "tasker: cannot reach origin: connection refused", "tasker: cannot reach origin: could not connect"

	for _, c := range []struct{ name, url, want string }{
		{"missing path", filepath.Join(t.TempDir(), "missing"), "tasker: origin was not found, or you have no access to it"},
		{"closed port", closed, refused},
		{"http 401", unauthorized, "tasker: origin refused your credentials"},
		{"http 404", notFound, "tasker: origin was not found, or you have no access to it"},
	} {
		t.Run(c.name, func(t *testing.T) {
			err, stderr := syncFails(t, c.url, SyncOptions{})
			if err.Error() != c.want && (c.want != refused || err.Error() != noConnection) {
				t.Errorf("err = %q, want %q", err, c.want)
			}
			if stderr != "" {
				t.Errorf("stderr = %q, want nothing", stderr)
			}
			var ee *exec.ExitError
			if !errors.As(err, &ee) {
				t.Error("the error does not wrap git's exit")
			}
		})
	}
	t.Run("http 500", func(t *testing.T) {
		err, stderr := syncFails(t, broken, SyncOptions{})
		if err.Error() != "tasker: git fetch origin: exited 128" {
			t.Errorf("err = %q, want git's exit code", err)
		}
		if !strings.Contains(stderr, "fatal: ") || !strings.Contains(stderr, "500") {
			t.Errorf("stderr = %q, want git's message", stderr)
		}
	})
}

// Serial: it swaps netTimeout.
func TestSyncTimeoutLine(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0") // never accepted: silence
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	prev := netTimeout
	netTimeout = 50 * time.Millisecond
	t.Cleanup(func() { netTimeout = prev })
	err, _ = syncFails(t, "http://"+ln.Addr().String()+"/x.git", SyncOptions{})
	if err.Error() != "tasker: cannot reach origin: timed out after 50ms" {
		t.Errorf("err = %q", err)
	}
}
