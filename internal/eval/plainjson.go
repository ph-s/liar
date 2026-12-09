package eval

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// isJSONName reports whether path names a .json file, in any case.
func isJSONName(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".json")
}

// plainJSON holds a top-level file named .json to strict JSON. The extension is
// the author's promise that nothing in the file executes: no local, no comment,
// no function and no import. JSON is valid Jsonnet. But evaluating the file as
// Jsonnet would run whatever code it holds, and the promise would mean nothing.
// A file that wants code is renamed .jsonnet.
func plainJSON(path string, src []byte) error {
	if json.Valid(src) {
		return nil
	}
	var v any
	err := json.Unmarshal(src, &v)
	if serr, ok := errors.AsType[*json.SyntaxError](err); ok {
		line, col := position(src, serr.Offset)
		return fmt.Errorf("%s:%d:%d: not plain JSON: %s; liar reads a .json file as JSON and runs nothing in it; to write Jsonnet, rename the file to .jsonnet",
			path, line, col, serr.Error())
	}
	// json.Valid returned false, so Unmarshal fails too, and only with a
	// SyntaxError. The fallback still returns an error, so the function never
	// reports the file as valid.
	return fmt.Errorf("%s: not plain JSON; liar reads a .json file as JSON and runs nothing in it; to write Jsonnet, rename the file to .jsonnet", path)
}

// position returns the 1-based line and column of the byte that a
// json.SyntaxError's Offset points just past. That byte is the one the decoder
// stopped at.
func position(src []byte, offset int64) (line, col int) {
	at := min(max(int(offset)-1, 0), len(src))
	before := src[:at]
	line = bytes.Count(before, []byte("\n")) + 1
	col = at - (bytes.LastIndexByte(before, '\n') + 1) + 1
	return line, col
}
