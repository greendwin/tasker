package app

import (
	"testing"
	"time"
)

// SetFileNowForTest makes files age as if it were now at every later use,
// until the test ends. A test that calls it stays serial.
func SetFileNowForTest(t testing.TB, now time.Time) {
	t.Helper()
	old := fileNow
	fileNow = func() time.Time { return now }
	t.Cleanup(func() { fileNow = old })
}
