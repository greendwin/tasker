// This file hides the entities a newer tasker wrote: a head whose node has a
// tasker-node marker other than this build's version is not served to
// git-bug, and is listed by hidden instead.
package gitbug

import (
	"context"
	"slices"

	"github.com/greendwin/tasker/internal/gitbug/engine/repository"
)

// readMarkerHook, when set by a test, is called for each marker read.
var readMarkerHook func()

// isNewer reports whether the node at head carries a marker other than this
// build's version. A node without a marker is damaged, not newer, and so is a
// head that cannot be read; neither is hidden. The answer depends on the head
// alone, so it is cached by it; a failed read is not an answer and is tried
// again next time.
func (s *boardStorage) isNewer(ctx context.Context, head repository.Hash) bool {
	s.mu.Lock()
	newer, known := s.newer[head]
	s.mu.Unlock()
	if known {
		return newer
	}
	newer, ok := s.markerIsNewer(ctx, head)
	if !ok {
		return false
	}
	s.mu.Lock()
	if s.newer == nil {
		s.newer = map[repository.Hash]bool{}
	}
	s.newer[head] = newer
	s.mu.Unlock()
	return newer
}

// markerIsNewer reads head's marker; ok is false when the node or its marker
// could not be read.
func (s *boardStorage) markerIsNewer(ctx context.Context, head repository.Hash) (newer, ok bool) {
	entries, err := s.objects.ReadTree(ctx, head)
	if err != nil {
		return false, false
	}
	i := indexOf(entries, nodeMarker)
	if i < 0 || entries[i].ObjectType != repository.Blob {
		return false, true
	}
	if readMarkerHook != nil {
		readMarkerHook()
	}
	version, err := readBlob(ctx, s.objects, entries[i].Hash)
	if err != nil {
		return false, false
	}
	return string(version) != nodeVersion, true
}

// visible drops the newer heads of heads, remembering their keys as the
// hidden ones of namespace.
func (s *boardStorage) visible(ctx context.Context, namespace string, heads map[string]repository.Hash) map[string]repository.Hash {
	var hidden []string
	for key, head := range heads {
		if s.isNewer(ctx, head) {
			hidden = append(hidden, key)
			delete(heads, key)
		}
	}
	slices.Sort(hidden)
	s.mu.Lock()
	if s.hiddenKeys == nil {
		s.hiddenKeys = map[string][]string{}
	}
	s.hiddenKeys[namespace] = hidden
	s.mu.Unlock()
	return heads
}

// hidden is the ids the last listing of namespace hid, sorted.
func (s *boardStorage) hidden(namespace string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.hiddenKeys[namespace])
}
