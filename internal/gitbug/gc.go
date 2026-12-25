// This file holds the garbage collection after a board write: every board
// commit leaves loose objects, and a squash leaves dangling ones, so after a
// command the board runs `git gc --auto` once git's own threshold is passed.
package gitbug

import (
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
)

// defaultGCAuto is git's gc.auto when the config does not set it.
const defaultGCAuto = 6700

// runGC runs git's own automatic garbage collection in gitDir, and waits for
// it. A Ctrl+C at the terminal does not reach it (see ownGroup). A variable so
// tests can replace it.
var runGC = func(gitDir string) error {
	cmd := exec.Command("git", "--git-dir="+gitDir, "gc", "--auto")
	ownGroup(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("git gc --auto: %w: %s", err, out)
	}
	return nil
}

// SetGCForTest replaces the garbage collection the board runs after a write,
// so a test can see when it runs or make it fail. It returns the function
// that restores the real one. Tests only.
func SetGCForTest(f func(gitDir string) error) (restore func()) {
	prev := runGC
	runGC = f
	return func() { runGC = prev }
}

// collect runs git gc --auto when the loose objects pass git's threshold: git
// counts the entries of objects/17 and compares them with gc.auto / 256
// rounded up. A gc.auto of 0 turns it off.
func (s *boardStorage) collect() error {
	gitDir := s.ref.gitDir
	limit, err := gcAuto(s.ref.configDir)
	if err != nil {
		return err
	}
	if limit <= 0 {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(gitDir, "objects", "17"))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	if len(entries) <= (limit+255)/256 {
		return nil
	}
	return runGC(gitDir)
}

// gcAuto reads gc.auto from the git config in effect in configDir; a value git
// would not read as a number (k, m and g suffixes included) counts as unset.
func gcAuto(configDir string) (int, error) {
	cfg, err := loadConfig(configDir)
	if err != nil {
		return 0, err
	}
	n, err := cfg.Int("gc.auto", defaultGCAuto)
	if err != nil {
		return defaultGCAuto, nil
	}
	// git reads gc.auto as an int too; a larger value is as good as off.
	return int(min(n, math.MaxInt32)), nil
}
