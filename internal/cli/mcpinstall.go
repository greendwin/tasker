package cli

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/spf13/cobra"

	"github.com/greendwin/tasker/internal/render"
)

// lookTasker finds the tasker an MCP client would start, and selfExecutable
// is the binary that is running; variables so a test can stand in for PATH.
var (
	lookTasker     = lookPathOnly
	selfExecutable = os.Executable
)

// lookPathOnly finds tasker in PATH's absolute folders alone. exec.LookPath
// also accepts the current folder (on Windows, before PATH) and then fails
// with exec.ErrDot, but a client starts from a folder of its own, so a tasker
// found there says nothing about the one it would run.
func lookPathOnly() (string, error) {
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !filepath.IsAbs(dir) {
			continue
		}
		// A name with a folder is checked as it is, with PATHEXT on Windows.
		if p, err := exec.LookPath(filepath.Join(dir, "tasker")); err == nil {
			return p, nil
		}
	}
	return "", exec.ErrNotFound
}

const mcpInstallJSON = `{
  "mcpServers": {
    "tasker": {
      "command": "tasker",
      "args": ["mcp"]
    }
  }
}`

const goInstall = "go install github.com/greendwin/tasker/cmd/tasker@latest"

func newMcpInstallCmd(e *env) *cobra.Command {
	return &cobra.Command{
		Use:   "install",
		Short: "Print how to register tasker mcp with Claude Code",
		Long: "Print the commands that register tasker's MCP server with Claude Code, one per\n" +
			"scope: every project, this project for you alone, and this project for everyone\n" +
			"through its .mcp.json. Nothing is installed: run the one you want yourself.\n\n" +
			"The commands name tasker as found on PATH. When that is not this binary, or\n" +
			"tasker is not on PATH, a warning says so.\n\n" +
			"A server registered for every project (user scope) refuses calls made outside a\n" +
			"git repository.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			runMcpInstall(e)
			return nil
		},
	}
}

func runMcpInstall(e *env) {
	st := render.NewStyles(e.color())
	w := e.stdout
	heading := func(s string) { fmt.Fprintln(w, st.Section(s)) }
	// Count's faint is the palette's style for a quiet aside.
	note := func(s string) { fmt.Fprintln(w, "  "+st.Count(s)) }
	command := func(block string) {
		for _, line := range strings.Split(block, "\n") {
			fmt.Fprintln(w, "    "+st.Command(line))
		}
	}

	fmt.Fprint(w, "Register tasker's MCP server with Claude Code by running one of these:\n\n")
	heading("Every project (recommended)")
	note("Only you; the server works on whichever repository the session is in.")
	command("claude mcp add --scope user tasker -- tasker mcp")
	fmt.Fprintln(w)
	heading("This project, only you")
	command("claude mcp add tasker -- tasker mcp")
	fmt.Fprintln(w)
	heading("This project, everyone")
	note("Claude writes .mcp.json; commit it.")
	command("claude mcp add --scope project tasker -- tasker mcp")
	fmt.Fprintln(w, "  or add this to the project's .mcp.json:")
	command(mcpInstallJSON)
	fmt.Fprint(w, "\nOutside a git repository the server starts but refuses each call.\n")

	if text, fix := pathWarning(); text != "" {
		wst := render.NewStyles(e.colorFor(e.stderr))
		fmt.Fprintf(e.stderr, "%s %s", wst.Warn("tasker: warning:"), text)
		if fix != "" {
			fmt.Fprintf(e.stderr, ":\n    %s", wst.Command(fix))
		}
		fmt.Fprintln(e.stderr)
	}
}

// pathWarning is the warning about the tasker an MCP client would start and
// the command that fixes it, if one does; text is "" when that is this binary.
func pathWarning() (text, fix string) {
	onPath, err := lookTasker()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "tasker is not on PATH; install it with", goInstall
		}
		return fmt.Sprintf("cannot look tasker up on PATH: %s", err), ""
	}
	self, err := selfExecutable()
	if err != nil {
		return fmt.Sprintf("cannot tell whether tasker on PATH (%s) is this binary: %s", onPath, err), ""
	}
	if sameFile(onPath, self) {
		return "", ""
	}
	return fmt.Sprintf("tasker on PATH is %s, not this binary (%s); the client will start the one on PATH", onPath, self), ""
}

// sameFile reports whether a and b name one file: by file identity, which
// also sees through symlinks, hard links and Windows 8.3 short names. When
// either cannot be stat'ed it compares the paths once symlinks are resolved;
// a path that cannot be resolved counts as different.
func sameFile(a, b string) bool {
	if fa, err := os.Stat(a); err == nil {
		if fb, err := os.Stat(b); err == nil {
			return os.SameFile(fa, fb)
		}
	}
	ra, err := filepath.EvalSymlinks(a)
	if err != nil {
		return false
	}
	rb, err := filepath.EvalSymlinks(b)
	if err != nil {
		return false
	}
	ra, rb = filepath.Clean(ra), filepath.Clean(rb)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ra, rb)
	}
	return ra == rb
}
