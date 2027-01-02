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
		{Path: "example.com/readme", Version: "v1.0.0", Dir: folder(t, map[string]string{"README.md": "x"})},
		{Path: "example.com/good", Version: "v1.0.0", Dir: folder(t, map[string]string{"LICENSE": "x"})},
		{Path: "example.com/notice", Version: "v1.0.0", Dir: folder(t, map[string]string{"NOTICE": "x", "PATENTS": "x"})},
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
		{Path: "example.com/a", Version: "v1.2.3", Dir: folder(t, map[string]string{"LICENSE": "text of a", "NOTICE": "notice of a"})},
		{Path: "example.com/b", Version: "v4.5.6", Dir: folder(t, map[string]string{"COPYING": "text of b\n"})},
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

// A package's own license file and the terms in a file's header are written,
// but only for what is linked, and the same header once.
func TestWriteAddsTheNoticesOfLinkedPackages(t *testing.T) {
	t.Parallel()
	const mit = "// Copyright %s\n//\n// Permission is hereby\n// granted, free of charge.\n\n//go:build linux\n\npackage sub\n"
	dir := folder(t, map[string]string{"LICENSE": "text of a", "root.go": "package a\n"})
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"LICENSE_list": "terms of list",
		"one.go":       strings.Replace(mit, "%s", "Ann", 1),
		"two.go":       strings.Replace(mit, "%s", "Ann", 1),
		"bsd.go":       "/*\nCopyright Bob\n\nRedistribution and use in source\n*/\npackage sub\n",
		"plain.go":     "// Copyright Carl, see LICENSE.\n\npackage sub\n\n// Redistribution and use of this func\nfunc F() {}\n",
		"unlinked.go":  strings.Replace(mit, "%s", "Dora", 1),
	} {
		if err := os.WriteFile(filepath.Join(sub, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files := []string{filepath.Join(dir, "root.go")}
	for _, name := range []string{"bsd.go", "one.go", "plain.go", "two.go"} {
		files = append(files, filepath.Join(sub, name))
	}
	var b bytes.Buffer
	if err := write(&b, "go", []module{{Path: "example.com/a", Version: "v1.0.0", Dir: dir, Files: files}}); err != nil {
		t.Fatal(err)
	}
	got := b.String()
	for _, want := range []string{"\nsub/LICENSE_list\n", "terms of list", "\nsub/one.go\n", "Copyright Ann", "granted, free of charge.", "\nsub/bsd.go\n", "Copyright Bob"} {
		if strings.Count(got, want) != 1 {
			t.Errorf("%q is there %d times, want once, in:\n%s", want, strings.Count(got, want), got)
		}
	}
	if n := strings.Count(got, "text of a"); n != 1 {
		t.Errorf("the module's license is there %d times", n)
	}
	for _, not := range []string{"Carl", "Dora", "go:build", "two.go"} {
		if strings.Contains(got, not) {
			t.Errorf("the output holds %q:\n%s", not, got)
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
		"\nsimplelru/LICENSE_list\n",
		"Matthew Endsley",
		"David Mzareulyan", // linked on Windows only
	} {
		if !strings.Contains(first.String(), want) {
			t.Errorf("the output does not hold %q", want)
		}
	}
}
