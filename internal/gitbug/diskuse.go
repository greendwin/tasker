// This file measures what the board and its files take on disk, for the
// cleanup report.
package gitbug

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strconv"
	"strings"
)

// DiskUse is what git takes on disk, compressed, which is what freeing a
// file gives back. An object stored as a delta counts as its delta.
type DiskUse struct {
	// History is every object the board reaches, its past included.
	History int64
	// Files is the size of each file held here, by hash. A file whose ref
	// points at an object git has lost is in Lost instead.
	Files map[string]int64
	Lost  []string
}

// DiskUse measures the board and the files held here. It reads no content,
// and never fetches: a partial clone's missing objects count as lost.
func (r *Repo) DiskUse() (DiskUse, error) {
	gitDir := r.board.ref.gitDir
	hashes, err := lenientFileRefs(gitDir)
	if err != nil {
		return DiskUse{}, err
	}
	use := DiskUse{Files: map[string]int64{}}
	found := map[string]bool{}
	err = objectSizes(gitDir, nil, func(w io.Writer) error {
		for _, h := range hashes {
			if _, err := io.WriteString(w, h+"\n"); err != nil {
				return err
			}
		}
		return nil
	}, func(hash, kind string, size int64) {
		found[hash] = true
		if kind == "blob" {
			use.Files[hash] = size
		}
	})
	if err != nil {
		return DiskUse{}, err
	}
	use.Lost = slices.DeleteFunc(hashes, func(h string) bool { return found[h] })

	code, _, _, err := gitExit(gitDir, "rev-parse", "--verify", "-q", boardRefName)
	if err != nil {
		return DiskUse{}, fmt.Errorf("tasker: %w", err)
	}
	if code != 0 {
		return use, nil // no board yet
	}
	err = objectSizes(gitDir, []string{"rev-list", "--objects", "--missing=allow-any", boardRefName}, nil,
		func(_, _ string, size int64) { use.History += size })
	return use, err
}

// lenientFileRefs is the hashes that file refs are named for, also those whose
// object is lost: with the variable at 0 git leaves them out, and asked for the
// type of the object it fails.
func lenientFileRefs(gitDir string) ([]string, error) {
	cmd := exec.Command("git", "--git-dir="+gitDir, "for-each-ref", "--format=%(objectname) %(refname)", fileRefPrefix)
	cmd.Env = append(gitEnv(), "GIT_REF_PARANOIA=1")
	ownGroup(cmd)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("tasker: git for-each-ref: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	var hashes []string
	for line := range strings.Lines(string(out)) {
		// As fileRefs: the ref points at the blob it is named for.
		f := strings.Fields(line)
		if len(f) == 2 && isFullHash(f[0]) && f[1] == fileRefPrefix+f[0] {
			hashes = append(hashes, f[0])
		}
	}
	return hashes, nil
}

// objectSizes asks git for the size on disk of objects and calls got for each
// it has. The objects are the lines feed writes, or when feed is nil the
// objects rev-list lists (revList is its command line): streamed, so that a
// long history is never held whole.
func objectSizes(gitDir string, revList []string, feed func(w io.Writer) error, got func(hash, kind string, size int64)) error {
	// The size of an object a partial clone lacks must not be fetched; a
	// user's replace refs must not change what is measured.
	env := append(gitEnv(), "GIT_NO_LAZY_FETCH=1", "GIT_NO_REPLACE_OBJECTS=1", "GIT_TERMINAL_PROMPT=0")
	check := exec.Command("git", "--git-dir="+gitDir, "cat-file", "--batch-check=%(objectname) %(objecttype) %(objectsize:disk)")
	check.Env = env
	ownGroup(check)
	in, err := check.StdinPipe()
	if err != nil {
		return fmt.Errorf("tasker: %w", err)
	}
	out, err := check.StdoutPipe()
	if err != nil {
		return fmt.Errorf("tasker: %w", err)
	}
	var checkErr bytes.Buffer
	check.Stderr = &checkErr

	var list *exec.Cmd
	var listOut io.ReadCloser
	var listErr bytes.Buffer
	if feed == nil {
		list = exec.Command("git", append([]string{"--git-dir=" + gitDir}, revList...)...)
		list.Env = env
		ownGroup(list)
		list.Stderr = &listErr
		if listOut, err = list.StdoutPipe(); err != nil {
			return fmt.Errorf("tasker: %w", err)
		}
	}
	if err := check.Start(); err != nil {
		return fmt.Errorf("tasker: git cat-file: %w", err)
	}
	if list != nil {
		if err := list.Start(); err != nil {
			_ = in.Close()
			_ = check.Wait()
			return fmt.Errorf("tasker: git %s: %w", revList[0], err)
		}
	}

	fed := make(chan error, 1)
	go func() {
		var err error
		if list != nil {
			err = feedObjects(in, listOut)
			_, _ = io.Copy(io.Discard, listOut) // so that rev-list can end after a failure
		} else {
			err = feed(in)
		}
		if cerr := in.Close(); err == nil {
			err = cerr
		}
		fed <- err
	}()

	var readErr error
	sc := bufio.NewScanner(out)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 3 && isFullHash(f[0]) {
			if size, err := strconv.ParseInt(f[2], 10, 64); err == nil {
				got(f[0], f[1], size)
				continue
			}
		}
		if !(len(f) == 2 && f[1] == "missing") && readErr == nil {
			readErr = fmt.Errorf("tasker: git cat-file said %q", sc.Text())
		}
	}
	if err := sc.Err(); err != nil && readErr == nil {
		readErr = fmt.Errorf("tasker: git cat-file: %w", err)
	}
	_, _ = io.Copy(io.Discard, out)
	feedErr := <-fed
	checkWait := check.Wait()
	var listWait error
	if list != nil {
		listWait = list.Wait()
	}
	switch {
	case listWait != nil:
		return fmt.Errorf("tasker: git %s: %w: %s", revList[0], listWait, strings.TrimSpace(listErr.String()))
	case checkWait != nil:
		return fmt.Errorf("tasker: git cat-file: %w: %s", checkWait, strings.TrimSpace(checkErr.String()))
	case readErr != nil:
		return readErr
	case feedErr != nil && !errors.Is(feedErr, io.ErrClosedPipe):
		return fmt.Errorf("tasker: %w", feedErr)
	}
	return nil
}

// feedObjects copies the object names of rev-list --objects lines, which may
// go on with a path, to w.
func feedObjects(w io.Writer, lines io.Reader) error {
	bw := bufio.NewWriter(w)
	br := bufio.NewReader(lines)
	for {
		line, err := br.ReadString('\n')
		if name, _, _ := strings.Cut(strings.TrimRight(line, "\r\n"), " "); name != "" {
			if _, werr := bw.WriteString(name + "\n"); werr != nil {
				return werr
			}
		}
		if err != nil {
			if err == io.EOF {
				return bw.Flush()
			}
			return err
		}
	}
}
