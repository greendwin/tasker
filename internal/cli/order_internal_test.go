package cli

import (
	"errors"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

// ambiguityBoard holds two tasks whose ids share the prefix "ab" and the
// given categories; a real repository cannot pick task ids.
func ambiguityBoard(categories ...string) *task.Board {
	snaps := []task.Snapshot{
		{ID: "ab" + strings.Repeat("1", 62), Title: "One", Labels: []string{"t:ord:a"}},
		{ID: "ab" + strings.Repeat("2", 62), Title: "Two", Labels: []string{"t:ord:b"}},
	}
	for i, name := range categories {
		snaps = append(snaps, task.Snapshot{
			ID:     strings.Repeat(string(rune('c'+i)), 64),
			Title:  name,
			Labels: []string{"t:kind:category", "t:ord:" + string(rune('a'+i))},
		})
	}
	return task.NewBoard(snaps)
}

// A category order naming an ambiguous task prefix reports the ambiguity,
// not the refusal to mix tasks and categories.
func TestCheckCategoryRefsReportsTaskAmbiguity(t *testing.T) {
	t.Parallel()

	b := ambiguityBoard("Abacus", "Abbey", "ab")

	err := checkCategoryRefs(b, []string{"abacus", "ab"})
	if err == nil || errors.Is(err, errOrderMix) || !strings.Contains(err.Error(), "matches more than one task") {
		t.Errorf("err = %v, want the task ambiguity", err)
	}
}

// A task order naming a category prefix: one category is the mix refusal,
// an ambiguous one is reported as such rather than as an unknown task.
func TestResolveOrderTaskReportsCategoryAmbiguity(t *testing.T) {
	t.Parallel()

	if _, err := resolveOrderTask(ambiguityBoard("Abacus", "Abbey"), "abb"); !errors.Is(err, errOrderMix) {
		t.Errorf("abb: err = %v, want errOrderMix", err)
	}

	_, err := resolveOrderTask(ambiguityBoard("Abacus", "Abbey", "Abalone"), "aba")
	if err == nil || !strings.Contains(err.Error(), "matches more than one category") {
		t.Errorf("aba: err = %v, want the category ambiguity", err)
	}
}
