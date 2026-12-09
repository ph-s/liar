package watch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("writing %s: %v", path, err)
	}
}

func TestSetDetectsEdits(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a := filepath.Join(dir, "a.jsonnet")
	b := filepath.Join(dir, "b.libsonnet")
	write(t, a, "{}\n")
	write(t, b, "1\n")

	s := New([]string{a, b})
	if s.Changed() {
		t.Fatal("Changed() right after New(), want false")
	}

	// A size change is caught even if the filesystem's mtime resolution is
	// coarse.
	write(t, b, "{ x: 1 }\n")
	if !s.Changed() {
		t.Fatal("Changed() after editing b, want true")
	}

	// Changed() does not clear the snapshot. A caller makes a fresh Set to
	// start from a new baseline.
	if !s.Changed() {
		t.Fatal("Changed() is not idempotent; it should keep reporting until re-snapshotted")
	}
}

func TestSetDetectsMtimeOnlyChange(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.jsonnet")
	write(t, a, "{ x: 1 }\n")
	s := New([]string{a})

	// The bytes are the same but the mtime is later. An editor that writes an
	// unchanged buffer does this, and so does `touch`. A content hash would miss
	// it. (mtime, size) does not.
	future := time.Now().Add(2 * time.Second)
	if err := os.Chtimes(a, future, future); err != nil {
		t.Fatalf("chtimes: %v", err)
	}
	if !s.Changed() {
		t.Fatal("Changed() after an mtime-only change, want true")
	}
}

func TestSetDetectsDeletionAndReappearance(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	a := filepath.Join(dir, "a.jsonnet")
	write(t, a, "{}\n")
	s := New([]string{a})

	if err := os.Remove(a); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if !s.Changed() {
		t.Fatal("Changed() after deleting a watched file, want true")
	}

	// A Set that is built while the file is gone records the file as absent.
	// Restoring the file is itself a change, so the next reload picks the file
	// up again.
	s = New([]string{a})
	if s.Changed() {
		t.Fatal("Changed() for an absent file that is still absent, want false")
	}
	write(t, a, "{}\n")
	if !s.Changed() {
		t.Fatal("Changed() after restoring a watched file, want true")
	}
}

func TestNilSetNeverPanics(t *testing.T) {
	t.Parallel()
	var s *Set
	if s.Changed() {
		t.Fatal("(*Set)(nil).Changed() = true, want false")
	}
}
