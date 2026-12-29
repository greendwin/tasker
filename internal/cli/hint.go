package cli

import (
	"strings"

	"github.com/greendwin/tasker/internal/render"
)

// howTo is a hint: "To <what>:" and the commands that do it, in the command
// colour, indented by four spaces and set off by a blank line from the facts
// above it.
func howTo(st render.Styles, what string, commands ...string) string {
	var b strings.Builder
	b.WriteString("\nTo " + what + ":\n")
	for _, c := range commands {
		b.WriteString("    " + st.Command(c) + "\n")
	}
	return b.String()
}

// paintCommands paints the commands in an error's text: the lines indented by
// four spaces right below a line that ends in a colon. An error is made
// without colour, as the MCP server shows the same ones.
func paintCommands(text string, st render.Styles) string {
	lines := strings.Split(text, "\n")
	commands := false
	for i, line := range lines {
		c, indented := strings.CutPrefix(line, "    ")
		if indented && commands && c != "" {
			lines[i] = "    " + st.Command(c)
			continue
		}
		commands = strings.HasSuffix(line, ":")
	}
	return strings.Join(lines, "\n")
}
