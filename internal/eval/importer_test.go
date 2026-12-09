package eval

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/google/go-jsonnet"

	"github.com/ph-s/liar/internal/testutil"
)

// flakyImporter fails the first failFor calls with err and then succeeds.
type flakyImporter struct {
	failFor int
	err     error
	calls   int
}

func (f *flakyImporter) Import(_, importedPath string) (jsonnet.Contents, string, error) {
	f.calls++
	if f.calls <= f.failFor {
		return jsonnet.Contents{}, "", f.err
	}
	return jsonnet.MakeContents("{}"), "/abs/" + importedPath, nil
}

func TestRetryingImporter(t *testing.T) {
	t.Parallel()
	sharingViolation := &fs.PathError{Op: "open", Path: "liar.jsonnet", Err: syscall.EBUSY}

	tests := []struct {
		name      string
		failFor   int
		err       error
		attempts  int
		wantErr   bool
		wantCalls int
	}{
		{
			name:      "recovers after a transient PathError",
			failFor:   2,
			err:       sharingViolation,
			attempts:  10,
			wantErr:   false,
			wantCalls: 3,
		},
		{
			name:      "a missing import fails on the first attempt",
			failFor:   99,
			err:       errors.New(`couldn't open import "x": no match locally or in the Jsonnet library paths`),
			attempts:  10,
			wantErr:   true,
			wantCalls: 1,
		},
		{
			name:      "an fs.ErrNotExist PathError is not retried",
			failFor:   99,
			err:       &fs.PathError{Op: "open", Path: "x", Err: fs.ErrNotExist},
			attempts:  10,
			wantErr:   true,
			wantCalls: 1,
		},
		{
			name:      "gives up after exhausting attempts",
			failFor:   99,
			err:       sharingViolation,
			attempts:  4,
			wantErr:   true,
			wantCalls: 4,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			flaky := &flakyImporter{failFor: tt.failFor, err: tt.err}
			r := &retryingImporter{delegate: flaky, attempts: tt.attempts, delay: 0}

			_, _, err := r.Import("", "liar.jsonnet")
			if (err != nil) != tt.wantErr {
				t.Fatalf("Import() err = %v, wantErr %v", err, tt.wantErr)
			}
			if flaky.calls != tt.wantCalls {
				t.Fatalf("delegate called %d times, want %d", flaky.calls, tt.wantCalls)
			}
		})
	}
}

func TestBuiltinImport(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	// A real file at the reserved path, on disk and on the jpath, must not
	// take precedence over the built-in.
	if err := os.MkdirAll(filepath.Join(dir, "liar"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, filepath.Join(dir, "liar", "errors.libsonnet"), `{ shadowed: true }`)

	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		testutil.WriteFile(t, p, body)
		return p
	}
	ok := write("ok.jsonnet", `(import 'liar/errors.libsonnet').notFound404(7)`)
	// Two imports of one built-in in one evaluation. go-jsonnet insists that
	// the importer returns the same Contents both times.
	twice := write("twice.jsonnet", `[(import 'liar/errors.libsonnet').notFound404(1), (import 'liar/errors.libsonnet').notFound404(2)]`)
	unknown := write("unknown.jsonnet", `import 'liar/nope.libsonnet'`)

	run := func(path string) (string, error) {
		v, err := New(Options{RouterPath: path})
		if err != nil {
			t.Fatal(err)
		}
		out, err := v.EvaluateWith(context.Background(), nil)
		return string(out), err
	}

	out, err := run(ok)
	if err != nil {
		t.Fatalf("built-in import: %v", err)
	}
	if !strings.Contains(out, `"not found"`) || strings.Contains(out, "shadowed") {
		t.Fatalf("got %s, want the embedded errors library, not the on-disk file", out)
	}

	if _, err := run(twice); err != nil {
		t.Fatalf("importing a built-in twice: %v", err)
	}

	_, err = run(unknown)
	if err == nil || !strings.Contains(err.Error(), "is reserved") || !strings.Contains(err.Error(), "liar/errors.libsonnet") {
		t.Fatalf("unknown liar/ import: err = %v, want one saying the prefix is reserved and naming the available libraries", err)
	}
}
