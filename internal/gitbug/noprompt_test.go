package gitbug

import (
	"bytes"
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/greendwin/tasker/internal/testrepo"
)

func TestNoPromptSSH(t *testing.T) {
	t.Parallel()

	for _, c := range []struct {
		name string
		env  map[string]string
		cfg  map[string]string
		want string
	}{
		{"nothing set", nil, nil, "ssh -o BatchMode=yes"},
		{"command", map[string]string{"GIT_SSH_COMMAND": `ssh -i "/a b/key"`}, nil,
			`ssh -i "/a b/key" -o BatchMode=yes`},
		{"config", nil, map[string]string{"core.sshCommand": "ssh -p 2222"}, "ssh -p 2222 -o BatchMode=yes"},
		{"command before config", map[string]string{"GIT_SSH_COMMAND": "ssh -v"},
			map[string]string{"core.sshCommand": "ssh -p 2222"}, "ssh -v -o BatchMode=yes"},
		{"config before program", map[string]string{"GIT_SSH": "/opt/ssh"},
			map[string]string{"core.sshCommand": "ssh -p 2222"}, "ssh -p 2222 -o BatchMode=yes"},
		{"program", map[string]string{"GIT_SSH": "/opt/my tools/ssh"}, nil, "'/opt/my tools/ssh' -o BatchMode=yes"},
		{"program with a quote", map[string]string{"GIT_SSH": "/opt/it's/ssh"}, nil, `'/opt/it'\''s/ssh' -o BatchMode=yes`},
		{"plink", map[string]string{"GIT_SSH_COMMAND": `"C:/Program Files/PuTTY/plink.exe"`}, nil,
			`"C:/Program Files/PuTTY/plink.exe" -batch`},
		{"plink with backslashes", map[string]string{"GIT_SSH": `C:\PuTTY\PLINK.EXE`}, nil,
			`'C:\PuTTY\PLINK.EXE' -batch`},
		{"tortoiseplink", map[string]string{"GIT_SSH": `C:\PuTTY\TortoisePlink.EXE`}, nil, ""},
		{"variant tortoiseplink", map[string]string{"GIT_SSH_COMMAND": "tp", "GIT_SSH_VARIANT": "tortoiseplink"}, nil, ""},
		{"program named putty", map[string]string{"GIT_SSH_COMMAND": "putty"}, nil, ""},
		{"variant putty", map[string]string{"GIT_SSH_COMMAND": "my-putty"},
			map[string]string{"ssh.variant": "putty"}, "my-putty -batch"},
		{"unknown", map[string]string{"GIT_SSH_COMMAND": "my-wrapper"}, nil, ""},
		{"unknown named ssh", map[string]string{"GIT_SSH_COMMAND": "my-wrapper"},
			map[string]string{"ssh.variant": "ssh"}, "my-wrapper -o BatchMode=yes"},
		{"auto", map[string]string{"GIT_SSH_VARIANT": "auto"}, nil, "ssh -o BatchMode=yes"},
		{"simple", map[string]string{"GIT_SSH_VARIANT": "simple"}, nil, ""},
		{"variant before config", map[string]string{"GIT_SSH_VARIANT": "simple"},
			map[string]string{"ssh.variant": "ssh"}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			dir := testrepo.New(t)
			for k, v := range c.cfg {
				runGit(t, dir, "config", k, v)
			}
			config := func(k string) string { return gitConfigValue(filepath.Join(dir, ".git"), k) }
			if got := noPromptSSH(func(k string) string { return c.env[k] }, config); got != c.want {
				t.Errorf("noPromptSSH = %q, want %q", got, c.want)
			}
		})
	}
}

// writeScript writes an executable shell script called name and returns its path.
func writeScript(t *testing.T, name, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs shell scripts")
	}
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// Serial, as every test below that sets the environment.
func TestNoPromptNeverRunsAskpass(t *testing.T) {
	ran := filepath.Join(t.TempDir(), "ran")
	t.Setenv("RAN", ran)
	askpass := writeScript(t, "askpass", `echo x >> "$RAN"; echo secret`)
	t.Setenv("GIT_ASKPASS", askpass)
	t.Setenv("SSH_ASKPASS", askpass)
	dir := newClone(t, statusServer(t, http.StatusUnauthorized))
	runGit(t, dir, "config", "core.askPass", askpass)
	writeTask(t, dir, "A")

	_, err := Sync(dir, SyncOptions{NoPrompt: true})
	if err == nil || err.Error() != "tasker: origin refused your credentials; run tasker sync in a terminal" {
		t.Errorf("err = %v", err)
	}
	if _, err := os.Stat(ran); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("askpass ran (stat: %v)", err)
	}
}

func TestNoPromptPassesBatchModeToSSH(t *testing.T) {
	args := filepath.Join(t.TempDir(), "args")
	t.Setenv("ARGS", args)
	t.Setenv("GIT_SSH_COMMAND", writeScript(t, "ssh", `echo "$@" >> "$ARGS"; exit 255`))
	_, _ = syncFails(t, "ssh://h.invalid/x", SyncOptions{NoPrompt: true})
	got, err := os.ReadFile(args)
	if err != nil || !strings.Contains(string(got), "-o BatchMode=yes") {
		t.Errorf("ssh arguments = %q (%v), want BatchMode", got, err)
	}
}

// The system config is git's own business: only git knows where it is.
func TestNoPromptUsesTheSystemConfigsSSH(t *testing.T) {
	args := filepath.Join(t.TempDir(), "args")
	t.Setenv("ARGS", args)
	script := writeScript(t, "ssh", `echo "$@" >> "$ARGS"; exit 255`)
	system := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(system, []byte("[core]\n\tsshCommand = "+script+" -F system\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "0")
	t.Setenv("GIT_CONFIG_SYSTEM", system)
	_, _ = syncFails(t, "ssh://h.invalid/x", SyncOptions{NoPrompt: true})
	got, err := os.ReadFile(args)
	if err != nil || !strings.Contains(string(got), "-F system -o BatchMode=yes") {
		t.Errorf("ssh arguments = %q (%v), want the system config's and BatchMode", got, err)
	}
}

func TestNoPromptHostKeyLine(t *testing.T) {
	t.Setenv("GIT_SSH_COMMAND", writeScript(t, "ssh", `echo "Host key verification failed." >&2; exit 255`))
	err, _ := syncFails(t, "ssh://h.invalid/x", SyncOptions{NoPrompt: true})
	if err.Error() != "tasker: origin's ssh host key is not trusted; run tasker sync in a terminal" {
		t.Errorf("err = %q", err)
	}
}

func TestNoPromptUnknownFailureNamesGitsReason(t *testing.T) {
	t.Parallel()

	dir := newClone(t, statusServer(t, http.StatusInternalServerError))
	writeTask(t, dir, "A")
	_, err := Sync(dir, SyncOptions{NoPrompt: true})
	if err == nil {
		t.Fatal("Sync succeeded")
	}
	msg := err.Error()
	if !strings.HasPrefix(msg, "tasker: git fetch origin: fatal: ") ||
		!strings.Contains(msg, "The requested URL returned error: 500") || strings.Contains(msg, "\n") {
		t.Errorf("err = %q, want git's reason on one line", msg)
	}
}

// Serial: it swaps quietNetTimeout.
func TestNoPromptHasItsOwnTimeLimit(t *testing.T) {
	if quietNetTimeout != 60*time.Second || shortDuration(quietNetTimeout) != "60s" {
		t.Errorf("limit = %v, said as %q; want 60s", quietNetTimeout, shortDuration(quietNetTimeout))
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0") // never accepted: silence
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	prev := quietNetTimeout
	quietNetTimeout = 50 * time.Millisecond
	t.Cleanup(func() { quietNetTimeout = prev })
	err, _ = syncFails(t, "http://"+ln.Addr().String()+"/x.git", SyncOptions{NoPrompt: true})
	if err.Error() != "tasker: cannot reach origin: timed out after 50ms" {
		t.Errorf("err = %q", err)
	}
}

func TestNoPromptIgnoresStdin(t *testing.T) {
	t.Parallel()

	dir := newClone(t, statusServer(t, http.StatusUnauthorized))
	writeTask(t, dir, "A")
	in := bytes.NewBufferString("typed\n")
	if _, err := Sync(dir, SyncOptions{NoPrompt: true, Stdin: in}); err == nil {
		t.Fatal("Sync succeeded")
	}
	if in.Len() != len("typed\n") {
		t.Error("the sync read its standard input")
	}
}

func TestNoPromptCancelLeavesNoChild(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	t.Setenv("PIDFILE", pidFile)
	t.Setenv("GIT_SSH_COMMAND", writeScript(t, "ssh", `echo $$ > "$PIDFILE.tmp"; mv "$PIDFILE.tmp" "$PIDFILE"; exec sleep 60`))
	dir := newClone(t, "ssh://h.invalid/x")
	writeTask(t, dir, "A")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := Sync(dir, SyncOptions{NoPrompt: true, Context: ctx})
		done <- err
	}()
	var pid string
	for end := time.Now().Add(10 * time.Second); pid == "" && time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
		b, _ := os.ReadFile(pidFile)
		pid = strings.TrimSpace(string(b))
	}
	if pid == "" {
		t.Fatal("ssh did not start")
	}
	t.Cleanup(func() { _ = exec.Command("kill", pid).Run() })
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, ErrSyncInterrupted) {
			t.Errorf("err = %v, want ErrSyncInterrupted", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the sync did not stop")
	}
	for end := time.Now().Add(5 * time.Second); exec.Command("kill", "-0", pid).Run() == nil; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("ssh is still running")
		}
	}
}

func TestNoPromptStillUsesACredentialHelper(t *testing.T) {
	t.Parallel()

	var authorized atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if user, pass, ok := r.BasicAuth(); ok && user == "u" && pass == "p" {
			authorized.Store(true)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("WWW-Authenticate", `Basic realm="x"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	dir := newClone(t, srv.URL+"/x.git")
	runGit(t, dir, "config", "credential.helper", `!f() { echo username=u; echo password=p; }; f`)
	writeTask(t, dir, "A")
	if _, err := Sync(dir, SyncOptions{NoPrompt: true}); err == nil {
		t.Fatal("Sync succeeded")
	}
	if !authorized.Load() {
		t.Error("the helper's credentials did not reach the server")
	}
}
