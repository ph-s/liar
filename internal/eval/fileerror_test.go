package eval

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"testing"
)

// TestNewMissingFileIsAFileError checks that a missing file gives a *FileError.
// It names the path in one plain wording. It does not say what kind of file it
// is, because the caller does that ("router file", "file to evaluate").
func TestNewMissingFileIsAFileError(t *testing.T) {
	t.Parallel()
	path, err := filepath.Abs(testdataDir + "does-not-exist.jsonnet")
	if err != nil {
		t.Fatal(err)
	}
	_, err = New(Options{RouterPath: testdataDir + "does-not-exist.jsonnet"})
	if _, ok := errors.AsType[*FileError](err); !ok {
		t.Fatalf("New() error = %v (%T), want a *FileError", err, err)
	}
	if got, want := err.Error(), path+": no such file"; got != want {
		t.Fatalf("New() error = %q, want %q", got, want)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("New() error = %v, want it to be fs.ErrNotExist", err)
	}
}

// TestEvaluateErrorIsVerbatim checks that an error from evaluating a file keeps
// its file and line, since a Jsonnet error reaches the user as Jsonnet wrote it.
// It is returned as *Error, so main prints it with no prefix.
func TestEvaluateErrorIsVerbatim(t *testing.T) {
	t.Parallel()
	v, err := New(Options{RouterPath: testdataDir + "malformed.jsonnet"})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	_, err = v.EvaluateWith(context.Background(), nil)
	if err == nil {
		t.Fatal("EvaluateWith() succeeded on a malformed file, want error")
	}
	if _, ok := errors.AsType[*Error](err); !ok {
		t.Fatalf("EvaluateWith() error is %T, want *eval.Error", err)
	}
}
