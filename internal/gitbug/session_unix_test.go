//go:build unix

package gitbug

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// syncWithHangingSSH starts an interactive sync whose ssh hangs, and returns
// ssh's pid, the cancel and the sync's error. ps is syncHooks.ps.
func syncWithHangingSSH(t *testing.T, ps string) (pid int, cancel func(), done chan error) {
	t.Helper()
	pidFile := filepath.Join(t.TempDir(), "pid")
	ssh := writeScript(t, "ssh", fmt.Sprintf("echo $$ > '%[1]s.tmp'; mv '%[1]s.tmp' '%[1]s'; exec sleep 60", pidFile))
	dir := newClone(t, "ssh://h.invalid/x")
	useSSH(t, dir, ssh)
	writeTask(t, dir, "A")
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	done = make(chan error, 1)
	go func() {
		_, err := Sync(dir, SyncOptions{Context: ctx, hooks: syncHooks{ps: ps}})
		done <- err
	}()
	for end := time.Now().Add(10 * time.Second); pid == 0 && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		b, _ := os.ReadFile(pidFile)
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if pid == 0 {
		t.Fatal("ssh did not start")
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	return pid, cancel, done
}

// stopsInterrupted waits for the sync to say it was interrupted.
func stopsInterrupted(t *testing.T, done chan error) {
	t.Helper()
	select {
	case err := <-done:
		if !errors.Is(err, ErrSyncInterrupted) {
			t.Errorf("err = %v, want ErrSyncInterrupted", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the sync did not stop")
	}
}

func TestInteractiveCancelLeavesNoChild(t *testing.T) {
	t.Parallel()

	pid, cancel, done := syncWithHangingSSH(t, "")
	cancel()
	stopsInterrupted(t, done)
	for end := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("ssh is still running")
		}
	}
}

// Without a ps that works a cancel still ends git, and quickly.
func TestInteractiveCancelWithoutPs(t *testing.T) {
	t.Parallel()

	for name, ps := range map[string]string{
		"missing": "no-such-ps",
		"hanging": writeScript(t, "ps", "exec sleep 60"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, cancel, done := syncWithHangingSSH(t, ps)
			cancel()
			stopsInterrupted(t, done)
		})
	}
}

func TestDescendantsIn(t *testing.T) {
	t.Parallel()

	ps := "  10  1\n 11 10\n12 11\n13 1\n junk\n14 10 x\n 15 12\n 10 15\n"
	if got, want := descendantsIn(ps, 10), []int{11, 12, 15}; !slices.Equal(got, want) {
		t.Errorf("descendantsIn = %v, want %v", got, want)
	}
}

// A terminal's Ctrl+C goes to the foreground process group: a local git must
// not be in tasker's.
func TestLocalGitHasItsOwnGroup(t *testing.T) {
	t.Parallel()

	cmd := exec.Command("sleep", "60")
	ownGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = cmd.Process.Kill(); _ = cmd.Wait() }()
	if pg, err := syscall.Getpgid(cmd.Process.Pid); err != nil || pg != cmd.Process.Pid {
		t.Errorf("process group = %d, %v; want its own, %d", pg, err, cmd.Process.Pid)
	}
	// And gitExit uses it: the alias prints its shell's process group.
	dir := newClone(t, "unused")
	runGit(t, dir, "config", "alias.pgid", `!ps -o pgid= -p $$`)
	code, out, stderr, err := gitExit(filepath.Join(dir, ".git"), "pgid")
	if err != nil || code != 0 {
		t.Fatalf("gitExit = %d, %v: %s", code, err, stderr)
	}
	if got := strings.TrimSpace(out); got == "" || got == strconv.Itoa(syscall.Getpgrp()) {
		t.Errorf("git ran in process group %q, the test's own", got)
	}
}

// The garbage collection after a write is kept from Ctrl+C like the other
// local git commands. git runs the pre-auto-gc hook in its own group; the hook
// then calls the collection off.
func TestGCHasItsOwnGroup(t *testing.T) {
	t.Parallel()

	gitDir := filepath.Join(newClone(t, "unused"), ".git")
	runGit(t, filepath.Dir(gitDir), "config", "gc.auto", "1")
	loose := filepath.Join(gitDir, "objects", "17")
	hooks := filepath.Join(gitDir, "hooks")
	for _, d := range []string{loose, hooks} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 4 {
		if err := os.WriteFile(filepath.Join(loose, strings.Repeat("0", 37)+strconv.Itoa(i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	runGit(t, filepath.Dir(gitDir), "config", "core.hooksPath", hooks)
	seen := filepath.Join(gitDir, "pgid")
	hook := "#!/bin/sh\nps -o pgid= -p $$ >'" + seen + "'\nexit 1\n"
	if err := os.WriteFile(filepath.Join(hooks, "pre-auto-gc"), []byte(hook), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := runGC(gitDir); err != nil {
		t.Fatal(err)
	}
	out, err := os.ReadFile(seen)
	if err != nil {
		t.Fatal("the hook did not run:", err)
	}
	if got := strings.TrimSpace(string(out)); got == "" || got == strconv.Itoa(syscall.Getpgrp()) {
		t.Errorf("git gc ran in process group %q, the test's own", got)
	}
}
