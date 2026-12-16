package task

import (
	"errors"
	"fmt"
	"math/rand"
	"regexp"
	"sort"
)

// ErrAliasSpaceExhausted reports that every alias in the space is held by an
// open task, so there is none left to give out and none to reclaim. It takes
// 7020 open tasks to reach, which is why a task without an alias is addressed
// by its id prefix rather than refused.
var ErrAliasSpaceExhausted = errors.New("tasker: every alias is in use")

// AliasSpace2 is the exclusive end of the two-character alias space: 26
// letters times 10 digits.
const AliasSpace2 = 26 * 10

// AliasSpace3 is the exclusive end of the three-character alias space,
// which begins where AliasSpace2 ends: 26*26 letter pairs times 10 digits,
// plus AliasSpace2.
const AliasSpace3 = AliasSpace2 + 26*26*10

var aliasPattern = regexp.MustCompile(`^[a-z]{1,2}[0-9]$`)

// IsAlias reports whether s has the shape of an alias: one or two
// lowercase letters followed by a single digit.
func IsAlias(s string) bool {
	return aliasPattern.MatchString(s)
}

// AliasSeq returns the i-th alias in tasker's allocation sequence: the 260
// two-character aliases a1..a9, a0, b1..b9, b0, ..., z1..z9, z0, followed
// by the 6760 three-character aliases aa1..aa9, aa0, ab1, ..., zz0.
// Digits run 1-9 then 0, so a0 sorts after a9 within a letter instead of
// before a1. AliasSeq panics if i is outside [0, AliasSpace3).
func AliasSeq(i int) string {
	if i < 0 || i >= AliasSpace3 {
		panic(fmt.Sprintf("task: AliasSeq(%d) out of range [0, %d)", i, AliasSpace3))
	}
	if i < AliasSpace2 {
		letter := byte('a' + i/10)
		digit := (i%10 + 1) % 10
		return fmt.Sprintf("%c%d", letter, digit)
	}
	j := i - AliasSpace2
	pair := j / 10
	digit := (j%10 + 1) % 10
	first := byte('a' + pair/26)
	second := byte('a' + pair%26)
	return fmt.Sprintf("%c%c%d", first, second, digit)
}

// AllocateAlias picks an unused alias for a new task. It first tries the
// two-character space, chosen uniformly at random among the free slots.
// If every two-character alias is already held, it reclaims the one held
// by the closed task with the oldest CreatedAt (ties broken by id) and
// returns that task as reclaimedFrom, so the caller can strip its
// t:alias: label; the alias returned is the one that task held. Only when
// no closed task holds a two-character alias does allocation move into
// the three-character space, again chosen uniformly at random among its
// free slots. With every slot in that space held by an open task too, there
// is nothing left to give out and the result is ErrAliasSpaceExhausted. r is
// supplied by the caller so allocation is deterministic under test.
func (b *Board) AllocateAlias(r *rand.Rand) (alias string, reclaimedFrom *Task, err error) {
	taken := make(map[string]bool, len(b.Tasks))
	for _, t := range b.Tasks {
		if t.Alias != "" {
			taken[t.Alias] = true
		}
	}

	var free2 []int
	for i := 0; i < AliasSpace2; i++ {
		if a := AliasSeq(i); !taken[a] {
			free2 = append(free2, i)
		}
	}
	if len(free2) > 0 {
		return AliasSeq(free2[r.Intn(len(free2))]), nil, nil
	}

	var oldest *Task
	for _, t := range b.Tasks {
		if len(t.Alias) != 2 || !t.Status.Closed() {
			continue
		}
		if oldest == nil ||
			t.CreatedAt.Before(oldest.CreatedAt) ||
			(t.CreatedAt.Equal(oldest.CreatedAt) && t.ID < oldest.ID) {
			oldest = t
		}
	}
	if oldest != nil {
		return oldest.Alias, oldest, nil
	}

	var free3 []int
	for i := AliasSpace2; i < AliasSpace3; i++ {
		if a := AliasSeq(i); !taken[a] {
			free3 = append(free3, i)
		}
	}
	if len(free3) == 0 {
		return "", nil, ErrAliasSpaceExhausted
	}
	return AliasSeq(free3[r.Intn(len(free3))]), nil, nil
}

// assignMissingAliases gives every open, readable task that has no alias the
// first free one in AliasSeq order, oldest first (CreatedAt, then id), and
// records a repair for each. A closed task never gets one, and no alias a
// closed task still holds is reclaimed. Run after resolveAliasDuplicates, so
// a duplicate's loser is a candidate like any other.
func assignMissingAliases(b *Board, ids []string) {
	var missing []*Task
	taken := make(map[string]bool, len(ids))
	for _, id := range ids {
		t := b.Tasks[id]
		if t.Alias != "" {
			taken[t.Alias] = true
		} else if !t.Status.Closed() && t.Unreadable == nil {
			missing = append(missing, t)
		}
	}
	sort.SliceStable(missing, func(i, j int) bool {
		if !missing[i].CreatedAt.Equal(missing[j].CreatedAt) {
			return missing[i].CreatedAt.Before(missing[j].CreatedAt)
		}
		return missing[i].ID < missing[j].ID
	})
	for _, t := range missing {
		alias := b.firstFreeAlias(taken)
		if alias == "" {
			return
		}
		taken[alias] = true
		t.Alias = alias
		b.Repairs = append(b.Repairs, Repair{
			TaskID:  t.ID,
			Add:     []string{AliasPrefix + alias},
			Message: fmt.Sprintf("task %s: had no alias, given %s", t.ID, alias),
		})
	}
}

// firstFreeAlias is the first alias in AliasSeq order not in taken, or ""
// when all AliasSpace3 are taken.
func (b *Board) firstFreeAlias(taken map[string]bool) string {
	for i := 0; i < AliasSpace3; i++ {
		if a := AliasSeq(i); !taken[a] {
			return a
		}
	}
	return ""
}
