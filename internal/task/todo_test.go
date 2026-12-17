package task

import (
	"slices"
	"testing"
)

func TestTodoScope(t *testing.T) {
	if got := TodoScope(""); got != "todo" {
		t.Errorf("TodoScope(\"\") = %q", got)
	}
	if got := TodoScope("ui"); got != "todo/ui" {
		t.Errorf("TodoScope(ui) = %q", got)
	}
}

func TestIsTodo(t *testing.T) {
	for l, want := range map[string]bool{"todo": true, "todo/ui": true, "todos": false, "x/todo": false, "": false} {
		if got := IsTodo(l); got != want {
			t.Errorf("IsTodo(%q) = %v, want %v", l, got, want)
		}
	}
}

func TestTodoLabels(t *testing.T) {
	tk := &Task{Labels: []string{"plan", "todo", "todo/a", "todos"}}
	if got := TodoLabels(tk); !slices.Equal(got, []string{"todo", "todo/a"}) {
		t.Errorf("TodoLabels = %v", got)
	}
	if got := TodoLabels(&Task{}); got != nil {
		t.Errorf("TodoLabels(empty) = %v", got)
	}
}
