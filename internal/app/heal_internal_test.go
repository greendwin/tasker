package app

import (
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/task"
)

// n3: the heal commit body lists the repairs that were written. A task whose
// repairs write nothing, so their task stays out of the body.
func TestHealBodyListsOnlyWrittenRepairs(t *testing.T) {
	cancelled := &task.Task{Alias: "a1", ID: "a1000000000", Title: "Cancelled"}
	real := &task.Task{Alias: "b2", ID: "b2000000000", Title: "Real"}
	board := &task.Board{Tasks: map[string]*task.Task{cancelled.ID: cancelled, real.ID: real}}
	repairs := []task.Repair{
		{TaskID: cancelled.ID},
		{TaskID: real.ID, Add: []string{"y"}},
	}

	net := netRepairs(repairs)
	if len(net) != 1 || net[0].TaskID != real.ID {
		t.Fatalf("netRepairs = %+v, want only the repair of %s", net, real.ID)
	}
	body := healMessage(board, net)
	if !strings.Contains(body, "Real") || strings.Contains(body, "Cancelled") {
		t.Errorf("heal message = %q, want it to name only the written task", body)
	}
}
