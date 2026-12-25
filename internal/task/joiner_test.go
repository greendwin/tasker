package task_test

import (
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

func TestUnjoinedDropsOnlyJoinersBetweenNonASCII(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"":                                 "",
		"plain":                            "plain",
		"\U0001F469\u200d\U0001F4BB":       "\U0001F469\U0001F4BB",
		"\u2764\ufe0f\u200d\U0001F525":     "\u2764\ufe0f\U0001F525", // after a variation selector
		"\u0645\u06cc\u200c\u062e\u0648":   "\u0645\u06cc\u062e\u0648",
		"bug\u200d":                        "bug\u200d",
		"b\u200dug":                        "b\u200dug",
		"\u200d\U0001F4BB":                 "\u200d\U0001F4BB",
		"\U0001F469\u200d":                 "\U0001F469\u200d",
		"\U0001F469\u200dx":                "\U0001F469\u200dx",
		"\U0001F469\u200d\u200d\U0001F4BB": "\U0001F469\u200d\u200d\U0001F4BB",
		"\U0001F469\u200b\U0001F4BB":       "\U0001F469\u200b\U0001F4BB", // a zero-width space
	} {
		if got := task.Unjoined(in); got != want {
			t.Errorf("Unjoined(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidateLabelTakesAJoinedEmoji(t *testing.T) {
	t.Parallel()
	if err := task.ValidateLabel("\U0001F469\u200d\U0001F4BB"); err != nil {
		t.Errorf("joined emoji: %v", err)
	}
	if err := task.ValidateLabel("bug\u200d"); err == nil {
		t.Error("a label with a stray joiner is accepted")
	}
}
