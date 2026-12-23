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

// netIO is the standard input and error of a network git command; nil fields
// mean no input and discarded error output.
type netIO struct {
	Stdin  io.Reader
	Stderr io.Writer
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
	err    error
}

func (e *netError) Error() string {
	if e.remote != "" {
		return "tasker: " + e.cmd + " " + e.remote + ": " + e.reason
	}
	return e.cmd + ": " + e.reason
}
func (e *netError) Unwrap() error { return e.err }

// netFailed is the error of a failed git command on remote: "tasker: git
// <command> <remote>: <reason>".
func netFailed(remote string, err error) error {
	var ne *netError
	if errors.As(err, &ne) {
		return &netError{cmd: ne.cmd, remote: remote, reason: ne.reason, err: ne.err}
	}
	if strings.HasPrefix(err.Error(), "tasker:") {
		return err
	}
	return fmt.Errorf("tasker: %w", err)
}

// shortDuration formats d without trailing zero units: 10m0s is 10m.
func shortDuration(d time.Duration) string {
	s := d.String()
	if strings.HasSuffix(s, "m0s") {
		s = strings.TrimSuffix(s, "0s")
	}
	if strings.HasSuffix(s, "h0m") {
		s = strings.TrimSuffix(s, "0m")
	}
	return s
}

// gitNet runs git on gitDir for at most netTimeout, returning its standard
// output. A failure is a *netError wrapping the *exec.ExitError.
func gitNet(ctx context.Context, gitDir string, io netIO, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, netTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"--git-dir=" + gitDir}, args...)...)
	cmd.Env = gitEnv()
	cmd.WaitDelay = 5 * time.Second
	cmd.Stdin = io.Stdin
	cmd.Stderr = io.Stderr
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	if err := cmd.Run(); err != nil {
		reason := err.Error()
		var ee *exec.ExitError
		var xe *exec.Error
		switch {
		case errors.As(err, &xe):
			return stdout.String(), fmt.Errorf("tasker: cannot run git: %w", xe.Err)
		case errors.Is(ctx.Err(), context.DeadlineExceeded):
			reason = "timed out after " + shortDuration(netTimeout)
		case errors.As(err, &ee) && ee.ExitCode() >= 0:
			reason = fmt.Sprintf("exited %d", ee.ExitCode())
		case errors.As(err, &ee):
			reason = "killed by signal"
		}
		return stdout.String(), &netError{cmd: "git " + args[0], reason: reason, err: err}
	}
	return stdout.String(), nil
}

// gitExit runs git locally and returns its exit code and standard error; err
// is set when git could not run or was killed by a signal.
func gitExit(gitDir string, args ...string) (code int, stdout, stderr string, err error) {
	cmd := exec.Command("git", append([]string{"--git-dir=" + gitDir}, args...)...)
	cmd.Env = gitEnv()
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
