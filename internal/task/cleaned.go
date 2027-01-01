package task

import (
	"strconv"
	"strings"
	"time"
)

// CleanedPrefix starts the label that says a file of the ticket was cleaned
// up: t:cleaned:<hash>:<added>:<when>. The file's record stays on the ticket.
const CleanedPrefix = "t:cleaned:"

// CleanedMark says that the ticket's record of the content Hash that was added
// at Added was cleaned up at When. It says nothing of a record added at any other
// time: another clone may have added one that whoever made the mark did not
// see, and its clock may be behind.
type CleanedMark struct {
	Hash        string
	Added, When time.Time
}

// Label is the mark as stored on the ticket.
func (m CleanedMark) Label() string {
	return CleanedPrefix + m.Hash + ":" + strconv.FormatInt(m.Added.Unix(), 10) + ":" + strconv.FormatInt(m.When.Unix(), 10)
}

// ParseCleaned reads a mark, and refuses all but what Label writes.
func ParseCleaned(label string) (CleanedMark, bool) {
	rest, ok := strings.CutPrefix(label, CleanedPrefix)
	if !ok {
		return CleanedMark{}, false
	}
	parts := strings.Split(rest, ":")
	if len(parts) != 3 || !isFileHash(parts[0]) {
		return CleanedMark{}, false
	}
	added, ok1 := parseTime(parts[1])
	when, ok2 := parseTime(parts[2])
	if !ok1 || !ok2 {
		return CleanedMark{}, false
	}
	m := CleanedMark{Hash: parts[0], Added: added, When: when}
	if m.Label() != label { // leading zeros
		return CleanedMark{}, false
	}
	return m, true
}

// Covers reports whether the mark says that f was cleaned up.
func (m CleanedMark) Covers(f File) bool { return m.Hash == f.Hash && m.Added.Equal(f.Added) }

// CleanedAt is when f, a file of the ticket, was cleaned up; ok is false when
// it was not. Of several marks that cover it the latest counts.
func (t *Task) CleanedAt(f File) (when time.Time, ok bool) {
	for _, m := range t.Cleaned {
		if m.Covers(f) && (!ok || m.When.After(when)) {
			when, ok = m.When, true
		}
	}
	return when, ok
}

// KeptFiles is the ticket's files that were not cleaned up. Their data need not
// be on this machine.
func (t *Task) KeptFiles() []File {
	var out []File
	for _, f := range t.Files {
		if _, ok := t.CleanedAt(f); !ok {
			out = append(out, f)
		}
	}
	return out
}

// Uncleaned is the ticket's records of the content hash that no mark covers.
func (t *Task) Uncleaned(hash string) []File {
	var out []File
	for _, f := range t.Files {
		if f.Hash != hash {
			continue
		}
		if _, ok := t.CleanedAt(f); !ok {
			out = append(out, f)
		}
	}
	return out
}

// NextAdded is the added time for a new record of hash: now, or just after the
// latest record and mark of that content on the ticket, so that no mark there
// covers the new record. After a hostile label it can be a time that ParseFile
// refuses.
func (t *Task) NextAdded(hash string, now time.Time) time.Time {
	next := now.Unix()
	for _, f := range t.Files {
		if f.Hash == hash {
			next = max(next, f.Added.Unix()+1)
		}
	}
	for _, m := range t.Cleaned {
		if m.Hash == hash {
			next = max(next, m.Added.Unix()+1)
		}
	}
	return time.Unix(next, 0)
}

// FileUses is what a board makes of the files it names, by hash. A file that
// it does not name, or names in a record this tasker cannot read, is in
// neither set.
type FileUses struct {
	// Wanted has a record that was not cleaned up, on any ticket, closed or not.
	Wanted map[string]bool
	// Cleaned has records, and all of them were cleaned up.
	Cleaned map[string]bool
	// Settled is false while a ticket cannot be read: it might name any file.
	// Nothing may be deleted then.
	Settled bool
	// On says where a wanted file is, for a message: "file 2 of k2/1a2b3c4".
	On map[string]string
}

// UsesOf reads the uses off the tickets of a board; unreadable is how many
// more it has.
func UsesOf(snaps []Snapshot, unreadable int) FileUses {
	uses := FileUses{Wanted: map[string]bool{}, Cleaned: map[string]bool{}, On: map[string]string{}, Settled: unreadable == 0}
	var broken []string // file records that do not parse
	for _, s := range snaps {
		m := ParseLabels(s.Labels)
		t := Task{Files: m.Files, Cleaned: m.Cleaned}
		for _, f := range t.Files {
			if _, ok := t.CleanedAt(f); ok {
				uses.Cleaned[f.Hash] = true
			} else {
				uses.Wanted[f.Hash] = true
				if uses.On[f.Hash] == "" {
					uses.On[f.Hash] = "file " + strconv.Itoa(f.Number) + " of " + aliasID(m.Alias, s.ID)
				}
			}
		}
		for _, l := range s.Labels {
			if _, ok := ParseFile(l); !ok && strings.HasPrefix(l, FilePrefix) {
				broken = append(broken, l)
			}
		}
	}
	for h := range uses.Cleaned {
		if uses.Wanted[h] {
			delete(uses.Cleaned, h)
		}
		for _, l := range broken {
			if strings.Contains(l, h) {
				delete(uses.Cleaned, h)
			}
		}
	}
	return uses
}

// aliasID names a task as alias/id, or by its id alone without an alias.
func aliasID(alias, id string) string {
	if alias == "" {
		return shortID(id)
	}
	return alias + "/" + shortID(id)
}
