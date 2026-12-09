package loader

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/ph-s/liar/internal/buildinfo"
	"github.com/ph-s/liar/internal/eval"
)

// staleBuiltins returns a warning for each copy of the built-in libraries
// whose stamp this binary would not have written. A load looks for a stamp at
// each of eval.BuiltinStampPaths. An editor that reads a stale copy checks a
// router against libraries that this liar does not serve. If there is no
// stamp, there is no warning.
func staleBuiltins(vm *eval.VM) []string {
	dir := filepath.Dir(vm.WatchRoots()[0])
	want := eval.BuiltinStamp(buildinfo.Version())
	var out []string
	for _, path := range eval.BuiltinStampPaths(dir) {
		got, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		shown := path
		if rel, err := filepath.Rel(dir, path); err == nil {
			shown = filepath.ToSlash(rel)
		}
		switch {
		case err != nil:
			out = append(out, fmt.Sprintf("%s: the stamp of the built-in libraries an editor reads cannot be read: %v", shown, err))
		case string(got) != want:
			out = append(out, fmt.Sprintf("%s: the built-in libraries beside it are not the ones this liar serves (%s); to give an editor these, run `liar export libs` again", shown, stampDiff(string(got), want)))
		}
	}
	return out
}

// stampDiff returns a description of how two stamps differ. If the versions
// differ, it names them. If the versions agree, it says that the libraries
// differ.
func stampDiff(got, want string) string {
	gotVersion, _, _ := strings.Cut(got, "\n")
	wantVersion, _, _ := strings.Cut(want, "\n")
	if gotVersion != wantVersion {
		return fmt.Sprintf("written by liar %s, and this is liar %s", gotVersion, wantVersion)
	}
	return fmt.Sprintf("both liar %s, but a build with other libraries wrote them", wantVersion)
}
