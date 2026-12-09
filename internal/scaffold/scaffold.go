// Package scaffold writes the files that `liar init` and `liar import` start a
// mock from, and the agent skill. It writes them into a folder that belongs to
// the user. A file that is already there is not overwritten by the files of a
// mock, unless the user asks (Replace).
//
// There is no generated layer that a re-run rewrites with the author's edits
// merged over it. Such a layer splits a mock into a part that must not be
// touched and the edits above it, and an agent edits the generated file
// anyway. A re-import replaces the files whole. The author gets their edits
// back from version control.
package scaffold

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ph-s/liar/skill"
)

// ExistsError is the error that Write returns when it refuses. Paths, relative
// to the folder, already exist. Nothing was written.
type ExistsError struct{ Paths []string }

func (e *ExistsError) Error() string {
	return "nothing was written; these files already exist: " + strings.Join(e.Paths, ", ")
}

// Existing returns those of paths, slash-separated and relative to dir, that exist in dir, in
// the order given and written for the operating system. A symbolic link counts, whatever it
// points at.
func Existing(dir string, paths []string) []string {
	var existing []string
	for _, p := range paths {
		if _, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(p))); err == nil {
			existing = append(existing, filepath.FromSlash(p))
		}
	}
	return existing
}

// Write creates files in dir. The keys of files are slash-separated paths
// relative to dir. Write names each file on stdout as it writes it. It checks
// every file before it writes any, so a refusal (*ExistsError) leaves the
// folder exactly as it was.
//
// Write creates each file with O_EXCL. A file that appeared after the check is
// still refused, not overwritten.
func Write(dir string, files map[string][]byte, stdout io.Writer) error {
	if existing := Existing(dir, slices.Sorted(maps.Keys(files))); len(existing) > 0 {
		return &ExistsError{Paths: existing}
	}

	for _, p := range slices.Sorted(maps.Keys(files)) {
		rel := filepath.FromSlash(p)
		target := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		f, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			if errors.Is(err, fs.ErrExist) {
				return fmt.Errorf("%s appeared while copying; it was not overwritten", rel)
			}
			return err
		}
		_, err = f.Write(files[p])
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, rel)
	}
	return nil
}

// Replace writes files as Write does, but it replaces any that exist. It names
// each file on stdout. Replace refuses a path that is a symbolic link or a
// folder, before it writes any file. Replacing what a link points at would
// write outside the mock.
func Replace(dir string, files map[string][]byte, stdout io.Writer) error {
	for _, p := range slices.Sorted(maps.Keys(files)) {
		rel := filepath.FromSlash(p)
		fi, err := os.Lstat(filepath.Join(dir, rel))
		if err != nil {
			continue
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file; nothing was written", rel)
		}
	}
	for _, p := range slices.Sorted(maps.Keys(files)) {
		rel := filepath.FromSlash(p)
		target := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(target, files[p], 0o644); err != nil { //nolint:gosec // source files a person reads and edits, as Write leaves them
			return err
		}
		fmt.Fprintln(stdout, rel)
	}
	return nil
}

// WriteSkill writes the skill, as `liar docs` prints it, into skillDir. If
// skillDir is relative, it is taken against dir. WriteSkill also writes a
// VERSION file that holds version. It names each file on stdout as skillDir
// joins it.
//
// WriteSkill overwrites what is there, because the folder is liar's. The
// VERSION file is for a person or an agent to compare. liar never reads it
// back. `liar docs` and the MCP instructions serve the skill from the binary
// itself, so no stale copy can change them.
//
// WriteSkill never deletes. The skillDir may name any folder. A reference
// topic that an older binary wrote and this one no longer has stays behind,
// because liar cannot be sure the file is its own.
func WriteSkill(dir, skillDir, version string, stdout io.Writer) error {
	files := map[string]string{
		"SKILL.md": skill.Text,
		"VERSION":  version + "\n",
	}
	for _, t := range skill.Topics() {
		text, err := skill.Topic(t)
		if err != nil {
			return err
		}
		files["reference/"+t+".md"] = text
	}
	return writeOwned(dir, skillDir, files, stdout)
}

// WriteBuiltins writes the built-in libraries into builtinsDir. The keys of
// libs are import paths such as "liar/api.libsonnet". If builtinsDir is
// relative, it is taken against dir. WriteBuiltins also writes stamp at
// stampPath beside the libraries. It names each file on stdout as builtinsDir
// joins it. Like WriteSkill, it overwrites what is there and never deletes.
func WriteBuiltins(dir, builtinsDir string, libs map[string][]byte, stampPath, stamp string, stdout io.Writer) error {
	files := map[string]string{stampPath: stamp}
	for p, b := range libs {
		files[p] = string(b)
	}
	return writeOwned(dir, builtinsDir, files, stdout)
}

// writeOwned writes files into folder. The keys of files are slash-separated
// paths. If folder is relative, it is taken against dir. The folder belongs to
// liar, so writeOwned replaces what is there, but it refuses a path that is a
// symbolic link or not a regular file, before it writes any file, as Replace
// does: a cloned folder can hold a link at SKILL.md that points at a file
// outside it. Only the last element is checked, so a linked folder is still
// written through, which is how one skill folder is shared between agents.
// Refusing a link anywhere on the path would break that sharing.
func writeOwned(dir, folder string, files map[string]string, stdout io.Writer) error {
	base := folder
	if !filepath.IsAbs(base) {
		base = filepath.Join(dir, base)
	}
	for _, p := range slices.Sorted(maps.Keys(files)) {
		rel := filepath.FromSlash(p)
		fi, err := os.Lstat(filepath.Join(base, rel))
		if err != nil {
			continue
		}
		if !fi.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file; nothing was written", filepath.Join(folder, rel))
		}
	}
	for _, p := range slices.Sorted(maps.Keys(files)) {
		rel := filepath.FromSlash(p)
		if err := os.MkdirAll(filepath.Join(base, filepath.Dir(rel)), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(base, rel), []byte(files[p]), 0o644); err != nil { //nolint:gosec // source files a person reads and edits, as `go mod init` leaves go.mod
			return err
		}
		fmt.Fprintln(stdout, filepath.Join(folder, rel))
	}
	return nil
}
