package cli

import "testing"

// displayVersion turns what Go stamped into the binary into what --version
// prints: the tag without its leading "v", whatever suffix Go added for an
// untagged or dirty build, and "dev" when there is no stamp at all.
func TestDisplayVersion(t *testing.T) {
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
