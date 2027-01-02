package gitbug_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

const (
	// gitbugPackage is the one package whose shipped code may import the engine.
	gitbugPackage = "github.com/greendwin/tasker/internal/gitbug"

	// gitbugtestPackage writes git-bug tickets for tests. It may import the
	// engine, so no non-test code may import it: it ships in no binary.
	gitbugtestPackage = "github.com/greendwin/tasker/internal/gitbugtest"

	// enginePackage is the folder of git-bug's code, copied here (its NOTICE).
	enginePackage = gitbugPackage + "/engine"
)

// listedPackage is the subset of `go list -json` output this test needs.
type listedPackage struct {
	ImportPath   string
	Imports      []string
	TestImports  []string
	XTestImports []string
}

// under reports whether importPath is root or a package below it.
func under(importPath, root string) bool {
	return importPath == root || strings.HasPrefix(importPath, root+"/")
}

// TestImportsOfTheEngine guards the architecture: the storage engine is behind
// internal/gitbug, so that every other package talks about tasks; the engine
// stands on its own; and the git-bug module it was copied from stays out.
//
// The graph is resolved once per target platform rather than only for the one
// the tests happen to run on. Build constraints select files by GOOS, so a
// _windows.go file reaching for the engine would be invisible to a Linux run of
// this test, and tasker is meant to build on all three.
func TestImportsOfTheEngine(t *testing.T) {
	t.Parallel()

	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on PATH, cannot inspect the import graph")
	}

	for _, goos := range []string{"windows", "darwin", "linux"} {
		t.Run(goos, func(t *testing.T) {
			outside, engine := 0, 0
			for _, pkg := range listPackages(t, goos) {
				inEngine := under(pkg.ImportPath, enginePackage)
				mayUseEngine := inEngine || pkg.ImportPath == gitbugPackage || pkg.ImportPath == gitbugtestPackage
				if inEngine {
					engine++
				} else if !mayUseEngine {
					outside++
				}

				if pkg.ImportPath != gitbugtestPackage && slices.Contains(pkg.Imports, gitbugtestPackage) {
					t.Errorf("on %s, %s imports %s, a test-only package", goos, pkg.ImportPath, gitbugtestPackage)
				}
				for _, imported := range slices.Concat(pkg.Imports, pkg.TestImports, pkg.XTestImports) {
					switch {
					case under(imported, "github.com/git-bug/git-bug"):
						t.Errorf("on %s, %s imports %s; its code is in %s now", goos, pkg.ImportPath, imported, enginePackage)
					case !mayUseEngine && (under(imported, enginePackage) ||
						under(imported, "github.com/git-bug") || under(imported, "github.com/go-git")):
						t.Errorf("on %s, %s imports %s; only %s may", goos, pkg.ImportPath, imported, gitbugPackage)
					case inEngine && under(imported, "github.com/greendwin/tasker") && !under(imported, enginePackage):
						t.Errorf("on %s, %s imports %s; the engine imports no other tasker package", goos, pkg.ImportPath, imported)
					}
				}
			}
			if outside == 0 || engine == 0 {
				t.Fatalf("checked %d packages outside the engine and %d in it; the check would pass vacuously", outside, engine)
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
