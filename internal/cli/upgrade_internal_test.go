package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/greendwin/tasker/internal/gitbug"
)

func TestPrintUpgradeNamesOutdatedWithNothingToUpgrade(t *testing.T) {
	var out bytes.Buffer
	e := &env{stdout: &out, stderr: &bytes.Buffer{}, colorMode: "never"}
	ref := "refs/bugs/" + strings.Repeat("d", 40)
	printUpgrade(e, gitbug.UpgradeResult{State: gitbug.NothingToUpgrade, Outdated: []string{ref}})
	want := "Nothing to upgrade.\nLeft as they are (git-bug's outdated id format): " + ref + "\n"
	if out.String() != want {
		t.Errorf("output %q, want %q", out.String(), want)
	}
}
