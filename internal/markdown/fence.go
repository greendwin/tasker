// Package markdown holds the little of Markdown's syntax the importers of old
// files need.
package markdown

import "strings"

// FenceOf is the fence a line opens or closes a code block with, "```" or
// "~~~", after at most three spaces; "" when it is not a fence.
func FenceOf(line string) string {
	trimmed := strings.TrimLeft(line, " ")
	if len(line)-len(trimmed) > 3 {
		return ""
	}
	for _, f := range []string{"```", "~~~"} {
		if strings.HasPrefix(trimmed, f) {
			return f
		}
	}
	return ""
}

// Fenced reports for each line whether it is part of a fenced code block, its
// fences included. A fence that is never closed opens no block.
func Fenced(lines []string) []bool {
	out := make([]bool, len(lines))
	for i := 0; i < len(lines); i++ {
		f := FenceOf(lines[i])
		if f == "" {
			continue
		}
		for end := i + 1; end < len(lines); end++ {
			if FenceOf(lines[end]) != f {
				continue
			}
			for ; i < end; i++ {
				out[i] = true
			}
			out[end] = true
			break
		}
	}
	return out
}
