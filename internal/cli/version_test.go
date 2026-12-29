package cli

import (
	"bytes"
	"net/http"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
	"github.com/greendwin/tasker/internal/update"
)

// displayVersion turns what Go stamped into the binary into what --version
// prints: the tag without its leading "v", whatever suffix Go added for an
// untagged or dirty build, and "dev" when there is no stamp at all.
func TestDisplayVersion(t *testing.T) {
	t.Parallel()

	cases := []struct{ in, want string }{
		{"v0.2.0", "0.2.0"},
		{"v0.2.1-0.20261129210407-f63d96ac7b80", "0.2.1-0.20261129210407-f63d96ac7b80"},
		{"v0.2.0+dirty", "0.2.0+dirty"},
		{"v0.3.0-rc.1", "0.3.0-rc.1"},
		{"(devel)", "dev"},
		{"", "dev"},
		{"0.2.0", "0.2.0"},
	}
	for _, c := range cases {
		if got := displayVersion(c.in); got != c.want {
			t.Errorf("displayVersion(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

// pickVersion chooses what --version prints: a release build's link-time
// stamp wins over Go's build info (which reads "+dirty" when GoReleaser's
// dist/ sits in the checkout); without a stamp, build info is used as before.
func TestPickVersion(t *testing.T) {
	t.Parallel()

	cases := []struct{ name, stamp, buildInfo, want string }{
		{"stamp wins over build info", "0.6.0", "v0.6.0+dirty", "0.6.0"},
		{"stamp with leading v", "v0.6.0", "(devel)", "0.6.0"},
		{"empty stamp falls back", "", "v0.5.0", "0.5.0"},
		{"nothing at all", "", "", "dev"},
		{"pre-release stamp", "0.6.0-rc.1", "", "0.6.0-rc.1"},
	}
	for _, c := range cases {
		if got := pickVersion(c.stamp, c.buildInfo); got != c.want {
			t.Errorf("%s: pickVersion(%q, %q) = %q, want %q", c.name, c.stamp, c.buildInfo, got, c.want)
		}
	}
}

// version's rows keep their labels in every state: /setup-tasker reads them.
func TestVersionCommand(t *testing.T) {
	stubUpdates(t, released080)
	server := newUpdateChecker
	dir := testrepo.New(t)
	check := func(current, want string) {
		t.Helper()
		newUpdateChecker = func(dir string) update.Checker {
			c := server(dir)
			c.Current = current
			return c
		}
		var out, errOut bytes.Buffer
		if code := Run([]string{"version"}, &out, &errOut, dir); code != 0 || errOut.Len() != 0 {
			t.Errorf("exit %d, stderr %q", code, &errOut)
		}
		if got := out.String(); got != want {
			t.Errorf("version prints\n%swant\n%s", got, want)
		}
	}
	check("0.7.1", "version  0.7.1\nlatest   0.8.0\nstatus   outdated\nupdate   "+goInstall+"\n")
	check("0.8.0", "version  0.8.0\nlatest   0.8.0\nstatus   up to date\n")
	check("dev", "version  dev\nlatest   -\nstatus   not checked (built from a checkout)\n")
	gitIn(t, dir, "", "config", "tasker.updateCheck", "false")
	check("0.7.1", "version  0.7.1\nlatest   -\nstatus   not checked (tasker.updateCheck is false)\n")
}

func TestVersionCommandCannotCheck(t *testing.T) {
	stubUpdates(t, func(http.ResponseWriter, *http.Request) {})
	var out, errOut bytes.Buffer
	if code := Run([]string{"version"}, &out, &errOut, testrepo.New(t)); code != 0 {
		t.Errorf("exit %d: %s", code, &errOut)
	}
	want := "version  0.7.1\nlatest   unknown\nstatus   unknown (github.com named no release)\n"
	if got := out.String(); got != want {
		t.Errorf("version prints\n%swant\n%s", got, want)
	}
}
