package gitbug_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// gitbugPackage is the one package allowed to import git-bug.
const gitbugPackage = "github.com/greendwin/tasker/internal/gitbug"

// gitbugtestPackage writes git-bug tickets for tests. It may import git-bug
// itself, so no non-test code may import it: it ships in no binary.
const gitbugtestPackage = "github.com/greendwin/tasker/internal/gitbugtest"

// listedPackage is the subset of `go list -json` output this test needs.
type listedPackage struct {
	ImportPath   string
	Imports      []string
	TestImports  []string
	XTestImports []string
}

// TestOnlyGitbugPackageImportsGitBug guards the architecture: git-bug is a
// dependency behind internal/gitbug, so that every other package talks about
// tasks and the dependency can be swapped in one place.
//
// The graph is resolved once per target platform rather than only for the one
// the tests happen to run on. Build constraints select files by GOOS, so a
// _windows.go file reaching for git-bug would be invisible to a Linux run of
// this test, and tasker is meant to build on all three.
func TestOnlyGitbugPackageImportsGitBug(t *testing.T) {
	t.Parallel()

	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on PATH, cannot inspect the import graph")
	}

	for _, goos := range []string{"windows", "darwin", "linux"} {
		t.Run(goos, func(t *testing.T) {
			packages := listPackages(t, goos)

			checked := 0
			for _, pkg := range packages {
				if pkg.ImportPath == gitbugPackage {
					continue
				}
				if pkg.ImportPath == gitbugtestPackage {
					continue
				}
				checked++
				for _, imported := range pkg.Imports {
					if imported == gitbugtestPackage {
						t.Errorf("on %s, %s imports %s, a test-only package", goos, pkg.ImportPath, imported)
					}
				}
				for _, group := range [][]string{pkg.Imports, pkg.TestImports, pkg.XTestImports} {
					for _, imported := range group {
						if strings.HasPrefix(imported, "github.com/git-bug/") || strings.HasPrefix(imported, "github.com/go-git/") {
							t.Errorf("on %s, %s imports %s; only %s may import git-bug",
								goos, pkg.ImportPath, imported, gitbugPackage)
						}
					}
				}
			}
			if checked == 0 {
				t.Fatal("no package outside internal/gitbug was checked; the check would pass vacuously")
			}
		})
	}
}

// listPackages resolves the module's import graph as it stands for one target
// operating system. GOARCH is pinned alongside GOOS because not every pair is
// valid, and amd64 is the one all three targets have.
func listPackages(t *testing.T, goos string) []listedPackage {
	t.Helper()

	// The test binary runs in its own package directory; ./... from there
	// covers only internal/gitbug, so walk the whole module instead.
	cmd := exec.Command("go", "list", "-json", "github.com/greendwin/tasker/...")
	cmd.Env = append(os.Environ(), "GOOS="+goos, "GOARCH=amd64")

	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			t.Fatalf("go list for %s: %v\n%s", goos, err, exitErr.Stderr)
		}
		t.Fatalf("go list for %s: %v", goos, err)
	}

	packages, err := decodePackages(out)
	if err != nil {
		t.Fatalf("decoding go list output for %s: %v", goos, err)
	}
	if len(packages) == 0 {
		t.Fatalf("go list reported no packages for %s; the check would pass vacuously", goos)
	}
	return packages
}

// decodePackages reads the stream of JSON objects `go list -json` emits.
func decodePackages(out []byte) ([]listedPackage, error) {
	dec := json.NewDecoder(bytes.NewReader(out))

	var packages []listedPackage
	for {
		var pkg listedPackage
		err := dec.Decode(&pkg)
		if errors.Is(err, io.EOF) {
			return packages, nil
		}
		if err != nil {
			return nil, err
		}
		packages = append(packages, pkg)
	}
}
