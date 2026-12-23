package cli

import "testing"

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
