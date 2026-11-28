package gitbug_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os/exec"
	"strings"
	"testing"
)

// gitbugPackage is the one package allowed to import git-bug.
const gitbugPackage = "github.com/greendwin/tasker/internal/gitbug"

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
func TestOnlyGitbugPackageImportsGitBug(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go is not on PATH, cannot inspect the import graph")
	}

	// The test binary runs in its own package directory; ./... from there
	// covers only internal/gitbug, so walk the whole module instead.
	cmd := exec.Command("go", "list", "-json", "github.com/greendwin/tasker/...")
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			t.Fatalf("go list: %v\n%s", err, exitErr.Stderr)
		}
		t.Fatalf("go list: %v", err)
	}

	packages, err := decodePackages(out)
	if err != nil {
		t.Fatalf("decoding go list output: %v", err)
	}
	if len(packages) == 0 {
		t.Fatal("go list reported no packages; the check would pass vacuously")
	}

	checked := 0
	for _, pkg := range packages {
		if pkg.ImportPath == gitbugPackage {
			continue
		}
		checked++
		for _, group := range [][]string{pkg.Imports, pkg.TestImports, pkg.XTestImports} {
			for _, imported := range group {
				if strings.HasPrefix(imported, "github.com/git-bug/") {
					t.Errorf("%s imports %s; only %s may import git-bug",
						pkg.ImportPath, imported, gitbugPackage)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no package outside internal/gitbug was checked; the check would pass vacuously")
	}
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
