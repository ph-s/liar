package store

import (
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// seeded returns a store that is seeded from testdata/initial.json.
func seeded(t *testing.T) *Store {
	t.Helper()
	raw, err := os.ReadFile("testdata/initial.json")
	if err != nil {
		t.Fatal(err)
	}
	s := New()
	if reset := s.Seed(raw, nil); reset {
		t.Fatal("the first Seed reported a reset")
	}
	return s
}

func TestSeedRejectsMalformedInitialStore(t *testing.T) {
	t.Parallel()
	tests := []struct {
		fixture string
		want    string
	}{
		{"bad-top.json", "must be an object mapping collection names to objects, got array"},
		{"bad-collection.json", `collection "users" must be an object mapping keys to records, got array`},
		{"null-record.json", "users.1 is null"},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			raw, err := os.ReadFile("testdata/" + tt.fixture)
			if err != nil {
				t.Fatal(err)
			}
			s := New()
			s.Seed(raw, nil)
			got := s.Current().Err()
			if got == nil || !strings.Contains(got.Error(), tt.want) {
				t.Fatalf("Err() = %v, want it to contain %q", got, tt.want)
			}
		})
	}
}

func TestCommit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		writes  Writes
		wantErr string
		check   func(t *testing.T, s *Snapshot)
	}{
		{
			name:   "insert",
			writes: Writes{"users": {"3": map[string]any{"id": 3.0, "name": "cy"}}},
			check: func(t *testing.T, s *Snapshot) {
				t.Helper()
				users, _ := s.Collection("users")
				if len(users) != 3 || users["3"].(map[string]any)["name"] != "cy" {
					t.Fatalf("users = %v", users)
				}
			},
		},
		{
			name:   "replace",
			writes: Writes{"users": {"1": map[string]any{"id": 1.0, "name": "AL"}}},
			check: func(t *testing.T, s *Snapshot) {
				t.Helper()
				users, _ := s.Collection("users")
				if len(users) != 2 || users["1"].(map[string]any)["name"] != "AL" {
					t.Fatalf("users = %v", users)
				}
			},
		},
		{
			name:   "delete by nil",
			writes: Writes{"users": {"1": nil}},
			check: func(t *testing.T, s *Snapshot) {
				t.Helper()
				users, _ := s.Collection("users")
				if _, ok := users["1"]; ok || len(users) != 1 {
					t.Fatalf("users = %v", users)
				}
			},
		},
		{
			name:   "two collections together",
			writes: Writes{"users": {"1": nil}, "orders": {"9": map[string]any{"by": 1.0}}},
			check: func(t *testing.T, s *Snapshot) {
				t.Helper()
				users, _ := s.Collection("users")
				orders, _ := s.Collection("orders")
				if len(users) != 1 || len(orders) != 1 {
					t.Fatalf("users = %v, orders = %v", users, orders)
				}
			},
		},
		{
			name:    "undeclared collection names the declared ones",
			writes:  Writes{"userz": {"1": map[string]any{}}},
			wantErr: `collection "userz" is not in the initial store (declared: orders, users)`,
		},
		{
			name:    "one bad collection stops the whole write",
			writes:  Writes{"users": {"1": nil}, "nope": {"1": map[string]any{}}},
			wantErr: `collection "nope"`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := seeded(t)
			before := s.Current()
			err := s.Commit(before, tt.writes)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("Commit = %v, want error containing %q", err, tt.wantErr)
				}
				if s.Current() != before {
					t.Fatal("a refused commit published a new snapshot")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			tt.check(t, s.Current())
			// The snapshot that an in-flight request holds must not change.
			if users, _ := before.Collection("users"); len(users) != 2 || users["1"].(map[string]any)["name"] != "al" {
				t.Fatalf("an earlier snapshot was modified: %v", users)
			}
		})
	}
}

func TestCommitConflict(t *testing.T) {
	t.Parallel()
	s := seeded(t)
	stale := s.Current()
	if err := s.Commit(stale, Writes{"users": {"3": map[string]any{"id": 3.0}}}); err != nil {
		t.Fatal(err)
	}
	err := s.Commit(stale, Writes{"users": {"4": map[string]any{"id": 4.0}}})
	if !errors.Is(err, ErrConflict) {
		t.Fatalf("Commit on a stale snapshot = %v, want ErrConflict", err)
	}
	users, _ := s.Current().Collection("users")
	if _, ok := users["4"]; ok {
		t.Fatal("a conflicting commit was applied")
	}
}

func TestExclusiveSeesLatestAndCommits(t *testing.T) {
	t.Parallel()
	s := seeded(t)
	stale := s.Current()
	if err := s.Commit(stale, Writes{"users": {"3": map[string]any{"id": 3.0}}}); err != nil {
		t.Fatal(err)
	}
	err := s.Exclusive(func(cur *Snapshot) (Writes, error) {
		users, _ := cur.Collection("users")
		if len(users) != 3 {
			t.Fatalf("Exclusive handed a stale snapshot: %v", users)
		}
		return Writes{"users": {"4": map[string]any{"id": 4.0}}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	users, _ := s.Current().Collection("users")
	if len(users) != 4 {
		t.Fatalf("users = %v", users)
	}
}

func TestSeedOnReload(t *testing.T) {
	t.Parallel()
	initial, _ := os.ReadFile("testdata/initial.json")
	changed, _ := os.ReadFile("testdata/initial-changed.json")

	s := New()
	s.Seed(initial, nil)
	if err := s.Commit(s.Current(), Writes{"users": {"3": map[string]any{"id": 3.0}}}); err != nil {
		t.Fatal(err)
	}

	if s.Seed(initial, nil) {
		t.Fatal("an unchanged initial store reset the data")
	}
	if users, _ := s.Current().Collection("users"); len(users) != 3 {
		t.Fatalf("a reload with an unchanged initial store dropped the write: %v", users)
	}

	if !s.Seed(changed, nil) {
		t.Fatal("a changed initial store did not reset the data")
	}
	users, _ := s.Current().Collection("users")
	if len(users) != 1 || len(s.Current().Names()) != 3 {
		t.Fatalf("after reset: users = %v, names = %v", users, s.Current().Names())
	}
}

func TestSeedErrorKeepsDataAndClearsOnFix(t *testing.T) {
	t.Parallel()
	initial, _ := os.ReadFile("testdata/initial.json")
	s := New()
	s.Seed(initial, nil)
	if err := s.Commit(s.Current(), Writes{"users": {"3": map[string]any{"id": 3.0}}}); err != nil {
		t.Fatal(err)
	}

	boom := errors.New("RUNTIME ERROR: couldn't open import")
	s.Seed(nil, boom)
	if got := s.Current().Err(); got == nil || got.Error() != boom.Error() {
		t.Fatalf("Err() = %v, want %v", got, boom)
	}
	// The same error again is not a new version. A broken router is probed
	// again on every request.
	v := s.Current()
	s.Seed(nil, boom)
	if s.Current() != v {
		t.Fatal("an unchanged error published a new snapshot")
	}

	if s.Seed(initial, nil) {
		t.Fatal("fixing the file to its old content reset the data")
	}
	snap := s.Current()
	if snap.Err() != nil {
		t.Fatalf("Err() = %v after the fix", snap.Err())
	}
	if users, _ := snap.Collection("users"); len(users) != 3 {
		t.Fatalf("the write was lost across a broken initial store: %v", users)
	}
}

// TestConcurrentCommitsLoseNothing checks that every commit reads the store and
// writes one more than it read. With the version check, the count is exact
// however the goroutines interleave. Without it, updates are lost. Run this
// test under -race.
func TestConcurrentCommitsLoseNothing(t *testing.T) {
	t.Parallel()
	s := seeded(t)
	const n = 64

	var wg sync.WaitGroup
	for range n {
		wg.Go(func() {
			for {
				snap := s.Current()
				users, _ := snap.Collection("users")
				next := float64(len(users) + 1)
				w := Writes{"users": {"u" + strconv.Itoa(len(users)+1): map[string]any{"n": next}}}
				err := s.Commit(snap, w)
				if err == nil {
					return
				}
				if !errors.Is(err, ErrConflict) {
					t.Error(err)
					return
				}
			}
		})
	}
	wg.Wait()

	users, _ := s.Current().Collection("users")
	if len(users) != 2+n {
		t.Fatalf("len(users) = %d, want %d: updates were lost", len(users), 2+n)
	}
}

// TestNextIDNeverReMints checks that a key, once written, is never minted
// again. This holds after a delete at the top, and after the whole collection
// is emptied. A reset returns to the initial store and starts the count over.
func TestNextIDNeverReMints(t *testing.T) {
	t.Parallel()
	s := seeded(t)
	commit := func(w Writes) {
		t.Helper()
		if err := s.Commit(s.Current(), w); err != nil {
			t.Fatal(err)
		}
	}
	next := func() float64 {
		t.Helper()
		n, ok := s.Current().NextID("users")
		if !ok {
			t.Fatal("no users collection")
		}
		return n
	}

	steps := []struct {
		name   string
		writes Writes
		want   float64
	}{
		{"seeded", nil, 3},
		{"a create takes the next id", Writes{"users": {"3": map[string]any{"id": 3.0}}}, 4},
		{"deleting the top does not free its id", Writes{"users": {"3": nil}}, 4},
		{"emptying the collection does not either", Writes{"users": {"1": nil, "2": nil}}, 4},
		{"a key a client chose above it moves it on", Writes{"users": {"10": map[string]any{"id": 10.0}}}, 11},
		{"a delete of a key never stored still counts", Writes{"users": {"20": nil}}, 21},
		{"a string key does not", Writes{"users": {"u-99": map[string]any{}}}, 21},
	}
	for _, st := range steps {
		if st.writes != nil {
			commit(st.writes)
		}
		if got := next(); got != st.want {
			t.Fatalf("%s: NextID = %v, want %v", st.name, got, st.want)
		}
	}

	s.Reset()
	if got := next(); got != 3 {
		t.Fatalf("after Reset: NextID = %v, want 3, the initial store's", got)
	}
}

// TestReset checks that Reset returns to the initial store, whatever was
// written since. It also checks that Reset publishes a new version, so a
// request that holds an older snapshot cannot commit over it, and that it keeps
// a current initial-store error.
func TestReset(t *testing.T) {
	t.Parallel()
	s := seeded(t)
	want := s.Current().Names()
	if err := s.Commit(s.Current(), Writes{"users": {"1": nil, "7": map[string]any{"id": 7.0}}}); err != nil {
		t.Fatal(err)
	}
	held := s.Current()

	got := s.Reset()
	if got != s.Current() {
		t.Fatal("Reset did not return the snapshot it published")
	}
	users, _ := got.Collection("users")
	if _, ok := users["7"]; ok || len(users) != 2 || users["1"] == nil {
		t.Fatalf("users after Reset = %v, want the initial two", users)
	}
	if strings.Join(got.Names(), ",") != strings.Join(want, ",") {
		t.Fatalf("collections = %v, want %v", got.Names(), want)
	}
	if err := s.Commit(held, Writes{"users": {"8": map[string]any{}}}); !errors.Is(err, ErrConflict) {
		t.Fatalf("a commit against a snapshot from before the reset = %v, want ErrConflict", err)
	}

	broken := errors.New("RUNTIME ERROR: the initial store")
	s.Seed(nil, broken)
	if err := s.Reset().Err(); !errors.Is(err, broken) {
		t.Fatalf("Reset dropped the current initial-store error: %v", err)
	}

	never := New()
	never.Seed(nil, broken)
	if r := never.Reset(); len(r.Names()) != 0 || !errors.Is(r.Err(), broken) {
		t.Fatalf("a store never seeded resets to %v, %v; want nothing and the error", r.Names(), r.Err())
	}
}

// TestSnapshotMarshalJSON checks that the dump is the data as store:: declares
// it. Collections come by name and records come in key order, numeric if every
// key is an integer. The same data therefore gives the same bytes.
func TestSnapshotMarshalJSON(t *testing.T) {
	t.Parallel()
	s := New()
	s.Seed([]byte(`{"b":{"10":{"z":1,"a":2},"2":{"k":true},"9":{}},"a":{"y":"1","x":[1]},"c":{}}`), nil)
	got, err := s.Current().MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	want := `{"a":{"x":[1],"y":"1"},"b":{"2":{"k":true},"9":{},"10":{"a":2,"z":1}},"c":{}}`
	if string(got) != want {
		t.Fatalf("MarshalJSON = %s\nwant %s", got, want)
	}
}

// TestSnapshotList checks that List filters by values, counts what it kept, and
// cuts the page by the liar/api rules. Eval decides how to read a query value
// (see TestAPIListStaticAndStoredAgree).
func TestSnapshotList(t *testing.T) {
	t.Parallel()
	s := New()
	s.Seed([]byte(`{"r":{"1":{"t":"a"},"2":{"t":2},"3":"not an object","4":{},"5":{"t":"a"},"10":{"t":true}}}`), nil)
	snap := s.Current()
	tests := []struct {
		name          string
		field         string
		values        []any
		offset, limit int
		wantTotal     int
		wantItems     string
	}{
		{"no filter, every record in key order", "", nil, 0, -1, 6, `[{"t":"a"},{"t":2},"not an object",{},{"t":"a"},{"t":true}]`},
		{"a filter skips what is not an object and what lacks the field", "t", []any{"a"}, 0, 20, 2, `[{"t":"a"},{"t":"a"}]`},
		{"any of the values", "t", []any{"2", 2.0, true}, 0, 20, 2, `[{"t":2},{"t":true}]`},
		{"a window", "", nil, 1, 2, 6, `[{"t":2},"not an object"]`},
		{"a negative offset is the start", "", nil, -5, 1, 6, `[{"t":"a"}]`},
		{"past the end", "", nil, 9, 1, 6, `[]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			total, items, ok := snap.List("r", tt.field, tt.values, tt.offset, tt.limit)
			if !ok {
				t.Fatal("no collection r")
			}
			enc, _ := json.Marshal(items)
			if total != tt.wantTotal || string(enc) != tt.wantItems {
				t.Fatalf("List = %d, %s; want %d, %s", total, enc, tt.wantTotal, tt.wantItems)
			}
		})
	}
	if _, _, ok := snap.List("nope", "", nil, 0, 1); ok {
		t.Fatal("List found a collection that is not declared")
	}
}
