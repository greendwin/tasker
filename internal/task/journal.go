package task

import (
	"fmt"
	"regexp"
	"strconv"
	"time"
)

// JournalCount is how many entries a journal gives when neither a count nor a
// since narrows it.
const JournalCount = 20

// JournalEntry is one command as the journal shows it: one board commit, or
// one imported write.
type JournalEntry struct {
	At     time.Time
	Author string
	// Subject is the commit's own subject, "" for an imported write.
	Subject string
	// Imported is how many tasks an import wrote; its Changes are left out.
	Imported int
	Changes  []TaskChange
}

// TaskChange is what an entry changed on one task or category, net: a field
// set and set back is no change.
type TaskChange struct {
	ID string
	// Created is whether the entry created it; Before is then zero.
	Created bool
	// Before and After differ in exactly the fields the entry changed.
	Before, After JournalState
	// LabelsAdded and LabelsRemoved are user labels, sorted.
	LabelsAdded, LabelsRemoved []string
	// FilesAdded and FilesRemoved are file records as stored, sorted; one
	// that ParseFile refuses is not among them.
	FilesAdded, FilesRemoved []string
	// FilesCleaned are the numbers of the files it marked as cleaned up, sorted.
	FilesCleaned []int
	Comments     int // comments added
}

// Empty reports whether nothing changed.
func (c TaskChange) Empty() bool {
	return !c.Created && c.Before == c.After && c.Comments == 0 &&
		len(c.LabelsAdded)+len(c.LabelsRemoved)+len(c.FilesAdded)+len(c.FilesRemoved)+len(c.FilesCleaned) == 0
}

// JournalState is the fields of a task, or of a category, at one moment.
type JournalState struct {
	Title, Description string
	Status             Status
	Alias              string
	ParentID           string
	Cat                string // the t:cat: value: a category id, or a legacy slug
	Ord                string
	Category           bool // this is a category, not a task
}

// JournalQuery selects journal entries. Its zero value selects all of them.
type JournalQuery struct {
	// IDs keeps the entries that touched one of these tasks; nil keeps all.
	IDs []string
	// Since leaves out what is older; the zero time keeps all.
	Since time.Time
	// Count caps the entries, the newest first; 0 is no cap.
	Count int
}

// NewJournalQuery is the query a front end's arguments ask for: refs as typed,
// since as ParseSince reads it or "", and count, nil when not given.
func NewJournalQuery(b *Board, refs []string, since string, count *int, now time.Time) (JournalQuery, error) {
	var q JournalQuery
	seen := map[string]bool{}
	add := func(id string) {
		if !seen[id] {
			seen[id] = true
			q.IDs = append(q.IDs, id)
		}
	}
	for _, ref := range refs {
		t, err := b.Lookup(ref)
		if err != nil {
			return q, RefError(ref, err)
		}
		add(t.ID)
		for _, d := range b.Descendants(t.ID) {
			add(d.ID)
		}
	}
	if since != "" {
		at, err := ParseSince(since, now)
		if err != nil {
			return q, err
		}
		q.Since = at
	}
	switch {
	case count != nil && *count < 1:
		return q, fmt.Errorf("tasker: the count must be at least 1, not %d", *count)
	case count != nil:
		q.Count = *count
	case since == "":
		q.Count = JournalCount
	}
	return q, nil
}

var agePattern = regexp.MustCompile(`^([0-9]{1,7})([mhdw])$`)

// ParseSince reads a date, 2026-12-20 for that day's midnight in now's zone,
// or an age before now: a whole number and m, h, d or w.
func ParseSince(s string, now time.Time) (time.Time, error) {
	if m := agePattern.FindStringSubmatch(s); m != nil {
		n, err := strconv.ParseInt(m[1], 10, 64)
		if err == nil {
			seconds := map[string]int64{"m": 60, "h": 3600, "d": 86400, "w": 7 * 86400}[m[2]]
			// Not Add: a Duration cannot hold the longest ages.
			return time.Unix(now.Unix()-n*seconds, 0).In(now.Location()), nil
		}
	}
	if at, err := time.ParseInLocation(time.DateOnly, s, now.Location()); err == nil {
		return at, nil
	}
	return time.Time{}, fmt.Errorf("tasker: invalid since %q: want a date like 2026-12-20, or an age like 30m, 12h, 3d or 2w", s)
}
