package cli

import (
	"bytes"
	"fmt"
	"regexp"
	"strings"

	"github.com/greendwin/tasker/internal/render"
	"github.com/spf13/cobra"
)

// paintHelp makes root and every command beneath it print cobra's help in
// colour where the run paints stdout (see paintUsage). The words stay cobra's.
func paintHelp(e *env, root *cobra.Command) {
	plainHelp := root.HelpFunc()
	root.SetHelpFunc(func(cmd *cobra.Command, args []string) {
		if !e.color() {
			plainHelp(cmd, args)
			return
		}
		var b bytes.Buffer
		cmd.SetOut(&b)
		plainHelp(cmd, args)
		cmd.SetOut(nil) // the root's again
		root.SetOut(e.stdout)

		usage := cmd.UsageString()
		about, ok := strings.CutSuffix(b.String(), usage)
		if !ok {
			about, usage = b.String(), ""
		}
		fmt.Fprint(e.stdout, about+paintUsage(usage, cmd.CommandPath(), render.NewStyles(true)))
	})
}

var (
	// usageHeading is a heading of cobra's usage text, such as "Global Flags:".
	usageHeading = regexp.MustCompile(`^[A-Z][A-Za-z ]*:$`)
	// usageCommand is a line of the command list up to the name's end.
	usageCommand = regexp.MustCompile(`^(  )(\S+)`)
	// usageFlag is a line of a flag list up to the name's end.
	usageFlag = regexp.MustCompile(`^( {2,6})(?:(-\w)(, ))?(--[\w-]+)`)
)

// paintUsage is the usage text of the command at path with the headings bold
// and the names of commands and flags in the Command style.
func paintUsage(usage, path string, st render.Styles) string {
	lines := strings.Split(usage, "\n")
	section := ""
	for i, l := range lines {
		switch {
		case usageHeading.MatchString(l):
			section = l
			lines[i] = st.Section(l)
		case section == "Usage:":
			if rest, ok := strings.CutPrefix(l, "  "+path); ok {
				lines[i] = "  " + st.Command(path) + rest
			}
		case strings.HasSuffix(section, "Commands:"):
			if m := usageCommand.FindStringSubmatch(l); m != nil {
				lines[i] = m[1] + st.Command(m[2]) + l[len(m[0]):]
			}
		case strings.HasSuffix(section, "Flags:"):
			if m := usageFlag.FindStringSubmatch(l); m != nil {
				lines[i] = m[1] + st.Command(m[2]) + m[3] + st.Command(m[4]) + l[len(m[0]):]
			}
		}
	}
	return strings.Join(lines, "\n")
}
