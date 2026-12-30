package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug"
	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/testrepo"
)

func TestPaintCommands(t *testing.T) {
	t.Parallel()
	st := render.NewStyles(true)
	in := "it failed:\n  why  a reason\n\nTo do it:\n    one\n    two\n\nThen:\n\n    not one"
	want := strings.NewReplacer("    one", "    "+st.Command("one"), "    two", "    "+st.Command("two")).Replace(in)
	if got := paintCommands(in, st); got != want {
		t.Errorf("painted %q\nwant    %q", got, want)
	}
	if got := paintCommands(in, render.NewStyles(false)); got != in {
		t.Errorf("without colour %q, want it unchanged", got)
	}
}

// The commands of an error and of a hint are painted on a terminal alone.
func TestErrorAndHintCommandsAreCyan(t *testing.T) {
	t.Parallel()

	st := render.NewStyles(true)
	syncFails := syncReturns(gitbug.SyncResult{}, &gitbug.OldTicketsError{Remote: "origin", Missing: 2})
	dir := testrepo.New(t)
	for _, color := range []string{"always", "never"} {
		var out, errOut bytes.Buffer
		runAs(&env{syncBoard: syncFails}, []string{"--color=" + color, "sync"}, &out, &errOut, dir)
		if got, want := strings.Contains(errOut.String(), "\n    "+st.Command("tasker upgrade --move")+"\n"), color == "always"; got != want {
			t.Errorf("--color=%s: painted = %t in %q", color, got, errOut.String())
		}
	}
	if got, want := hintText(2, st), "the board; "+st.Command("tasker upgrade")+" imports them."; !strings.HasSuffix(got, want) {
		t.Errorf("hint = %q, want it to end %q", got, want)
	}
}

func TestSyncIsPainted(t *testing.T) {
	stubUpdates(t, released080)
	dir := testrepo.New(t)
	var out, errOut bytes.Buffer
	if code := Run([]string{"new", "A story"}, &out, &errOut, dir); code != 0 {
		t.Fatalf("exit %d: %s", code, &errOut)
	}
	ref, id := strings.Fields(out.String())[1], ""
	e, _ := testEnv(dir, nil)
	a, err := e.open()
	if err != nil {
		t.Fatal(err)
	}
	for i := range a.Board().Tasks {
		id = i
	}
	if err := a.Close(); err != nil {
		t.Fatal(err)
	}
	received := syncReturns(gitbug.SyncResult{Remote: "origin", Received: []string{id}, Landed: true}, nil)
	out.Reset()
	runAs(&env{terminal: terminals(&out, &errOut), syncBoard: received}, []string{"--color=always", "sync"}, &out, &errOut, dir)
	st := render.NewStyles(true)
	want := st.Success("Synced with origin: received 1 task.") + "\n  received  " +
		st.Ref(ref[:1]) + st.RefDigit(ref[1:]) + st.RefRest("/"+id[:7]) + "  A story\n"
	if got := out.String(); got != want {
		t.Errorf("stdout = %q\nwant     %q", got, want)
	}
	want = "tasker " + st.Success("0.8.0") + " is available (this is " + st.Warn("0.7.1") + ")\n\nTo update:\n    " + st.Command(goInstall) + "\n"
	if got := errOut.String(); got != want {
		t.Errorf("stderr = %q\nwant     %q", got, want)
	}

	out.Reset()
	runAs(&env{terminal: terminals(&out, &errOut)}, []string{"--color=always", "version"}, &out, &errOut, dir)
	want = "version  " + st.Warn("0.7.1") + "\nlatest   " + st.Success("0.8.0") + "\nstatus   " + st.Warn("outdated") + "\nupdate   " + st.Command(goInstall) + "\n"
	if got := out.String(); got != want {
		t.Errorf("version = %q\nwant      %q", got, want)
	}
}
