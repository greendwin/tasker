package task

import (
	"strconv"
	"strings"
	"time"
)

// CleanedPrefix starts the label that says a file of the ticket was cleaned
// up: t:cleaned:<hash>:<through>:<when>. The file's records stay on the ticket.
const CleanedPrefix = "t:cleaned:"

// CleanedMark says that the ticket's records of the content Hash that were
// added no later than Through were cleaned up at When. Through is the added
// time of the latest record the mark was made for, not the time of the
// cleanup: one that another clone added meanwhile must not be covered.
type CleanedMark struct {
	Hash          string
	Through, When time.Time
}

// Label is the mark as stored on the ticket.
func (m CleanedMark) Label() string {
	return CleanedPrefix + m.Hash + ":" + strconv.FormatInt(m.Through.Unix(), 10) + ":" + strconv.FormatInt(m.When.Unix(), 10)
}

// ParseCleaned reads a mark, and like ParseFile refuses all but what Label
// writes.
func ParseCleaned(label string) (CleanedMark, bool) {
	rest, ok := strings.CutPrefix(label, CleanedPrefix)
	if !ok {
		return CleanedMark{}, false
	}
	parts := strings.Split(rest, ":")
	if len(parts) != 3 || !isFileHash(parts[0]) {
		return CleanedMark{}, false
	}
	through, ok1 := parseTime(parts[1])
	when, ok2 := parseTime(parts[2])
	if !ok1 || !ok2 {
		return CleanedMark{}, false
	}
	return CleanedMark{Hash: parts[0], Through: through, When: when}, true
}

// Covers reports whether the mark says that f was cleaned up.
func (m CleanedMark) Covers(f File) bool { return m.Hash == f.Hash && !f.Added.After(m.Through) }

// CleanedAt is when f, a file of the ticket, was cleaned up; ok is false when
// it was not. Of several marks the one that covers the most counts.
func (t *Task) CleanedAt(f File) (when time.Time, ok bool) {
	var last CleanedMark
	for _, m := range t.Cleaned {
		if m.Covers(f) && (!ok || m.Through.After(last.Through) || m.Through.Equal(last.Through) && m.When.After(last.When)) {
			last, ok = m, true
		}
	}
	return last.When, ok
}

// NextAdded is the added time for a new record of hash: now, or just after the
// latest record and mark of that content on the ticket. So no mark made without
// seeing the new record covers it, whatever the clocks say. After a hostile
// label it can be a time that ParseFile refuses.
func (t *Task) NextAdded(hash string, now time.Time) time.Time {
	next := now.Unix()
	for _, f := range t.Files {
		if f.Hash == hash {
			next = max(next, f.Added.Unix()+1)
		}
	}
	for _, m := range t.Cleaned {
		if m.Hash == hash {
			next = max(next, m.Through.Unix()+1)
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
}

// UsesOf reads the uses off the tickets of a board; unreadable is how many
// more it has.
func UsesOf(snaps []Snapshot, unreadable int) FileUses {
	uses := FileUses{Wanted: map[string]bool{}, Cleaned: map[string]bool{}, Settled: unreadable == 0}
	var broken []string // file records that do not parse
	for _, s := range snaps {
		m := ParseLabels(s.Labels)
		t := Task{Files: m.Files, Cleaned: m.Cleaned}
		for _, f := range t.Files {
			if _, ok := t.CleanedAt(f); ok {
				uses.Cleaned[f.Hash] = true
			} else {
				uses.Wanted[f.Hash] = true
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
