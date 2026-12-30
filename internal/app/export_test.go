package app

import (
	"testing"
	"time"
)

// SetImageNowForTest makes images age as if it were now at every later use,
// until the test ends. A test that calls it stays serial.
func SetImageNowForTest(t testing.TB, now time.Time) {
	t.Helper()
	old := imageNow
	imageNow = func() time.Time { return now }
	t.Cleanup(func() { imageNow = old })
}
