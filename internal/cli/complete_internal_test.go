package cli

import "testing"

func TestDescribe(t *testing.T) {
	t.Parallel()

	if got, want := describe("a1", "x\ny\tz\x1b[1m"), "a1\tx y z [1m"; got != want {
		t.Errorf("describe = %q, want %q", got, want)
	}
}

func TestLastItem(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct{ in, before, item string }{
		{"", "", ""},
		{"a", "", "a"},
		{"a,b", "a,", "b"},
		{"a,", "a,", ""},
	} {
		if before, item := lastItem(tc.in); before != tc.before || item != tc.item {
			t.Errorf("lastItem(%q) = %q, %q; want %q, %q", tc.in, before, item, tc.before, tc.item)
		}
	}
}
