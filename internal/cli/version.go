package cli

import (
	"runtime/debug"
	"strings"
)

// buildVersion is the version tasker reports. There is no version constant:
// Go stamps the module version into the binary from git tags, both for
// `go install …@vX.Y.Z` and for a local build of a checkout, so the tag is
// the single place a release's version is written.
func buildVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	return displayVersion(info.Main.Version)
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
