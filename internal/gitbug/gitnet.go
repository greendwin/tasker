// This file runs the git binary for sync: the commands that reach a remote,
// bounded in time, and local ones whose exit code is an answer.
package gitbug

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"
)

// netTimeout bounds one network git command.
var netTimeout = 10 * time.Minute

// netWaitDelay is how long a network git command that ended waits for others
// to close its output: a killed git's helpers, or an ssh connection master.
const netWaitDelay = time.Second

// netIO is the standard input and error of a network git command; nil fields
// mean no input and discarded error output. Stderr gets what stderrFilter
// passes on.
type netIO struct {
	Stdin  io.Reader
	Stderr io.Writer
	// NoPrompt makes git fail where it would ask, with SSHCommand ("" for
	// git's own choice) as GIT_SSH_COMMAND; Stdin is then ignored.
	NoPrompt   bool
	SSHCommand string
	// SkipBrokenRefs makes git pass over refs whose object it does not find,
	// where it would refuse. The command must not clean up (--no-auto-gc):
	// what only such a ref keeps would look unused.
	SkipBrokenRefs bool
	// ps is syncHooks.ps.
	ps string
}

// locationVars are the variables that point git at a repository other than
// the one --git-dir names, as a git hook sets them.
var locationVars = map[string]bool{
	"GIT_DIR":                          true,
	"GIT_WORK_TREE":                    true,
	"GIT_INDEX_FILE":                   true,
	"GIT_OBJECT_DIRECTORY":             true,
	"GIT_ALTERNATE_OBJECT_DIRECTORIES": true,
	"GIT_COMMON_DIR":                   true,
	"GIT_NAMESPACE":                    true,
	"GIT_PREFIX":                       true,
}

// gitEnv is the environment of a git run: the current one without the
// location variables, with messages in C.
func gitEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if locationVars[strings.ToUpper(name)] {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "LC_ALL=C")
}

// netError is a failed network git command. Its text is "git <command>:
// <reason>"; callers that know the remote compose their own with netFailed.
type netError struct {
	cmd    string
	remote string // set by netFailed; the text then names it and leads with "tasker:"
	reason string
	// failure, when it has a kind, is what git said went wrong; the text of
	// an error that names its remote is then failure's line.
	failure netFailure
	// noPrompt is set when git was not let to ask: asking may be all it takes.
	noPrompt bool
	err      error
}

func (e *netError) Error() string {
	if e.remote != "" && e.failure.kind != failNone {
		line := "tasker: " + e.failure.line(e.remote)
		if e.noPrompt && (e.failure.kind == failCredentials || e.failure.kind == failHostKey) {
			line += "; run tasker sync in a terminal"
		}
		return line
	}
	if e.remote != "" {
		return "tasker: " + e.cmd + " " + e.remote + ": " + e.reason
	}
	return e.cmd + ": " + e.reason
}
func (e *netError) Unwrap() error { return e.err }

// startError is a git that could not be run at all. It is no failure of a
// remote, so its text names none.
type startError struct{ err error }

func (e *startError) Error() string { return "tasker: cannot run git: " + e.err.Error() }
func (e *startError) Unwrap() error { return e.err }

// netFailed is the error of a failed git command on remote: "tasker: git
// <command> <remote>: <reason>", or the one line of a recognised failure. A
// startError stays as it is.
func netFailed(remote string, err error) error {
	var ne *netError
	if errors.As(err, &ne) {
		named := *ne
		named.remote = remote
		return &named
	}
	if _, ok := errors.AsType[*startError](err); ok {
		return err
	}
	return fmt.Errorf("tasker: %w", err)
}

// shortDuration formats d without trailing zero units: 10m0s is 10m, and one
// minute is 60s.
func shortDuration(d time.Duration) string {
	if d == time.Minute {
		return "60s"
	}
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// gitNet runs git on gitDir for at most netTimeout (quietNetTimeout in
// no-prompt mode), returning its standard output. A failure is a *netError
// wrapping the *exec.ExitError, or a *startError when git did not run.
func gitNet(ctx context.Context, gitDir string, io netIO, args ...string) (string, error) {
	limit := netTimeout
	if io.NoPrompt {
		limit = quietNetTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"--git-dir=" + gitDir}, args...)...)
	cmd.Env = gitEnv()
	cmd.WaitDelay = netWaitDelay
	if io.NoPrompt {
		cmd.Env = append(cmd.Env, noPromptEnv(io.SSHCommand)...)
	} else {
		cmd.Stdin = io.Stdin
	}
	if io.SkipBrokenRefs {
		cmd.Env = append(cmd.Env, "GIT_REF_PARANOIA=0")
	}
	filter := newStderrFilter(io.Stderr)
	cmd.Stderr = filter
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	err := runNet(cmd, io.NoPrompt, io.ps)
	if errors.Is(err, exec.ErrWaitDelay) {
		err = nil // git succeeded; only a child it left behind held its output
	}
	failure, lastError := filter.finish(err != nil)
	if err != nil {
		reason := err.Error()
		var ee *exec.ExitError
		var xe *exec.Error
		switch {
		case errors.As(err, &xe):
			return stdout.String(), &startError{xe.Err}
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			reason = "timed out after " + shortDuration(limit)
			failure = netFailure{failUnreachable, reason}
		case errors.As(err, &ee) && ee.ExitCode() >= 0:
			reason = fmt.Sprintf("exited %d", ee.ExitCode())
			if io.NoPrompt && lastError != "" {
				reason = lastError // nobody sees git's own output
			}
		case errors.As(err, &ee):
			reason = "killed by signal"
		}
		return stdout.String(), &netError{cmd: "git " + args[0], reason: reason, failure: failure, noPrompt: io.NoPrompt, err: err}
	}
	return stdout.String(), nil
}

// gitExit runs git locally, out of reach of the terminal's Ctrl+C (see
// ownGroup), and returns its exit code and standard error; err is set when git
// could not run or was killed by a signal.
func gitExit(gitDir string, args ...string) (code int, stdout, stderr string, err error) {
	cmd := exec.Command("git", append([]string{"--git-dir=" + gitDir}, args...)...)
	cmd.Env = gitEnv()
	ownGroup(cmd)
	var out, errOut bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errOut
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			if ee.ExitCode() < 0 {
				return -1, out.String(), errOut.String(), fmt.Errorf("git %s: killed by signal", args[0])
			}
			return ee.ExitCode(), out.String(), errOut.String(), nil
		}
		return 0, out.String(), errOut.String(), fmt.Errorf("git %s: %w", args[0], err)
	}
	return 0, out.String(), errOut.String(), nil
}

// gitFailed is the error of a local git command that exited code: what names
// the command and its telling arguments, without the leading "git ".
func gitFailed(what string, code int, stderr string) error {
	msg := fmt.Sprintf("tasker: git %s: exited %d", what, code)
	if stderr = strings.TrimRight(stderr, " \t\r\n"); stderr != "" {
		msg += ": " + stderr
	}
	return errors.New(msg)
}
