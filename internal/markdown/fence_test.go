package markdown

import (
	"slices"
	"strings"
	"testing"
)

func TestFenced(t *testing.T) {
	for _, c := range []struct{ name, text, want string }{
		{"none", "a|b", ".."},
		{"block", "a|```go|b|```|c", ".xxx."},
		{"other fence inside", "~~~|```|~~~|a", "xxx."},
		{"two blocks", "```|a|```|b|~~~|~~~", "xxx.xx"},
		{"never closed", "```|a|~~~|b|~~~", "..xxx"},
		{"four spaces is no fence", "    ```|a|```", "..."},
	} {
		t.Run(c.name, func(t *testing.T) {
			var want []bool
			for _, r := range c.want {
				want = append(want, r == 'x')
			}
			if got := Fenced(strings.Split(c.text, "|")); !slices.Equal(got, want) {
				t.Errorf("Fenced(%q) = %v, want %v", c.text, got, want)
			}
		})
	}
}
