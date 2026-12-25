package task_test

import (
	"errors"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

func TestValidateLabel(t *testing.T) {
	for _, bad := range []string{"", "a b", "a\tb", "a,b", "a\x1b", "a\u202eb", "a\u200b", "a\u200db", "t:status:done"} {
		err := task.ValidateLabel(bad)
		if !errors.Is(err, task.ErrBadLabel) {
			t.Errorf("ValidateLabel(%q) = %v, want ErrBadLabel", bad, err)
		}
	}
	for _, ok := range []string{"Spec", "todo/ui", "a:b"} {
		if err := task.ValidateLabel(ok); err != nil {
			t.Errorf("ValidateLabel(%q) = %v, want nil", ok, err)
		}
	}
	if got, want := task.ValidateLabel("a b").Error(), `tasker: label "a b" contains whitespace`; got != want {
		t.Errorf("message = %q, want %q", got, want)
	}
}
