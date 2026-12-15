package gitbug

import "testing"

// SetDuringMoveForTest makes every board ref move call f while it is held,
// until the test ends.
func SetDuringMoveForTest(t testing.TB, f func()) {
	duringMove = f
	t.Cleanup(func() { duringMove = nil })
}

// SetBeforeSquashForTest makes End call f just before it writes the squash
// commit, until the test ends.
func SetBeforeSquashForTest(t testing.TB, f func()) {
	beforeSquash = f
	t.Cleanup(func() { beforeSquash = nil })
}

// SetImportStepForTest makes Import call f after each named step ("import",
// "backup"), stopping there on an error, until the test ends.
func SetImportStepForTest(t testing.TB, f func(step string) error) {
	prev := importStep
	importStep = f
	t.Cleanup(func() { importStep = prev })
}
