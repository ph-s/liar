package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ph-s/liar/internal/jsonkind"
)

// ErrConflict is the error Commit returns when the store has changed since the
// snapshot that the caller evaluated against.
var ErrConflict = errors.New("store: the data changed since this request read it")

// Writes holds the changes that one response asks for, as collection → key →
// record. A nil record deletes the key. Every other record is a decoded JSON
// value and is never null.
type Writes map[string]map[string]any

func (w Writes) empty() bool {
	for _, keys := range w {
		if len(keys) > 0 {
			return false
		}
	}
	return true
}

// Snapshot is the store's contents at one version. It is immutable. A Commit
// publishes a new Snapshot and leaves every earlier one exactly as it was. An
// evaluation that holds a Snapshot therefore reads consistent data, however
// long it runs.
type Snapshot struct {
	version uint64
	colls   map[string]*collection
	names   []string // sorted; computed once because every request asks for it
	err     error
}

// collection holds one collection's records. It is immutable once built. A read
// derives the rows in key order and the next free id from the records. These
// are computed on first use and kept with the records. The cost is paid once
// per version of the collection and is shared by every snapshot that shares
// it.
type collection struct {
	recs map[string]any
	// minted is one more than the largest integer key written to the
	// collection since it was seeded, counting deletes. This way a deleted
	// top key is never minted again. It is kept beside the records, not among
	// them. A reset or a reseed starts it over.
	minted float64

	once   sync.Once
	order  []string // keys, sorted as numbers if every key is an integer, else as strings
	nextID float64  // one more than the largest integer key present or ever written; 1 if there is none
}

func (c *collection) derive() {
	c.once.Do(func() {
		c.order = make([]string, 0, len(c.recs))
		allInts := true
		c.nextID = math.Max(1, c.minted)
		for k := range c.recs {
			c.order = append(c.order, k)
			n, ok := integerKey(k)
			if !ok {
				allInts = false
				continue
			}
			c.nextID = math.Max(c.nextID, n+1)
		}
		sort.Strings(c.order) // the order that an object's own fields have
		if allInts {
			// The stable sort keeps the string order between equal numbers, so "01"
			// and "1" always keep the same places.
			sort.SliceStable(c.order, func(i, j int) bool {
				a, _ := integerKey(c.order[i])
				b, _ := integerKey(c.order[j])
				return a < b
			})
		}
	})
}

// integerKey parses a key the way liar/store.libsonnet does. A key is an integer
// if it is an optional minus sign followed by one or more decimal digits, and
// nothing else. It returns the number and whether the key is an integer.
func integerKey(k string) (float64, bool) {
	digits := strings.TrimPrefix(k, "-")
	if digits == "" {
		return 0, false
	}
	for i := range len(digits) {
		if digits[i] < '0' || digits[i] > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseFloat(k, 64)
	if err != nil || math.IsInf(n, 0) {
		return 0, false
	}
	return n, true
}

func newSnapshot(version uint64, colls map[string]*collection, err error) *Snapshot {
	names := make([]string, 0, len(colls))
	for name := range colls {
		names = append(names, name)
	}
	sort.Strings(names)
	return &Snapshot{version: version, colls: colls, names: names, err: err}
}

// Names returns the names of the collections, sorted.
func (s *Snapshot) Names() []string { return s.names }

// Collection returns one collection's records by key. Every other reader of
// this snapshot shares the map, so the caller must not modify it.
func (s *Snapshot) Collection(name string) (map[string]any, bool) {
	c, ok := s.colls[name]
	if !ok {
		return nil, false
	}
	return c.recs, true
}

// Get returns one record from a collection. It lets a route read a single
// record without converting the whole collection to Jsonnet values, which is
// most of the cost of a read. ok is false if the collection or the key does
// not exist.
func (s *Snapshot) Get(name, key string) (rec any, ok bool) {
	c, found := s.colls[name]
	if !found {
		return nil, false
	}
	rec, ok = c.recs[key]
	return rec, ok
}

// Rows returns the collection's records in key order. The order is numeric if
// every key is an integer, because an object's own order puts "10" before "2".
// Otherwise the order is by key. ok is false if the collection does not exist.
func (s *Snapshot) Rows(name string) ([]any, bool) {
	c, ok := s.colls[name]
	if !ok {
		return nil, false
	}
	c.derive()
	rows := make([]any, len(c.order))
	for i, k := range c.order {
		rows[i] = c.recs[k]
	}
	return rows, true
}

// NextID returns one more than the largest integer key that the collection
// holds or has held since it was seeded. It returns 1 if there is none. A key
// that a delete freed is never handed out again. ok is false if the collection
// does not exist.
func (s *Snapshot) NextID(name string) (float64, bool) {
	c, ok := s.colls[name]
	if !ok {
		return 0, false
	}
	c.derive()
	return c.nextID, true
}

// Err returns the reason the initial store could not be evaluated, or nil. While
// it is set, a route that reads the store gets this error instead of data.
func (s *Snapshot) Err() error { return s.err }

// Store is the shared dictionary. Create one with New.
type Store struct {
	cur atomic.Pointer[Snapshot]

	// mu serializes every change to cur. A version check and the publish that
	// follows it are therefore one step.
	mu      sync.Mutex
	initial []byte // the manifested initial store that cur was last seeded from; nil before the first Seed
}

// New returns an empty store at version zero.
func New() *Store {
	s := &Store{}
	s.cur.Store(newSnapshot(0, map[string]*collection{}, nil))
	return s
}

// Current returns the snapshot that a request should evaluate against.
func (s *Store) Current() *Snapshot { return s.cur.Load() }

// Commit applies w if the store is still at base's version, and returns
// ErrConflict if it is not. It returns another error if w names a collection
// that is not declared. Commit checks every write before it applies any, so a
// refused Commit changes nothing.
func (s *Store) Commit(base *Snapshot, w Writes) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.commitLocked(base, w)
}

// Exclusive runs fn while it holds off every other change, and applies the
// Writes that fn returns to the snapshot that fn was given. It is the way out
// for a request that keeps losing optimistic commits, because nothing can
// change between fn's read and its write. Reads are never held off.
//
// fn must not call Commit or Exclusive, and must not wait for anything that
// does.
func (s *Store) Exclusive(fn func(cur *Snapshot) (Writes, error)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.cur.Load()
	w, err := fn(cur)
	if err != nil {
		return err
	}
	return s.commitLocked(cur, w)
}

func (s *Store) commitLocked(base *Snapshot, w Writes) error {
	cur := s.cur.Load()
	// This check comes before the version check. A write to a collection that
	// is not declared is the route's mistake whatever else is going on, and
	// retrying cannot fix it.
	for name := range w {
		if _, ok := cur.colls[name]; !ok {
			return fmt.Errorf("store: collection %q is not in the initial store (declared: %s); declare it in the liar file's hidden `store::` field", name, declared(cur.names))
		}
	}
	if cur.version != base.version {
		return ErrConflict
	}
	if w.empty() {
		return nil // nothing to publish, so no version to increase and no reader to conflict with
	}
	colls := make(map[string]*collection, len(cur.colls))
	maps.Copy(colls, cur.colls)
	// Only the touched collections are copied. The untouched ones are shared
	// with every older snapshot, which is safe because none is ever modified.
	for name, writes := range w {
		next := make(map[string]any, len(cur.colls[name].recs)+len(writes))
		maps.Copy(next, cur.colls[name].recs)
		minted := cur.colls[name].minted
		for k, v := range writes {
			if v == nil {
				delete(next, k)
			} else {
				next[k] = v
			}
			if n, ok := integerKey(k); ok {
				minted = math.Max(minted, n+1)
			}
		}
		colls[name] = &collection{recs: next, minted: minted}
	}
	s.cur.Store(newSnapshot(cur.version+1, colls, cur.err))
	return nil
}

func declared(names []string) string {
	if len(names) == 0 {
		return "none"
	}
	return strings.Join(names, ", ")
}

// Seed installs the router file's initial store. raw is its manifested JSON.
// evalErr is the reason it could not be evaluated, or nil.
//
// The caller calls Seed on every successful load. A hot reload that did not
// change the initial store therefore keeps what clients wrote. Seed replaces
// the data only if raw differs from what the data was last seeded from. reset
// reports whether it replaced the data. It is false for the first seed.
//
// An initial store that cannot be evaluated does not fail the load. The data
// stays, and the snapshot carries the error. A route that reads the store fails
// with that error, and a route that does not is unaffected. If the file is
// fixed back to its earlier content, the error clears and the data stays.
func (s *Store) Seed(raw []byte, evalErr error) (reset bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.cur.Load()

	var colls map[string]*collection
	if evalErr == nil {
		var err error
		if colls, err = decodeInitial(raw); err != nil {
			evalErr = err
		}
	}
	if evalErr != nil {
		if cur.err == nil || cur.err.Error() != evalErr.Error() {
			s.cur.Store(newSnapshot(cur.version+1, cur.colls, evalErr))
		}
		return false
	}

	if s.initial != nil && bytes.Equal(s.initial, raw) {
		if cur.err != nil {
			s.cur.Store(newSnapshot(cur.version+1, cur.colls, nil))
		}
		return false
	}
	first := s.initial == nil
	s.initial = slices.Clone(raw)
	s.cur.Store(newSnapshot(cur.version+1, colls, nil))
	return !first
}

// Reset puts the data back to the initial store that it was last seeded from,
// as a reload that changed the initial store does. It returns the snapshot that
// it published. Every id counter starts over. A request that read the data
// before the reset and writes after it loses its commit and runs again, against
// the reset data.
//
// If the initial store does not currently evaluate, its error is kept. The
// reset returns to the last initial store that did evaluate, or to no
// collections if none ever has.
func (s *Store) Reset() *Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.cur.Load()
	colls := map[string]*collection{}
	if s.initial != nil {
		// Seed decoded these same bytes before it kept them, so this cannot fail.
		colls, _ = decodeInitial(s.initial)
	}
	next := newSnapshot(cur.version+1, colls, cur.err)
	s.cur.Store(next)
	return next
}

// decodeInitial reads the manifested initial store, which is an object of
// objects. Each inner value is a record. It refuses null because a write uses
// null to mean "absent", so a stored null could not be told from a delete.
func decodeInitial(raw []byte) (map[string]*collection, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(raw, &top); err != nil || top == nil {
		return nil, fmt.Errorf("initial store: the hidden `store::` field must be an object mapping collection names to objects, got %s", jsonkind.OfRaw(raw))
	}
	out := make(map[string]*collection, len(top))
	for name, rawColl := range top {
		var coll map[string]any
		if err := json.Unmarshal(rawColl, &coll); err != nil || coll == nil {
			return nil, fmt.Errorf("initial store: collection %q must be an object mapping keys to records, got %s", name, jsonkind.OfRaw(rawColl))
		}
		for key, rec := range coll {
			if rec == nil {
				return nil, fmt.Errorf("initial store: %s.%s is null; a record cannot be null, since null is how a write deletes one", name, key)
			}
		}
		out[name] = &collection{recs: coll}
	}
	return out, nil
}
