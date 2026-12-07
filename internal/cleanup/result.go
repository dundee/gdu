package cleanup

import (
	"maps"
	"slices"
	"sync"

	"github.com/dundee/gdu/v6/pkg/analyze"
	"github.com/dundee/gdu/v6/pkg/fs"
)

// Match is the classification of one item.
type Match struct {
	Category   Category
	Confidence Confidence
	Hint       string
	// Inherited is set for items inside a matched directory: they are
	// candidates as part of it, not on their own.
	Inherited bool
}

// Amount is an amount of space in both metrics.
type Amount struct {
	Usage int64 `json:"usage"`
	Size  int64 `json:"size"`
}

// Totals is the space taken by each category.
type Totals map[Category]Amount

func (t Totals) add(other Totals) Totals {
	if len(other) == 0 {
		return t
	}
	if t == nil {
		t = make(Totals, len(other))
	}
	for c, a := range other {
		sum := t[c]
		sum.Usage += a.Usage
		sum.Size += a.Size
		t[c] = sum
	}
	return t
}

// TreeReadLock guards a tree shared with other goroutines, which the
// classifier reads holding RLock.
type TreeReadLock interface {
	RLock()
	RUnlock()
}

// unshared is the lock of a tree no one else uses.
type unshared struct{}

func (unshared) RLock()   {}
func (unshared) RUnlock() {}

// Result holds the classification of one tree. Items are keyed by identity, so
// a Result goes stale once the tree changes, except for removals reported via
// Forget. It is safe for concurrent use.
type Result struct {
	mu      sync.RWMutex
	c       *Classifier
	matches map[fs.Item]Match
	totals  map[fs.Item]Totals
	// splits holds the match of each split directory, which its children got
	// unless a rule matched them on their own.
	splits map[fs.Item]Match
}

// Match returns the classification of an item. Items inside a matched
// directory inherit its classification, with Inherited set, so they still
// show as candidates once the user opens the directory.
func (r *Result) Match(it fs.Item) (Match, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.matchLocked(it)
}

func (r *Result) matchLocked(it fs.Item) (Match, bool) {
	if m, ok := r.matches[it]; ok {
		return m, true
	}
	for p := it.GetParent(); p != nil; p = p.GetParent() {
		if m, ok := r.matches[p]; ok {
			m.Inherited = true
			return m, true
		}
	}
	return Match{}, false
}

// Totals returns the space taken by each category within the item, including
// the item itself when it is a match. It is empty for items with no
// candidates. The returned map must not be modified.
func (r *Result) Totals(it fs.Item) Totals {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.totalsLocked(it)
}

// Forget updates the result for it having been removed from the tree: its
// space is subtracted from every ancestor, which is far cheaper than
// classifying the whole tree again. When it was a project marker, a .gitignore
// or a .git directory, the classification of its siblings may depend on it, so
// they are classified again. Ancestors are found through GetParent, so the
// removed item must keep its parent link. The caller holds the tree's read
// lock, if it is shared.
func (r *Result) Forget(it fs.Item) {
	r.mu.Lock()
	defer r.mu.Unlock()

	removed := r.totalsLocked(it)
	// entries of its descendants are unreachable from now on and left in place
	delete(r.matches, it)
	delete(r.totals, it)
	delete(r.splits, it)
	parent := it.GetParent()
	r.addToAncestors(parent, removed, -1)
	if parent != nil && r.c.affectsSiblings(it.GetName()) {
		r.reclassifyChildren(parent)
	}
}

// addToAncestors adds sign times delta to the totals of from and everything
// above it.
func (r *Result) addToAncestors(from fs.Item, delta Totals, sign int64) {
	if len(delta) == 0 {
		return
	}
	for p := from; p != nil; p = p.GetParent() {
		// copy, since earlier callers of Totals may still hold the old map
		next := make(Totals, len(r.totals[p])+len(delta))
		maps.Copy(next, r.totals[p])
		for c, d := range delta {
			a := next[c]
			a.Usage += sign * d.Usage
			a.Size += sign * d.Size
			if a.Usage > 0 || a.Size > 0 {
				next[c] = a
			} else {
				delete(next, c)
			}
		}
		if len(next) == 0 {
			delete(r.totals, p)
		} else {
			r.totals[p] = next
		}
	}
}

// reclassifyChildren classifies everything below dir again and passes the
// change of its totals on to its ancestors.
func (r *Result) reclassifyChildren(dir fs.Item) {
	if _, ok := r.matchLocked(dir); ok {
		// nothing inside a unit is classified on its own
		return
	}
	old := r.totals[dir]
	for _, child := range entries(dir, unshared{}) {
		r.clear(child)
	}
	delete(r.totals, dir)

	// the caller holds the tree's read lock
	w := &walker{c: r.c, result: r, tree: unshared{}}
	// rebuild the .gitignore context the walk had when it reached dir
	var ancestors []fs.Item
	for p := dir.GetParent(); p != nil && !analyze.IsVirtualRootDir(p); p = p.GetParent() {
		ancestors = append(ancestors, p)
	}
	for _, a := range slices.Backward(ancestors) {
		w.enterDir(a.GetPath(), w.childNames(a))
	}
	var carried *Match
	if m, ok := r.splits[dir]; ok {
		carried = &m
	}
	totals := w.walkChildren(dir, dir.GetPath(), carried)

	r.addToAncestors(dir.GetParent(), old, -1)
	r.addToAncestors(dir.GetParent(), totals, 1)
}

// clear drops the entries of it and everything below it.
func (r *Result) clear(it fs.Item) {
	_, hasTotals := r.totals[it]
	_, split := r.splits[it]
	delete(r.matches, it)
	delete(r.totals, it)
	delete(r.splits, it)
	// only directories the walk went into have entries below them
	if !hasTotals && !split {
		return
	}
	for _, child := range entries(it, unshared{}) {
		r.clear(child)
	}
}

// entries returns the entries of dir, read holding lock.
func entries(dir fs.Item, lock TreeReadLock) fs.Files {
	lock.RLock()
	defer lock.RUnlock()
	return slices.Collect(dir.GetFiles(fs.SortByName, fs.SortAsc))
}

func (r *Result) totalsLocked(it fs.Item) Totals {
	if t, ok := r.totals[it]; ok {
		return t
	}
	// a directory holding candidates has an entry, so only matched items
	// (and their descendants) get here with a match
	if m, ok := r.matchLocked(it); ok {
		return Totals{m.Category: {Usage: it.GetUsage(), Size: it.GetSize()}}
	}
	return nil
}
