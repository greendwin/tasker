// This file refuses an import of git-bug data in another format version than
// the one tasker reads: copied unread it would be unreadable on the board too,
// and a move would then delete the only good copy.
package gitbug

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
)

// The format versions tasker reads, git-bug 0.12's. They are frozen: the
// engine has the same numbers (TestFormatConstantsMatchTheEngine).
const (
	bugFormat      = 4
	identityFormat = 2
)

// ErrOtherFormat is an import that found git-bug data in another format
// version, and so changed nothing.
var ErrOtherFormat = errors.New("tasker: this git-bug data is in a format tasker cannot read, so nothing was imported or deleted")

// OtherFormat is a ticket or an identity in another format version.
type OtherFormat struct {
	// Ref is bugs/<id> or identities/<id>, after <remote>/ for one only
	// fetched.
	Ref string
	// Version is the one found, Reads the one tasker reads.
	Version, Reads uint64
}

// FormatError names what ErrOtherFormat found, sorted by Ref.
type FormatError struct{ Refs []OtherFormat }

func (e *FormatError) Error() string {
	var b strings.Builder
	b.WriteString(ErrOtherFormat.Error() + ":")
	older, newer := false, false
	for _, o := range e.Refs {
		fmt.Fprintf(&b, "\n  %s (format %d, tasker reads %d)", o.Ref, o.Version, o.Reads)
		older, newer = older || o.Version < o.Reads, newer || o.Version > o.Reads
	}
	if older {
		b.WriteString("\nFor an older format, back up the repository, run git-bug-migration in it\n" +
			"(https://github.com/git-bug/git-bug-migration), then tasker upgrade again.")
	}
	if newer {
		b.WriteString("\nFor a newer format, a newer tasker may read it: see tasker version.")
	}
	return b.String()
}

func (e *FormatError) Unwrap() error { return ErrOtherFormat }

// checkImportFormats returns a *FormatError when anything an import in mode
// would bring over or delete is in another format version. A move deletes every
// ref, so it checks them all. A copy checks the local tickets and identities and
// the identities only fetched, without those on the board already: it keeps the
// board's version of them.
func checkImportFormats(ctx context.Context, src repoObjects, mode ImportMode) error {
	refs, err := oldRefHashes(ctx, src.objects)
	if err != nil {
		return fmt.Errorf("tasker: listing the git-bug refs: %w", err)
	}
	heads, remotes := splitOldRefs(refs)
	imported := trackingIdentities(heads, remotes)
	if mode == ImportCopy {
		if err := dropOnBoard(ctx, src, heads, imported); err != nil {
			return err
		}
	}
	found, err := checkFormats(ctx, src, "", heads)
	if err != nil {
		return err
	}
	for _, remote := range sortedKeys(remotes) {
		fetched := remotes[remote]
		if mode == ImportCopy {
			identities := map[string]repository.Hash{}
			for id, head := range fetched["identities"] {
				if imported[id] == head {
					identities[id] = head
				}
			}
			fetched = oldHeads{"identities": identities}
		}
		more, err := checkFormats(ctx, src, remote, fetched)
		if err != nil {
			return err
		}
		found = append(found, more...)
	}
	if len(found) == 0 {
		return nil
	}
	slices.SortFunc(found, func(a, b OtherFormat) int { return cmp.Compare(a.Ref, b.Ref) })
	return &FormatError{Refs: found}
}

// dropOnBoard takes out of heads and identities what the board already has.
func dropOnBoard(ctx context.Context, src repoObjects, heads oldHeads, identities map[string]repository.Hash) error {
	_, root, err := openBoardRef(src.objects, src.gitDir, src.dir).tip(ctx)
	if err != nil {
		return err
	}
	drop := func(ns string, keys map[string]repository.Hash) error {
		for _, key := range sortedKeys(keys) {
			have, err := boardHead(ctx, src.objects, boardRefName, root, ns, key)
			if err != nil {
				return err
			}
			if have != "" {
				delete(keys, key)
			}
		}
		return nil
	}
	for _, ns := range oldNamespaces {
		if err := drop(ns, heads[ns]); err != nil {
			return err
		}
	}
	return drop("identities", identities)
}

// checkFormats lists which of heads have a commit in another format version
// anywhere in their history; name is the remote they were fetched from, "" for
// the local refs. A history that is signed or cannot be read is not listed: the
// import itself has an answer for those.
func checkFormats(ctx context.Context, src repoObjects, name string, heads oldHeads) ([]OtherFormat, error) {
	var found []OtherFormat
	for _, ns := range sortedKeys(heads) {
		reads := uint64(bugFormat)
		if ns == "identities" {
			reads = identityFormat
		}
		for _, key := range sortedKeys(heads[ns]) {
			commits, signed, err := walkOld(ctx, src.objects, src.gitDir, heads[ns][key], nil)
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			if err != nil || signed {
				continue
			}
			// Newest first: what the ticket is in now says the most.
			for _, c := range slices.Backward(commits) {
				version := formatOf(ctx, src.objects, ns, c)
				if version == 0 || version == reads {
					continue
				}
				ref := ns + "/" + key
				if name != "" {
					ref = name + "/" + ref
				}
				found = append(found, OtherFormat{Ref: ref, Version: version, Reads: reads})
				break
			}
		}
	}
	return found, nil
}

// formatOf is the format version commit c of a ticket or an identity names, 0
// when it names none that can be read: then it is damaged, not newer.
func formatOf(ctx context.Context, git *repository.GoGitRepo, ns string, c repository.Commit) uint64 {
	entries, err := git.ReadTree(ctx, c.TreeHash)
	if err != nil {
		return 0
	}
	for _, e := range entries {
		if ns == bugsNamespace {
			if number, ok := strings.CutPrefix(e.Name, "version-"); ok {
				version, err := strconv.ParseUint(number, 10, 64)
				if err != nil {
					return 0 // out of range, it is the largest number
				}
				return version
			}
			continue
		}
		if e.Name == "version" {
			return identityFormatOf(ctx, git, e.Hash)
		}
	}
	return 0
}

// identityFormatOf is the format version in an identity's version blob, 0 when
// it cannot be read.
func identityFormatOf(ctx context.Context, git *repository.GoGitRepo, blob repository.Hash) uint64 {
	r, err := git.ReadData(ctx, blob)
	if err != nil {
		return 0
	}
	defer func() { _ = r.Close() }()
	var data struct {
		Version uint64 `json:"version"`
	}
	if err := json.NewDecoder(r).Decode(&data); err != nil {
		return 0
	}
	return data.Version
}
