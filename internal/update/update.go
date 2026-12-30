// Package update finds out whether a newer tasker is released: one request to
// GitHub at most once an hour, its answer kept for all repositories. It is the
// only package that talks HTTP. Every failure is silent, a hint being not worth
// an error, except to Ask, which asks each time and says what came of it.
package update

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	interval = time.Hour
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
// version any attempt found, "" while none did. Error is why the last attempt
// found none, kept for whoever looks into a missing hint: nothing shows it.
type record struct {
	Attempted time.Time `json:"attempted"`
	Version   string    `json:"version"`
	Error     string    `json:"error,omitempty"`
}

// Known is the newer version the last attempts found, without its "v", or ""
// when there is none or checks are off. It sends nothing.
func (c Checker) Known() string {
	return c.answer(context.Background(), false)
}

// Check asks for the latest release unless an attempt was made within the
// last hour, then answers as Known does. It takes 2 seconds at most.
func (c Checker) Check(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(c.limit, limit))
	defer cancel()
	return c.answer(ctx, true)
}

// Status is what Ask found out about the running tasker.
type Status int

const (
	// UpToDate is the latest release, or a candidate for a later one.
	UpToDate Status = iota
	Outdated
	// Unknown is a check that failed.
	Unknown
	// Off is tasker.updateCheck set to false: nothing was asked.
	Off
	// Checkout is a build of a checkout, which no release compares to: nothing
	// was asked.
	Checkout
)

// Answer is what Ask found out. Latest is the latest release without its "v",
// "" unless Status is UpToDate or Outdated; Reason says why it is Unknown.
type Answer struct {
	Status Status
	Latest string
	Reason string
}

// Ask asks for the latest release now, whenever the last attempt was, and
// keeps what it found for Check and Known. The request takes 2 seconds at most.
func (c Checker) Ask(ctx context.Context) Answer {
	current := c.current()
	if !released(current) {
		return Answer{Status: Checkout}
	}
	if !c.enabled(ctx) {
		return Answer{Status: Off}
	}
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(c.limit, limit))
	defer cancel()
	at := c.now()
	v, err := c.latest(ctx)
	// Not being able to keep the answer is no reason to hold it back.
	if file, ferr := c.file(); ferr == nil {
		r := read(file)
		r.Attempted = at
		_ = write(file, r.with(v, err))
	}
	switch {
	case errors.Is(err, errNoRelease):
		return Answer{Status: Unknown, Reason: "github.com named no release"}
	case err != nil:
		return Answer{Status: Unknown, Reason: "could not reach github.com"}
	}
	a := Answer{Status: UpToDate, Latest: strings.TrimPrefix(v, "v")}
	if semver.Compare(v, current) > 0 {
		a.Status = Outdated
	}
	return a
}

// current is the running version with its "v".
func (c Checker) current() string { return "v" + strings.TrimPrefix(c.Current, "v") }

func (c Checker) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// file is where the last attempt is kept.
func (c Checker) file() (string, error) {
	if c.File != "" {
		return c.File, nil
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "tasker", "update.json"), nil
}

func (c Checker) answer(ctx context.Context, ask bool) string {
	current := c.current()
	if !released(current) || !c.enabled(ctx) {
		return ""
	}
	file, err := c.file()
	if err != nil {
		return ""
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

// refresh makes the hour's attempt, if it is still due, and returns the record
// after it. The attempt is written down before the request, so that one that
// fails or is cut off counts too; where it cannot be, nothing is sent, or
// every sync would ask.
func (c Checker) refresh(ctx context.Context, file string, r record) record {
	at := c.now()
	// An attempt in the future is a clock that was wrong.
	if since := at.Sub(r.Attempted); since >= 0 && since < interval {
		return r
	}
	if ctx.Err() != nil {
		return r // cut off before anything was sent: not an attempt
	}
	r.Attempted, r.Error = at, "unfinished"
	if write(file, r) != nil {
		return r
	}
	r = r.with(c.latest(ctx))
	_ = write(file, r)
	return r
}

// with is r after an attempt that ended in v or err: a failed one keeps the
// version found before.
func (r record) with(v string, err error) record {
	if err != nil {
		r.Error = err.Error()
	} else {
		r.Version, r.Error = v, ""
	}
	return r
}

// errNoRelease is an answer that does not redirect to a release.
var errNoRelease = errors.New("no release in the answer")

// latest is the tag the latest release's page redirects to.
func (c Checker) latest(ctx context.Context) (string, error) {
	address := c.URL
	if address == "" {
		address = Latest
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, address, nil)
	if err != nil {
		return "", err
	}
	// A connection of its own, closed after the one request: on the shared
	// transport, whoever closes its idle connections can break this request.
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DisableKeepAlives = true
	client := http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	_ = resp.Body.Close()
	location := resp.Header.Get("Location")
	to, err := url.Parse(location)
	if err != nil {
		return "", err
	}
	dir, tag := path.Split(to.Path)
	if !strings.HasSuffix(dir, "/releases/tag/") || !semver.IsValid(tag) {
		return "", fmt.Errorf("%w: %s, Location %q", errNoRelease, resp.Status, location)
	}
	return tag, nil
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
