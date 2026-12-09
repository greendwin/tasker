// This file checks a converted board against the old storage it came from,
// reading both through git-bug, before an upgrade switches anything over.
package gitbug

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/git-bug/git-bug/entity"
	"github.com/git-bug/git-bug/repository"

	"github.com/greendwin/tasker/internal/task"
)

var ErrParity = errors.New("tasker: the converted board does not match the old storage")

// ParityError lists every difference found, each as "<ns> <id[:7]>: <field>".
type ParityError struct {
	Diffs []string
}

// shownDiffs is how many differences the ErrParity message lists.
const shownDiffs = 5

func (e *ParityError) Error() string {
	var b strings.Builder
	b.WriteString(ErrParity.Error() + ":")
	for _, d := range e.Diffs[:min(len(e.Diffs), shownDiffs)] {
		b.WriteString("\n  " + d)
	}
	if len(e.Diffs) > shownDiffs {
		fmt.Fprintf(&b, "\n  and %d more", len(e.Diffs)-shownDiffs)
	}
	return b.String()
}

func (e *ParityError) Unwrap() error { return ErrParity }

// trackingPair is one remote's old tracking refs and the tracking board tree
// converted from them, with the old commit → node map the conversion used.
type trackingPair struct {
	heads oldHeads
	root  repository.Hash
	nodes map[repository.Hash]repository.Hash
	// carried is the entities a resumed upgrade carried over from the
	// earlier tracking board, beside the converted heads.
	carried carriedHeads
}

// checkParity compares the old storage old with staged, the board converted
// from it, and returns a *ParityError listing every difference, nil when
// there is none. nodes is the conversion's old commit → node map, tracking
// each remote's tracking board. The remotes and their tracking refs are read
// afresh from old, not taken from tracking, so a remote the caller left out
// is a difference too.
//
// Every entity must be on both sides, with its board head at the node of its
// old ref's commit; that pins each history node by node. Read through
// git-bug, a task must be readable on both sides or neither, with the same
// newer verdict, and when readable have the same operations in the same
// order, the same task.Snapshot and the same create author; an identity the
// same name, email, login, avatar and last-modification lamports. Every
// remote with old tracking refs must have a tracking board, holding exactly
// those refs, each at its commit's node.
//
// carried (and each tracking pair's carried) is the entities a resumed upgrade
// carried over from the board an earlier run wrote, which passed that run's
// check: each must be on the board at its carried head, and is not compared
// with the old storage, which no longer holds it. A task the old storage
// cannot read but the board can is no difference when one of its authors is
// a carried identity.
func checkParity(ctx context.Context, old, staged *Repo, nodes map[repository.Hash]repository.Hash, carried carriedHeads, tracking map[string]trackingPair) error {
	var diffs []string
	diff := func(ns, key, field string) {
		diffs = append(diffs, fmt.Sprintf("%s %s: %s", ns, key[:min(len(key), 7)], field))
	}

	if staged.board == nil {
		return errors.New("tasker: the parity check needs the converted board, not the old storage")
	}
	_, root, err := staged.board.ref.tip(ctx)
	if err != nil {
		return err
	}
	oldBugs, err := readability(old)
	if err != nil {
		return err
	}
	stagedBugs, err := readability(staged)
	if err != nil {
		return err
	}
	for _, ns := range oldNamespaces {
		oldRefs, err := old.git.ListRefs(ctx, ns)
		if err != nil {
			return fmt.Errorf("tasker: listing the old %s: %w", ns, err)
		}
		both, err := checkHeads(ctx, staged, staged.board.ref.name(), root, ns, ns, oldRefs, nodes, carried[ns], diff)
		if err != nil {
			return err
		}
		for _, key := range both {
			var fields []string
			if ns == bugsNamespace {
				fields, err = bugDiffs(ctx, old, staged, key, oldBugs, stagedBugs, carried["identities"])
			} else {
				fields, err = identityDiffs(ctx, old, staged, key)
			}
			if err != nil {
				return err
			}
			for _, f := range fields {
				diff(ns, key, f)
			}
		}
	}

	remotes, err := oldTracking(ctx, old)
	if err != nil {
		return err
	}
	names := sortedKeys(remotes)
	for remote := range tracking {
		if _, ok := remotes[remote]; !ok {
			names = append(names, remote)
		}
	}
	slices.Sort(names)
	for _, remote := range names {
		heads, inOld := remotes[remote]
		pair, converted := tracking[remote]
		switch {
		case !converted:
			diffs = append(diffs, "remotes "+remote+": missing")
		case !inOld && len(pair.carried) == 0:
			diffs = append(diffs, "remotes "+remote+": extra")
		default:
			for _, ns := range oldNamespaces {
				label := "remotes/" + remote + "/" + ns
				if _, err := checkHeads(ctx, staged, "the tracking board of "+remote, pair.root, ns, label, heads[ns], pair.nodes, pair.carried[ns], diff); err != nil {
					return err
				}
			}
		}
	}

	if len(diffs) > 0 {
		return &ParityError{Diffs: diffs}
	}
	return nil
}

// checkHeads compares the old refs of ns with the heads of ns in the board
// tree root, each head being due at the node of its ref's commit, and each
// carried entity (key → head) at its carried head, reporting differences
// under label. both is the keys on both sides, sorted; carried keys are not
// in it.
func checkHeads(ctx context.Context, staged *Repo, ref string, root repository.Hash, ns, label string,
	oldRefs map[string]repository.Hash, nodes map[repository.Hash]repository.Hash, carried map[string]repository.Hash,
	diff func(ns, key, field string)) (both []string, err error) {
	heads, err := boardHeads(ctx, staged.board.objects, ref, root, ns)
	if err != nil {
		return nil, err
	}
	keys := sortedKeys(oldRefs)
	for key := range heads {
		if _, ok := oldRefs[key]; !ok {
			keys = append(keys, key)
		}
	}
	for key := range carried {
		_, inOld := oldRefs[key]
		if _, onBoard := heads[key]; !inOld && !onBoard {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	for _, key := range keys {
		commit, inOld := oldRefs[key]
		head, onBoard := heads[key]
		want, isCarried := carried[key]
		switch {
		case !onBoard:
			diff(label, key, "missing")
		case !inOld && isCarried:
			if head != want {
				diff(label, key, "head")
			}
		case !inOld:
			diff(label, key, "extra")
		default:
			if want, ok := nodes[commit]; !ok || head != want {
				diff(label, key, "head")
			}
			both = append(both, key)
		}
	}
	return both, nil
}

// oldTracking reads old's tracking refs, refs/remotes/<r>/<ns>/<key> for
// the old namespaces, as remote → its old heads.
func oldTracking(ctx context.Context, old *Repo) (map[string]oldHeads, error) {
	refs, err := old.git.ListRefs(ctx, "remotes")
	if err != nil {
		return nil, fmt.Errorf("tasker: listing the old tracking refs: %w", err)
	}
	remotes := map[string]oldHeads{}
	for name, commit := range refs {
		// Like oldRefs, <r> is one path segment.
		parts := strings.SplitN(name, "/", 3)
		if len(parts) != 3 || !slices.Contains(oldNamespaces, parts[1]) {
			continue
		}
		heads := remotes[parts[0]]
		if heads == nil {
			heads = oldHeads{}
			remotes[parts[0]] = heads
		}
		if heads[parts[1]] == nil {
			heads[parts[1]] = map[string]repository.Hash{}
		}
		heads[parts[1]][parts[2]] = commit
	}
	return remotes, nil
}

// readability maps each task id r lists to its unreadable entry, or nil when
// it is readable.
func readability(r *Repo) (map[string]*task.Unreadable, error) {
	snaps, unreadable, err := r.Snapshots()
	if err != nil {
		return nil, err
	}
	out := make(map[string]*task.Unreadable, len(snaps)+len(unreadable))
	for _, s := range snaps {
		out[s.ID] = nil
	}
	for i := range unreadable {
		out[unreadable[i].ID] = &unreadable[i]
	}
	return out, nil
}

// bugDiffs is the fields in which task key differs between old and staged.
func bugDiffs(ctx context.Context, old, staged *Repo, key string, oldBugs, stagedBugs map[string]*task.Unreadable, carriedIdentities map[string]repository.Hash) ([]string, error) {
	o, inOld := oldBugs[key]
	s, onBoard := stagedBugs[key]
	if inOld != onBoard {
		return []string{"readable"}, nil
	}
	if !inOld {
		// Listed on neither side: gone from both while reading. The head
		// check already compared what the refs hold.
		return nil, nil
	}
	if o != nil && s == nil && !o.Newer && len(carriedIdentities) > 0 {
		// The old storage may have lost an author of the task with the
		// identity refs an earlier run deleted; the board carries them.
		// Its history is pinned node by node by the head check.
		b, err := staged.cache.Bugs().Resolve(ctx, entity.Id(key))
		if err != nil {
			return nil, fmt.Errorf("tasker: reading converted task %s: %w", key, err)
		}
		for _, op := range b.Snapshot().Operations {
			if _, ok := carriedIdentities[op.Author().Id().String()]; ok {
				return nil, nil
			}
		}
	}
	if (o == nil) != (s == nil) {
		return []string{"readable"}, nil
	}
	if o != nil {
		if o.Newer != s.Newer {
			return []string{"newer"}, nil
		}
		return nil, nil
	}

	a, err := old.cache.Bugs().Resolve(ctx, entity.Id(key))
	if err != nil {
		return nil, fmt.Errorf("tasker: reading old task %s: %w", key, err)
	}
	b, err := staged.cache.Bugs().Resolve(ctx, entity.Id(key))
	if err != nil {
		return nil, fmt.Errorf("tasker: reading converted task %s: %w", key, err)
	}
	sa, sb := a.Snapshot(), b.Snapshot()
	var fields []string
	if !slices.Equal(opIDs(sa.Operations), opIDs(sb.Operations)) {
		fields = append(fields, "operations")
	}
	if !reflect.DeepEqual(toTaskSnapshot(sa), toTaskSnapshot(sb)) {
		fields = append(fields, "snapshot")
	}
	if sa.Author.Id() != sb.Author.Id() {
		fields = append(fields, "author")
	}
	return fields, nil
}

func opIDs[Op interface{ Id() entity.Id }](ops []Op) []entity.Id {
	ids := make([]entity.Id, len(ops))
	for i, op := range ops {
		ids[i] = op.Id()
	}
	return ids
}

// identityDiffs is the fields in which identity key differs between old and
// staged; an identity unreadable on both sides has none here, and is covered
// by the head check alone.
func identityDiffs(ctx context.Context, old, staged *Repo, key string) ([]string, error) {
	a, errA := old.cache.Identities().Resolve(ctx, entity.Id(key))
	b, errB := staged.cache.Identities().Resolve(ctx, entity.Id(key))
	if (errA == nil) != (errB == nil) {
		return []string{"readable"}, nil
	}
	if errA != nil {
		return nil, nil
	}
	var fields []string
	for _, f := range []struct {
		name string
		same bool
	}{
		{"name", a.Name() == b.Name()},
		{"email", a.Email() == b.Email()},
		{"login", a.Login() == b.Login()},
		{"avatar", a.AvatarUrl() == b.AvatarUrl()},
		{"lamport", maps.Equal(a.LastModificationLamports(), b.LastModificationLamports())},
	} {
		if !f.same {
			fields = append(fields, f.name)
		}
	}
	return fields, nil
}
