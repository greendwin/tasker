package cli

import (
	"fmt"
	"runtime/debug"
	"strings"

	"github.com/spf13/cobra"

	"github.com/greendwin/tasker/internal/render"
	"github.com/greendwin/tasker/internal/update"
)

// version is the release version stamped at link time by release builds
// (`-ldflags -X github.com/greendwin/tasker/internal/cli.version=<v>`, see
// .goreleaser.yaml). It is empty in every other build.
var version string

// buildVersion is the version tasker reports. There is no version constant:
// the git tag is the single place a release's version is written. Release
// binaries carry it through the link-time stamp; `go install …@vX.Y.Z` and
// local builds of a checkout get it from the module version Go stamps into
// the build info.
func buildVersion() string {
	stamped := ""
	if info, ok := debug.ReadBuildInfo(); ok {
		stamped = info.Main.Version
	}
	return pickVersion(version, stamped)
}

// pickVersion prefers the link-time stamp and falls back to the build info's
// module version; both go through displayVersion.
func pickVersion(stamp, buildInfo string) string {
	if stamp != "" {
		return displayVersion(stamp)
	}
	return displayVersion(buildInfo)
}

// displayVersion maps the stamped module version to what --version prints:
// the leading "v" is dropped, and a build with no stamp ("(devel)" from
// `go run`, or nothing at all) is "dev".
func displayVersion(stamped string) string {
	if stamped == "" || stamped == "(devel)" {
		return "dev"
	}
	return strings.TrimPrefix(stamped, "v")
}

func newVersionCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the tasker version and whether a newer one is released",
		Long: "Print the running version, the latest release and whether this tasker is\n" +
			"outdated, with how to update it when it is. This sends one request to GitHub, 2\n" +
			"seconds at most, unless tasker is built from a checkout or the git setting\n" +
			"tasker.updateCheck is false. A check that fails is reported as unknown, not as\n" +
			"an error.\n\n" +
			"tasker --version prints the running version alone and sends nothing.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c := newUpdateChecker(e.dir)
			a := c.Ask(cmd.Context())
			printVersion(e, c.Current, a)
			return nil
		},
	}
}

// printVersion prints one row per fact. The labels never change, for scripts
// and agents to read, and are never painted; only an outdated tasker has the
// update row.
func printVersion(e *env, current string, a update.Answer) {
	st := render.NewStyles(e.color())
	latest, status := a.Latest, ""
	switch a.Status {
	case update.UpToDate:
		status = st.Success("up to date")
	case update.Outdated:
		current, latest, status = st.Warn(current), st.Success(latest), st.Warn("outdated")
	case update.Unknown:
		latest, status = "unknown", st.Warn("unknown ("+a.Reason+")")
	case update.Off:
		latest, status = "-", "not checked (tasker.updateCheck is false)"
	case update.Checkout:
		latest, status = "-", "not checked (built from a checkout)"
	}
	row := func(label, value string) { fmt.Fprintf(e.stdout, "%-7s  %s\n", label, value) }
	row("version", current)
	row("latest", latest)
	row("status", status)
	if a.Status == update.Outdated {
		row("update", st.Command(howToUpdate()))
	}
}
