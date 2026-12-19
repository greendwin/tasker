package cli

import (
	"runtime/debug"
	"strings"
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
