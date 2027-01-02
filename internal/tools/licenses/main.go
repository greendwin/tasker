// Command licenses writes the license texts of everything linked into a
// released tasker binary into one file, which release archives carry. It fails
// when a module has no license file. Releases and CI run it:
//
//	go run ./internal/tools/licenses -o THIRD_PARTY_LICENSES
package main

import (
	"bytes"
	"cmp"
	"errors"
	"flag"
	"fmt"
	"go/parser"
	"go/token"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// mainPackage is the released binary.
const mainPackage = "github.com/greendwin/tasker/cmd/tasker"

// releasedTargets are the GOOS/GOARCH pairs .goreleaser.yaml builds.
var releasedTargets = []string{"linux/amd64", "linux/arm64", "windows/amd64", "windows/arm64"}

func main() {
	out := flag.String("o", "THIRD_PARTY_LICENSES", "the file to write")
	flag.Parse()
	var b bytes.Buffer
	err := generate(&b)
	if err == nil {
		err = os.WriteFile(*out, b.Bytes(), 0o644)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "licenses:", err)
		os.Exit(1)
	}
}

// generate writes the licenses of every released target.
func generate(w io.Writer) error {
	goroot, err := goOutput(nil, "env", "GOROOT")
	if err != nil {
		return err
	}
	goLicense, err := os.ReadFile(filepath.Join(strings.TrimSpace(goroot), "LICENSE"))
	if err != nil {
		return fmt.Errorf("Go's own license: %w", err)
	}
	mods, err := linkedModules(releasedTargets)
	if err != nil {
		return err
	}
	gomod, err := goOutput(nil, "env", "GOMOD")
	if err != nil {
		return err
	}
	root := filepath.Dir(strings.TrimSpace(gomod))
	// Not a module of its own: git-bug's code, copied into tasker's.
	engine := module{
		Path:    "git-bug",
		Version: "v0.12.0 (modified, in internal/gitbug/engine)",
		Dir:     filepath.Join(root, "internal", "gitbug", "engine"),
	}
	return write(w, string(goLicense), append([]module{engine}, mods...))
}

// module is a module linked into the binary, its source being in Dir. Files is
// the paths of its Go files that are linked, sorted.
type module struct {
	Path, Version, Dir string
	Files              []string
}

// linkedModules lists the modules linked into tasker on any of the GOOS/GOARCH
// targets, without tasker's own, sorted by path.
func linkedModules(targets []string) ([]module, error) {
	// A replaced module's source is its replacement's: .Dir is that folder.
	const format = "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}\t{{$.Dir}}" +
		"{{range $.GoFiles}}\t{{.}}{{end}}{{end}}{{end}}"
	byPath := map[string]module{}
	for _, target := range targets {
		goos, goarch, ok := strings.Cut(target, "/")
		if !ok {
			return nil, fmt.Errorf("target %q is not GOOS/GOARCH", target)
		}
		out, err := goOutput([]string{"GOOS=" + goos, "GOARCH=" + goarch, "CGO_ENABLED=0"},
			"list", "-deps", "-f", format, mainPackage)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", target, err)
		}
		for line := range strings.Lines(out) {
			fields := strings.Split(strings.TrimRight(line, "\r\n"), "\t")
			if len(fields) < 4 {
				continue // a package of the standard library or of tasker
			}
			m, ok := byPath[fields[0]]
			if !ok {
				m = module{Path: fields[0], Version: fields[1], Dir: fields[2]}
			}
			for _, name := range fields[4:] {
				m.Files = append(m.Files, filepath.Join(fields[3], name))
			}
			byPath[m.Path] = m
		}
	}
	if len(byPath) == 0 {
		return nil, errors.New("go list named no modules")
	}
	var mods []module
	for _, m := range byPath {
		slices.Sort(m.Files)
		m.Files = slices.Compact(m.Files)
		mods = append(mods, m)
	}
	slices.SortFunc(mods, func(a, b module) int { return cmp.Compare(a.Path, b.Path) })
	return mods, nil
}

// goOutput runs the go command with env added to this process's.
func goOutput(env []string, args ...string) (string, error) {
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), env...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("go %s: %w\n%s", args[0], err, stderr.String())
	}
	return string(out), nil
}

// licenseFiles names the files at dir's top level that hold license terms or
// notices, sorted.
func licenseFiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, e := range entries {
		upper := strings.ToUpper(e.Name())
		if e.IsDir() || strings.HasSuffix(upper, ".GO") {
			continue
		}
		// Anywhere in the name: go-diff has an APACHE-LICENSE-2.0 beside its LICENSE.
		if strings.Contains(upper, "LICENSE") || strings.Contains(upper, "LICENCE") ||
			hasAnyPrefix(upper, "COPYING", "NOTICE", "PATENTS") {
			names = append(names, e.Name())
		}
	}
	return names, nil
}

// notice is license terms found in file, a path below the module's folder with
// forward slashes.
type notice struct{ file, text string }

// packageNotices returns the terms that m's linked packages carry apart from
// the files at its top level: license files in their folders, and headers of
// their Go files, each text once.
func packageNotices(m module) ([]notice, error) {
	var out []notice
	seen := map[string]bool{}
	add := func(path, text string) error {
		rel, err := filepath.Rel(m.Dir, path)
		if err != nil {
			return err
		}
		if text != "" && !seen[text] {
			seen[text] = true
			out = append(out, notice{filepath.ToSlash(rel), text})
		}
		return nil
	}
	last := filepath.Clean(m.Dir)
	for _, file := range m.Files {
		if dir := filepath.Dir(file); dir != last && dir != filepath.Clean(m.Dir) {
			last = dir
			names, err := licenseFiles(dir)
			if err != nil {
				return nil, err
			}
			for _, name := range names {
				path := filepath.Join(dir, name)
				text, err := os.ReadFile(path)
				if err != nil {
					return nil, err
				}
				if err := add(path, string(text)); err != nil {
					return nil, err
				}
			}
		}
		text, err := headerTerms(file)
		if err != nil {
			return nil, err
		}
		if err := add(file, text); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// headerTerms returns the comments above the package clause of a Go file that
// hold license terms; one that only refers to a license file holds none.
func headerTerms(file string) (string, error) {
	f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.PackageClauseOnly|parser.ParseComments)
	if err != nil {
		return "", err
	}
	var parts []string
	for _, c := range f.Comments {
		text := c.Text()
		flat := strings.ToLower(strings.Join(strings.Fields(text), " "))
		if c.Pos() < f.Package && (strings.Contains(flat, "redistribution and use") ||
			strings.Contains(flat, "permission is hereby granted") ||
			strings.Contains(flat, "permission to use, copy, modify")) {
			parts = append(parts, text)
		}
	}
	return strings.Join(parts, "\n"), nil
}

func hasAnyPrefix(s string, prefixes ...string) bool {
	return slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(s, p) })
}

// write writes Go's license and those of mods, with what their linked packages
// carry themselves. Its error names every module
// that has no license file; a NOTICE or PATENTS alone grants nothing.
func write(w io.Writer, goLicense string, mods []module) error {
	var b strings.Builder
	b.WriteString("The licenses of the third-party code in the tasker binary.\n")
	section(&b, "Go standard library and runtime", "LICENSE", goLicense)
	var missing []string
	for _, m := range mods {
		names, err := licenseFiles(m.Dir)
		if err != nil {
			return fmt.Errorf("%s: %w", m.Path, err)
		}
		if !slices.ContainsFunc(names, func(name string) bool {
			return !hasAnyPrefix(strings.ToUpper(name), "NOTICE", "PATENTS")
		}) {
			missing = append(missing, m.Path+" "+m.Version)
			continue
		}
		for _, name := range names {
			text, err := os.ReadFile(filepath.Join(m.Dir, name))
			if err != nil {
				return fmt.Errorf("%s: %w", m.Path, err)
			}
			section(&b, m.Path+" "+m.Version, name, string(text))
		}
		notices, err := packageNotices(m)
		if err != nil {
			return fmt.Errorf("%s: %w", m.Path, err)
		}
		for _, n := range notices {
			section(&b, m.Path+" "+m.Version, n.file, n.text)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("no license file in:\n  %s", strings.Join(missing, "\n  "))
	}
	_, err := io.WriteString(w, b.String())
	return err
}

// section adds one file's text under a heading that starts on its own line.
func section(b *strings.Builder, what, file, text string) {
	rule := strings.Repeat("=", 80)
	fmt.Fprintf(b, "\n%s\n%s\n%s\n%s\n\n%s", rule, what, file, rule, text)
	if !strings.HasSuffix(text, "\n") {
		b.WriteString("\n")
	}
}
