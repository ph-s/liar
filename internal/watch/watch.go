package watch

import (
	"os"
	"time"
)

// Set is a snapshot of the modification state of a fixed list of files. The
// files are the router file and its transitive import tree (the dependency
// set). Changed stats the files again and reports whether any of
// them now differs from the snapshot.
//
// Set compares (mtime, size), not contents. One os.Stat for each file in each
// check makes it affordable to scan on every request. It also catches every
// edit that a developer makes to a text file. A path that cannot be stat'd is
// recorded as absent. So deleting a watched file is a change, and restoring it
// is another change. A Set holds no goroutine and no file handles.
type Set struct {
	stamps map[string]stamp
}

type stamp struct {
	present bool
	mtime   time.Time
	size    int64
}

func (a stamp) same(b stamp) bool {
	return a.present == b.present && a.size == b.size && a.mtime.Equal(b.mtime)
}

func statOf(path string) stamp {
	fi, err := os.Stat(path)
	if err != nil {
		return stamp{}
	}
	return stamp{present: true, mtime: fi.ModTime(), size: fi.Size()}
}

// New stats every path now and returns the snapshot. The order of paths and
// duplicates in it do not matter.
func New(paths []string) *Set {
	stamps := make(map[string]stamp, len(paths))
	for _, p := range paths {
		stamps[p] = statOf(p)
	}
	return &Set{stamps: stamps}
}

// Changed stats every path in the snapshot again and reports whether any of
// them now differs. It does not update the snapshot. A caller that reloads
// builds a fresh Set from the new dependency set, because an edit can change
// which files are imported. Changed only reads, so it is safe for concurrent
// callers.
func (s *Set) Changed() bool {
	if s == nil {
		return false
	}
	for p, was := range s.stamps {
		if !statOf(p).same(was) {
			return true
		}
	}
	return false
}
