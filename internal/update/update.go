// Package update finds out whether a newer tasker is released: one request to
// GitHub at most once a day, its answer kept for all repositories. It is the
// only package that talks HTTP. Every failure is silent: a hint is not worth
// an error.
package update

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

// Latest is the page of the latest release. It redirects to the page of the
// release's tag; GitHub leaves release candidates out.
const Latest = "https://github.com/greendwin/tasker/releases/latest"

const (
	// limit is how long a check may take.
	limit = 2 * time.Second
	// interval is the time between two attempts.
	interval = 24 * time.Hour
)

// Checker compares the running tasker with the latest release.
type Checker struct {
	// Current is the running version, with or without its "v".
	Current string
	// Dir is where git reads the setting tasker.updateCheck.
	Dir string
	// File keeps the last attempt, URL is asked for the latest release and
	// Now is the clock. Empty and nil mean the user's cache folder, Latest and
	// time.Now.
	File, URL string
	Now       func() time.Time
	// limit is for tests: how long Check may take, 0 being the constant.
	limit time.Duration
}

// record is the kept file: when the last attempt was made, and the latest
// version any attempt found, "" while none did.
type record struct {
	Attempted time.Time `json:"attempted"`
	Version   string    `json:"version"`
}

// Known is the newer version the last attempts found, without its "v", or ""
// when there is none or checks are off. It sends nothing.
func (c Checker) Known() string {
	return c.answer(context.Background(), false)
}

// Check asks for the latest release unless an attempt was made within the
// last day, then answers as Known does. It takes 2 seconds at most.
func (c Checker) Check(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(c.limit, limit))
	defer cancel()
	return c.answer(ctx, true)
}

func (c Checker) answer(ctx context.Context, ask bool) string {
	current := "v" + strings.TrimPrefix(c.Current, "v")
	if !released(current) || !c.enabled(ctx) {
		return ""
	}
	file := c.File
	if file == "" {
		dir, err := os.UserCacheDir()
		if err != nil {
			return ""
		}
		file = filepath.Join(dir, "tasker", "update.json")
	}
	r := read(file)
	if ask {
		r = c.refresh(ctx, file, r)
	}
	if !semver.IsValid(r.Version) || semver.Compare(r.Version, current) <= 0 {
		return ""
	}
	return strings.TrimPrefix(r.Version, "v")
}

// released reports whether v is a release or a release candidate, not a build
// of a checkout: that one has no version, a pseudo-version, or "+dirty".
func released(v string) bool {
	return semver.IsValid(v) && semver.Build(v) == "" && !module.IsPseudoVersion(v)
}

// enabled reads the setting as git reads any. A value that is not a boolean
// counts as false: whoever set it wanted something other than the default.
func (c Checker) enabled(ctx context.Context) bool {
	cmd := exec.CommandContext(ctx, "git", "config", "--type=bool", "--get", "tasker.updateCheck")
	cmd.Dir = c.Dir
	out, err := cmd.Output()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return true // not set
	}
	return err == nil && strings.TrimSpace(string(out)) == "true"
}

// refresh makes the day's attempt, if it is still due, and returns the record
// after it. The attempt is written down before the request, so that one that
// fails or is cut off counts too; where it cannot be, nothing is sent, or
// every sync would ask.
func (c Checker) refresh(ctx context.Context, file string, r record) record {
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	at := now()
	// An attempt in the future is a clock that was wrong.
	if since := at.Sub(r.Attempted); since >= 0 && since < interval {
		return r
	}
	if ctx.Err() != nil {
		return r // cut off before anything was sent: not an attempt
	}
	r.Attempted = at
	if write(file, r) != nil {
		return r
	}
	if v := c.latest(ctx); v != "" {
		r.Version = v
		_ = write(file, r)
	}
	return r
}

// latest is the tag the latest release's page redirects to, "" when it cannot
// be had.
func (c Checker) latest(ctx context.Context) string {
	address := c.URL
	if address == "" {
		address = Latest
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, address, nil)
	if err != nil {
		return ""
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	_ = resp.Body.Close()
	to, err := url.Parse(resp.Header.Get("Location"))
	if err != nil {
		return ""
	}
	dir, tag := path.Split(to.Path)
	if !strings.HasSuffix(dir, "/releases/tag/") || !semver.IsValid(tag) {
		return ""
	}
	return tag
}

// read is the record in file; an unreadable one counts as none.
func read(file string) record {
	var r record
	data, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(data, &r) != nil {
		return record{}
	}
	return r
}

// write replaces file whole, so that another tasker never reads half of it.
func write(file string, r record) error {
	data, err := json.Marshal(r)
	if err != nil {
		return err
	}
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "update-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(append(data, '\n'))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), file)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}
