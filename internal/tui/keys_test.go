package tui

import "testing"

// rowContexts are every context the cursor can be in, marks or not.
func rowContexts() []keyCtx {
	var out []keyCtx
	for _, row := range []keyCtx{ctxTask, ctxHeader, ctxEmpty} {
		out = append(out, row, row|ctxMarked, row|ctxFilter, row|ctxFilter|ctxMarked)
	}
	return out
}

func TestEveryBindingIsReachable(t *testing.T) {
	t.Parallel()
	table := keyTable()
	m := &Model{}
	for i := range table {
		b := &table[i]
		for _, k := range b.keys {
			found := false
			for _, c := range rowContexts() {
				if c&b.when != 0 && m.bindingFor(k, c) == b {
					found = true
					break
				}
			}
			if !found {
				t.Errorf("binding %d (%q): key %q is shadowed in every context", i, b.show, k)
			}
		}
	}
}

func TestNoKeyBoundTwiceInOneContext(t *testing.T) {
	t.Parallel()
	table := keyTable()
	for i := range table {
		for j := i + 1; j < len(table); j++ {
			for _, ki := range table[i].keys {
				for _, kj := range table[j].keys {
					if ki != kj {
						continue
					}
					for _, c := range rowContexts() {
						if c&table[i].when != 0 && c&table[j].when != 0 {
							t.Errorf("key %q is bound by %q and %q in context %b", ki, table[i].show, table[j].show, c)
						}
					}
				}
			}
		}
	}
}
