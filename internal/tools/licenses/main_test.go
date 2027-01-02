package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// folder is a new folder holding the given files, name to content.
func folder(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLicenseFiles(t *testing.T) {
	t.Parallel()
	files := map[string]string{}
	for _, name := range []string{"LICENSE", "LICENSE-GO", "LICENSE.md", "COPYING", "NOTICE", "PATENTS",
		"APACHE-LICENSE-2.0", "license_test.go", "README.md", "AUTHORS"} {
		files[name] = "x"
	}
	dir := folder(t, files)
	if err := os.Mkdir(filepath.Join(dir, "licenses"), 0o755); err != nil {
		t.Fatal(err)
	}
	got, err := licenseFiles(dir)
	want := []string{"APACHE-LICENSE-2.0", "COPYING", "LICENSE", "LICENSE-GO", "LICENSE.md", "NOTICE", "PATENTS"}
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("licenseFiles = %v, %v; want %v", got, err, want)
	}
}

func TestWriteNamesEveryModuleWithoutALicense(t *testing.T) {
	t.Parallel()
	mods := []module{
		{"example.com/readme", "v1.0.0", folder(t, map[string]string{"README.md": "x"})},
		{"example.com/good", "v1.0.0", folder(t, map[string]string{"LICENSE": "x"})},
		{"example.com/notice", "v1.0.0", folder(t, map[string]string{"NOTICE": "x", "PATENTS": "x"})},
	}
	err := write(&bytes.Buffer{}, "go", mods)
	if err == nil {
		t.Fatal("write accepted modules with no license")
	}
	for _, path := range []string{"example.com/readme", "example.com/notice"} {
		if !strings.Contains(err.Error(), path) {
			t.Errorf("the error does not name %s: %v", path, err)
		}
	}
	if strings.Contains(err.Error(), "example.com/good") {
		t.Errorf("the error names a module with a license: %v", err)
	}
}

func TestWriteSeparatesTexts(t *testing.T) {
	t.Parallel()
	mods := []module{
		{"example.com/a", "v1.2.3", folder(t, map[string]string{"LICENSE": "text of a", "NOTICE": "notice of a"})},
		{"example.com/b", "v4.5.6", folder(t, map[string]string{"COPYING": "text of b\n"})},
	}
	var b bytes.Buffer
	if err := write(&b, "text of go", mods); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(b.String(), "\n")
	for _, want := range []string{"text of go", "example.com/a v1.2.3", "text of a", "notice of a", "example.com/b v4.5.6", "text of b"} {
		if !slices.Contains(lines, want) {
			t.Errorf("no line %q in:\n%s", want, b.String())
		}
	}
}

func TestLinkedModulesCoversWindows(t *testing.T) {
	t.Parallel()
	const windowsOnly = "github.com/danieljoos/wincred"
	has := func(targets ...string) bool {
		mods, err := linkedModules(targets)
		if err != nil {
			t.Fatal(err)
		}
		return slices.ContainsFunc(mods, func(m module) bool { return m.Path == windowsOnly })
	}
	if has("linux/amd64") {
		t.Errorf("%s is linked on Linux: this test needs another module", windowsOnly)
	}
	if !has("linux/amd64", "windows/amd64") {
		t.Errorf("%s is missing from the Windows modules", windowsOnly)
	}
}

func TestOutputIsTheSameTwice(t *testing.T) {
	t.Parallel()
	var first, second bytes.Buffer
	for _, b := range []*bytes.Buffer{&first, &second} {
		if err := generate(b); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(first.Bytes(), second.Bytes()) {
		t.Error("two runs wrote different bytes")
	}
	for _, want := range []string{
		"\ngit-bug v0.12.0 (modified, in internal/gitbug/engine)\nLICENSE\n",
		"\ngit-bug v0.12.0 (modified, in internal/gitbug/engine)\nNOTICE\n",
		"Armon Dadgar",
		"Hashimoto",
		"\ngithub.com/git-bug/gitconfig v0.2.0\n",
	} {
		if !strings.Contains(first.String(), want) {
			t.Errorf("the output does not hold %q", want)
		}
	}
}
