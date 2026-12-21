package editor

import (
	"errors"
	"os"
	"os/exec"
	"reflect"
	"testing"

	"github.com/greendwin/tasker/internal/testrepo"
)

func TestSplit(t *testing.T) {
	tests := []struct {
		in   string
		want []string
		err  error
	}{
		{"vim", []string{"vim"}, nil},
		{"  code   --wait ", []string{"code", "--wait"}, nil},
		{`"C:\Program Files\Notepad++\notepad++.exe" -multiInst -nosession`,
			[]string{`C:\Program Files\Notepad++\notepad++.exe`, "-multiInst", "-nosession"}, nil},
		{`emacs -nw '+set ft=md'`, []string{"emacs", "-nw", "+set ft=md"}, nil},
		{`a"b c"d`, []string{"ab cd"}, nil},
		{"", nil, ErrEmptyCommand},
		{"   ", nil, ErrEmptyCommand},
		{`vim "x`, nil, ErrUnterminatedQuote},
	}
	for _, tt := range tests {
		got, err := Split(tt.in)
		if !errors.Is(err, tt.err) {
			t.Errorf("Split(%q) error = %v, want %v", tt.in, err, tt.err)
			continue
		}
		if !reflect.DeepEqual(got, tt.want) {
			t.Errorf("Split(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestClean(t *testing.T) {
	tests := []struct{ in, want string }{
		{"\uFEFFtitle\r\n\r\nbody\r\n\r\n", "title\n\nbody"},
		{"a\rb", "a\nb"},
		{"  keep leading\n\tand tabs \t\n", "  keep leading\n\tand tabs"},
	}
	for _, tt := range tests {
		if got := Clean(tt.in); got != tt.want {
			t.Errorf("Clean(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestCommandFollowsGitsOrder(t *testing.T) {
	dir := testrepo.New(t) // also keeps global and system git config out
	// git treats a set-but-empty GIT_EDITOR as "use nothing", so unset them.
	for _, k := range []string{"GIT_EDITOR", "VISUAL"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	t.Setenv("EDITOR", "ed-from-env")
	defer func(old func(string) (string, error)) { lookPath = old }(lookPath)
	lookPath = func(name string) (string, error) { return name, nil }

	got, err := Command(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"ed-from-env"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Command = %q, want %q", got, want)
	}

	cfg := exec.Command("git", "config", "core.editor", "my-ed --flag")
	cfg.Dir = dir
	if out, err := cfg.CombinedOutput(); err != nil {
		t.Fatalf("git config: %v\n%s", err, out)
	}
	got, err = Command(dir)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"my-ed", "--flag"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Command = %q, want %q", got, want)
	}
}

func TestFileRoundTrip(t *testing.T) {
	f, err := NewFile("hello\n")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Remove()

	b, err := os.ReadFile(f.Path())
	if err != nil || string(b) != "hello\n" {
		t.Fatalf("file = %q, %v", b, err)
	}
	if err := os.WriteFile(f.Path(), []byte("bye\r\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := f.Read(); err != nil || got != "bye" {
		t.Fatalf("Read = %q, %v", got, err)
	}
	if got, want := f.Cmd([]string{"ed", "-x"}).Args, []string{"ed", "-x", f.Path()}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Args = %q, want %q", got, want)
	}
	if err := f.Remove(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(f.Path()); !os.IsNotExist(err) {
		t.Fatalf("file still exists: %v", err)
	}
}

func TestDropBlankLines(t *testing.T) {
	for in, want := range map[string]string{
		"":                  "",
		"\n\n":              "",
		"  \n\t\n":          "",
		"body":              "body",
		"\n\nbody":          "body",
		"\n  \n    code\nx": "    code\nx",
		"a\n\nb":            "a\n\nb",
	} {
		if got := DropBlankLines(in); got != want {
			t.Errorf("DropBlankLines(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestParseTaskText(t *testing.T) {
	type want struct {
		title    string
		hasTitle bool
		desc     string
	}
	for in, w := range map[string]want{
		"# T\n\nBody":                {"T", true, "Body"},
		"#T\nBody":                   {"T", true, "Body"},
		"#   T  ":                    {"T", true, ""},
		"\n\n# T\n\n\n  indented":    {"T", true, "  indented"},
		"Body only":                  {"", false, "Body only"},
		"## Sub\nx":                  {"", false, "## Sub\nx"},
		"# \n\nBody":                 {"", true, "Body"},
		"\n\nBody after blank lines": {"", false, "Body after blank lines"},
	} {
		title, has, desc := ParseTaskText(in)
		if title != w.title || has != w.hasTitle || desc != w.desc {
			t.Errorf("ParseTaskText(%q) = %q, %v, %q; want %q, %v, %q", in, title, has, desc, w.title, w.hasTitle, w.desc)
		}
	}
}

func TestTaskTextRoundTrips(t *testing.T) {
	if got := TaskText("T", "a\nb"); got != "# T\n\na\nb" {
		t.Errorf("TaskText = %q", got)
	}
	title, has, desc := ParseTaskText(Clean(TaskText("T", "a\nb")))
	if title != "T" || !has || desc != "a\nb" {
		t.Errorf("round trip = %q, %v, %q", title, has, desc)
	}
}

// d1: only an unindented '#' first line is a title.
func TestAnIndentedHashLineIsNotATitle(t *testing.T) {
	in := "    #include <x>\nbody"
	if title, has, desc := ParseTaskText(in); has || title != "" || desc != in {
		t.Errorf("ParseTaskText(%q) = %q, %t, %q", in, title, has, desc)
	}
	for in, want := range map[string]string{"# T\n\nbody": "T", "#T\nbody": "T", "# T\r\n\r\nbody": "T"} {
		if title, has, _ := ParseTaskText(in); !has || title != want {
			t.Errorf("ParseTaskText(%q) = %q, %t; want %q", in, title, has, want)
		}
	}
}

// An editor git names but that cannot be found is refused with the name and
// how to set another, not exec's own error.
func TestCommandEditorNotFound(t *testing.T) {
	dir := testrepo.New(t)
	for _, k := range []string{"GIT_EDITOR", "VISUAL"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	t.Setenv("EDITOR", "no-such-editor-xyz --wait")

	_, err := Command(dir)
	want := `tasker: editor "no-such-editor-xyz" not found; set one with git config --global core.editor "<command>" or the EDITOR variable`
	if err == nil || err.Error() != want || !errors.Is(err, ErrEditorNotFound) {
		t.Fatalf("err = %v, want %q", err, want)
	}
}
