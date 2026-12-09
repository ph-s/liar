package eval

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/google/go-jsonnet"
)

// retryingImporter wraps go-jsonnet's FileImporter. It retries a read that
// failed with a filesystem-level error. It also stops waiting for a read when
// the evaluation that the read is for runs out of time.
//
// A hot reload runs load() while requests are in flight. An editor saves by
// writing a temp file and renaming it over the target. On Windows the rename
// briefly makes the destination impossible to open, so a read at that moment
// fails with ERROR_SHARING_VIOLATION. The window lasts microseconds, and a
// short retry clears it.
//
// Only an *fs.PathError that is not "does not exist" is retried. An import
// that is really absent gives FileImporter's plain "no match locally or in the
// Jsonnet library paths", and the retry never hides it. The retry is
// platform-neutral on purpose, because matching the Windows error number would
// need a build-tagged file.
//
// The interrupt that stops an evaluation at its deadline is checked between
// Jsonnet nodes, and a file read is not one. A filesystem that stopped
// answering, or a FIFO that nobody writes, would hold the evaluation, the
// request and the VM for as long as the read takes. So while an evaluation that
// can be stopped is in progress (bind), each read runs on its own goroutine.
// The read is abandoned when the context of the evaluation ends. The abandoned
// read keeps the FileImporter it was using, and no one touches that importer
// again. The next read starts a new one. The goroutine stays blocked for as
// long as the read does.
type retryingImporter struct {
	delegate jsonnet.Importer // an interface so that a test can inject a flaky one
	attempts int
	delay    time.Duration

	// ctx is the context of the evaluation that the reads are for, if that
	// evaluation can be stopped. stopped is called when a read is abandoned
	// because ctx ended (bind). Both are nil outside such an evaluation.
	ctx     context.Context
	stopped func()

	// found records where each import resolved, and contents records what was
	// read there. go-jsonnet asks for an import on every evaluation of it, and
	// it insists on one Contents per file. A FileImporter that replaced an
	// abandoned one would not know that it had already handed out that
	// Contents.
	found    map[[2]string]string
	contents map[string]jsonnet.Contents

	// root is the absolute path of the VM's top-level file. If its name ends
	// in .json, the importer checks that the bytes read for it are plain JSON.
	// It does this on the read that the evaluation uses. A file replaced after
	// New checked it then still runs no code.
	root string
}

// These give about 18ms of retrying (9 sleeps of 2ms). That is well inside the
// 100ms rename-retry loop of the reload test, and a developer does not notice
// it in the loop it protects.
const (
	defaultImportRetries = 10
	defaultImportDelay   = 2 * time.Millisecond
)

func newRetryingImporter() *retryingImporter {
	return &retryingImporter{
		delegate: &jsonnet.FileImporter{},
		attempts: defaultImportRetries,
		delay:    defaultImportDelay,
	}
}

// bind makes later reads abandon when ctx ends, until unbind. It calls stopped
// each time a read is abandoned. ctx must be one that can end, so its Done
// channel is not nil.
func (r *retryingImporter) bind(ctx context.Context, stopped func()) {
	r.ctx, r.stopped = ctx, stopped
}

// unbind makes later reads wait until they finish again.
func (r *retryingImporter) unbind() { r.ctx, r.stopped = nil, nil }

func (r *retryingImporter) Import(importedFrom, importedPath string) (jsonnet.Contents, string, error) {
	if isBuiltin(importedPath) {
		return importBuiltin(importedPath)
	}
	key := [2]string{importedFrom, importedPath}
	if foundAt, ok := r.found[key]; ok {
		return r.contents[foundAt], foundAt, nil
	}
	contents, foundAt, err := r.read(importedFrom, importedPath)
	if err != nil {
		return contents, foundAt, err
	}
	if r.found == nil {
		r.found, r.contents = map[[2]string]string{}, map[string]jsonnet.Contents{}
	}
	if seen, ok := r.contents[foundAt]; ok {
		contents = seen
	} else if foundAt == r.root && isJSONName(foundAt) {
		if err := plainJSON(foundAt, contents.Data()); err != nil {
			return jsonnet.Contents{}, "", err
		}
	}
	r.found[key], r.contents[foundAt] = foundAt, contents
	return contents, foundAt, nil
}

// read is like retry, but it abandons the read if the bound evaluation ends
// first.
func (r *retryingImporter) read(importedFrom, importedPath string) (jsonnet.Contents, string, error) {
	if r.ctx == nil {
		return r.retry(r.delegate, importedFrom, importedPath)
	}
	type result struct {
		contents jsonnet.Contents
		foundAt  string
		err      error
	}
	done := make(chan result, 1)
	delegate := r.delegate
	go func() {
		c, f, err := r.retry(delegate, importedFrom, importedPath)
		done <- result{c, f, err}
	}()
	select {
	case res := <-done:
		return res.contents, res.foundAt, res.err
	case <-r.ctx.Done():
		r.delegate = &jsonnet.FileImporter{}
		if r.stopped != nil {
			r.stopped()
		}
		return jsonnet.Contents{}, "", fmt.Errorf("reading %q was stopped: %w", importedPath, context.Cause(r.ctx))
	}
}

// retry reads through delegate. It reads again after a filesystem-level error.
func (r *retryingImporter) retry(delegate jsonnet.Importer, importedFrom, importedPath string) (jsonnet.Contents, string, error) {
	for i := 0; ; i++ {
		contents, foundAt, err := delegate.Import(importedFrom, importedPath)
		if err == nil || i == r.attempts-1 {
			return contents, foundAt, err
		}
		var pe *fs.PathError
		if !errors.As(err, &pe) || errors.Is(err, fs.ErrNotExist) {
			return contents, foundAt, err
		}
		time.Sleep(r.delay)
	}
}
