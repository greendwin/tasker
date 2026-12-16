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

// gitNet runs git on gitDir for at most netTimeout, returning its standard
// output. A non-zero exit is an *exec.ExitError wrapped in the error.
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
		return stdout.String(), fmt.Errorf("git %s: %w", args[0], err)
	}
	return stdout.String(), nil
}

// gitExit runs git locally and returns its exit code; err is set only when
// git could not run.
func gitExit(gitDir string, args ...string) (code int, stdout string, err error) {
	cmd := exec.Command("git", append([]string{"--git-dir=" + gitDir}, args...)...)
	cmd.Env = gitEnv()
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			return ee.ExitCode(), out.String(), nil
		}
		return 0, out.String(), fmt.Errorf("git %s: %w", args[0], err)
	}
	return 0, out.String(), nil
}
