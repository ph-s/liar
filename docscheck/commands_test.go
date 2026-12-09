package docscheck

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

const commandsPage = "docs/reference/commands.md"

// referenceTables is the file of tables that liar's TestReferenceTables writes: the flag table
// of each command and the table of variables, each between the markers a page puts around it.
const referenceTables = "cmd/liar/testdata/reference.md"

// A generated block: its opening marker, then the table, then its closing marker. The opening
// marker names the block.
var (
	flagsBlock = regexp.MustCompile(`(?s)(<!-- cli-flags [^ ]+ -->)\n.*?<!-- /cli-flags -->`)
	envBlock   = regexp.MustCompile(`(?s)(<!-- cli-env -->)\n.*?<!-- /cli-env -->`)
)

// copyBlocks replaces each block in page that block matches with the block of the same name in
// source. It returns the new page and the number of blocks it replaced, or an error naming a
// block that source does not have.
func copyBlocks(page, source string, block *regexp.Regexp) (string, int, error) {
	from := map[string]string{}
	for _, m := range block.FindAllStringSubmatch(source, -1) {
		from[m[1]] = m[0]
	}
	var missing error
	n := 0
	got := block.ReplaceAllStringFunc(page, func(b string) string {
		name := block.FindStringSubmatch(b)[1]
		src, ok := from[name]
		if !ok {
			missing = fmt.Errorf("%s: no such block in %s; is the command's name right?", name, referenceTables)
			return b
		}
		n++
		return src
	})
	return got, n, missing
}

// TestFlagTables holds each flag table in the commands reference to the flags its command has,
// and the table of variables to the variables liar reads, as liar's tests wrote them. The prose
// around the tables is written by hand, and -update rewrites only the tables.
func TestFlagTables(t *testing.T) {
	path := repo(commandsPage)
	was := read(t, path)
	source := read(t, repo(referenceTables))
	got, n, err := copyBlocks(was, source, flagsBlock)
	if err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatalf("%s has no <!-- cli-flags <command> --> tables", commandsPage)
	}
	got, n, err = copyBlocks(got, source, envBlock)
	if err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("%s has %d <!-- cli-env --> tables, want 1", commandsPage, n)
	}
	holdPage(t, path, was, got)
}

func TestCopyBlocks(t *testing.T) {
	t.Parallel()
	const source = "<!-- cli-flags serve -->\n| new |\n<!-- /cli-flags -->\n"
	tests := []struct {
		name, page, want, err string
		n                     int
	}{
		{"replaces the table", "a\n<!-- cli-flags serve -->\n| old |\n<!-- /cli-flags -->\nb", "a\n<!-- cli-flags serve -->\n| new |\n<!-- /cli-flags -->\nb", "", 1},
		{"leaves a page with no block", "a\nb", "a\nb", "", 0},
		{"names a block the source lacks", "<!-- cli-flags nope -->\n| old |\n<!-- /cli-flags -->", "", "<!-- cli-flags nope -->: no such block", 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, n, err := copyBlocks(tt.page, source, flagsBlock)
			if tt.err != "" {
				if err == nil || !strings.Contains(err.Error(), tt.err) {
					t.Errorf("error %v, want one naming %q", err, tt.err)
				}
				return
			}
			if err != nil || got != tt.want || n != tt.n {
				t.Errorf("got %q, %d, %v; want %q, %d", got, n, err, tt.want, tt.n)
			}
		})
	}
}
