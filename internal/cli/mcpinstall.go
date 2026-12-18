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

var errInstallScopes = errors.New("tasker: give only one of --user and --project")

const mcpInstallJSON = `{
  "mcpServers": {
    "tasker": {
      "command": "tasker",
      "args": ["mcp"]
    }
  }
}
`

func newMcpInstallCmd(e *env) *cobra.Command {
	var user, project bool
	cmd := &cobra.Command{
		Use:   "install",
		Short: "Print how to register tasker mcp with Claude Code",
		Long: "Print the command that registers tasker's MCP server with Claude Code. Nothing\n" +
			"is installed: run the printed command yourself.\n\n" +
			"Without a flag the server is registered in Claude's local scope: this project,\n" +
			"only you. --user registers it for every project; the server finds the repository\n" +
			"from the session's folder, and outside a repository it refuses each call.\n" +
			"--project registers it in the project's .mcp.json, to commit for everyone; the\n" +
			"file's content is printed too.\n\n" +
			"The command names tasker as found on PATH. When that is not this binary, or\n" +
			"tasker is not on PATH, a warning says so.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if user && project {
				return errInstallScopes
			}
			runMcpInstall(e, user, project)
			return nil
		},
	}
	cmd.Flags().BoolVar(&user, "user", false, "register for every project (Claude's user scope)")
	cmd.Flags().BoolVar(&project, "project", false, "register in the project's .mcp.json (Claude's project scope)")
	return cmd
}

func runMcpInstall(e *env, user, project bool) {
	switch {
	case user:
		fmt.Fprintln(e.stdout, "claude mcp add --scope user tasker -- tasker mcp")
	case project:
		fmt.Fprintln(e.stdout, "claude mcp add --scope project tasker -- tasker mcp")
		fmt.Fprint(e.stdout, "\nor commit this as .mcp.json in the project's root:\n\n"+mcpInstallJSON)
	default:
		fmt.Fprintln(e.stdout, "claude mcp add tasker -- tasker mcp")
	}
	if w := pathWarning(); w != "" {
		printWarning(e, w)
	}
}

// pathWarning is the warning about the tasker an MCP client would start, or ""
// when that is this binary.
func pathWarning() string {
	onPath, err := lookTasker()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return "tasker is not on PATH; install it with go install github.com/greendwin/tasker/cmd/tasker@latest"
		}
		return fmt.Sprintf("cannot look tasker up on PATH: %s", err)
	}
	self, err := selfExecutable()
	if err != nil || sameFile(onPath, self) {
		return ""
	}
	return fmt.Sprintf("tasker on PATH is %s, not this binary (%s); the client will start the one on PATH", onPath, self)
}

// sameFile reports whether a and b name one file once symlinks are resolved. A
// path that cannot be resolved counts as different.
func sameFile(a, b string) bool {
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
