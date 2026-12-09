package openapi

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// The corpus check runs liar import over real public specs. systest/corpus.sh fetches the
// specs, pinned, into the folder that CORPUS_DIR names. The check gains nothing from a plain
// go test ./...: without CORPUS_DIR it skips. CORPUS_REPORT names the file that receives the
// report. With CORPUS_CLASSIFY=1, the check only reads each spec's style and CRUD-looking
// families. That is how the specs were chosen: by their shapes, before liar was run on them.
// With CORPUS_FULL=1, the report holds each walk problem whole, including its body and the
// log. With CORPUS_TRACE=1, the check prints each request that the comparison sends, with
// both statuses and the time the pair took.

// crudFamily is a pair of paths that looks like a CRUD resource to a loose reading of the
// spec's structure alone, without regard to its schemas. The item path ends in a parameter
// and has a GET. It lies below the collection path. The collection has a POST, or the item
// has a PUT, PATCH or DELETE. The count of these pairs is the denominator of the recognition
// rate. It is chosen to count more than liar can serve, so a rate of 100% would mean
// something.
type crudFamily struct {
	collection, item string // as the spec spells them
}

func crudFamilies(spec *Spec) []crudFamily {
	paths := obj(spec.root["paths"])
	trimmed := map[string]string{} // path without a trailing slash -> as the spec spells it
	for p := range paths {
		trimmed[strings.TrimSuffix(p, "/")] = p
	}
	var out []crudFamily
	for _, t := range slices.Sorted(maps.Keys(trimmed)) {
		i := strings.LastIndex(t, "/")
		if i < 0 || !strings.HasPrefix(t[i+1:], "{") || !strings.HasSuffix(t, "}") {
			continue
		}
		item, _ := spec.deref(paths[trimmed[t]])
		if obj(item["get"]) == nil {
			continue
		}
		collection := map[string]any{}
		cpath := trimmed[t[:i]]
		if cpath != "" {
			collection, _ = spec.deref(paths[cpath])
		}
		if obj(collection["post"]) != nil || obj(item["put"]) != nil || obj(item["patch"]) != nil || obj(item["delete"]) != nil {
			out = append(out, crudFamily{collection: cpath, item: trimmed[t]})
		}
	}
	return out
}

// specStyle returns the names of the styles that a spec's text shows. It looks for the markers
// that a style leaves: a media type, a wrapper's field names or a paging parameter.
func specStyle(spec *Spec) []string {
	raw, _ := json.Marshal(spec.root)
	text := string(raw)
	has := func(s ...string) bool {
		for _, x := range s {
			if !strings.Contains(text, x) {
				return false
			}
		}
		return true
	}
	var out []string
	if has("application/vnd.api+json") {
		out = append(out, "JSON:API")
	}
	if has(`"_embedded"`) || has("hal+json") {
		out = append(out, "HAL")
	}
	if has(`"has_more"`) {
		out = append(out, "Stripe-like")
	}
	if has(`"per_page"`, `"Link"`) {
		out = append(out, "GitHub-like")
	}
	if has(`"count"`, `"next"`, `"previous"`, `"results"`) {
		out = append(out, "DRF-like")
	}
	if len(out) == 0 {
		out = append(out, "REST")
	}
	return out
}

// corpusSpec is what the corpus check found for one spec.
type corpusSpec struct {
	name        string
	style       []string
	families    []crudFamily
	recognized  []crudFamily
	misses      []string // a family that was not recognized, with the reason the analysis gave
	importErr   string
	validate    []string // what liar check says of the mock
	walks       []walkOutcome
	worse       []string
	compared    int
	notCompared []string
	seeded      []string
	took        time.Duration
}

func TestCorpus(t *testing.T) {
	dir := os.Getenv("CORPUS_DIR")
	if dir == "" {
		t.Skip("CORPUS_DIR names no folder of specs; systest/corpus.sh fetches them")
	}
	files, err := filepath.Glob(filepath.Join(dir, "*.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	more, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	files = append(files, more...)
	slices.Sort(files)
	classify := os.Getenv("CORPUS_CLASSIFY") == "1"
	var results []corpusSpec
	for _, file := range files {
		r := corpusSpec{name: strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))}
		start := time.Now()
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		spec, err := Parse(data)
		if err != nil {
			r.importErr = err.Error()
			results = append(results, r)
			continue
		}
		r.style, r.families = specStyle(spec), crudFamilies(spec)
		if classify {
			fmt.Printf("%-70s %3d families  %8d bytes  %s\n", r.name, len(r.families), len(data), strings.Join(r.style, ", "))
			continue
		}
		runCorpusSpec(t, spec, &r)
		r.took = time.Since(start)
		results = append(results, r)
		// Print progress as each spec finishes, because the largest specs take minutes.
		fmt.Fprintf(os.Stderr, "corpus: %s: %d/%d recognized, %d compared, %d worse, in %s\n", r.name, len(r.recognized), len(r.families), r.compared, len(r.worse), r.took.Round(time.Millisecond))
	}
	if classify {
		return
	}
	report := corpusReport(results)
	if out := os.Getenv("CORPUS_REPORT"); out != "" {
		if err := os.WriteFile(out, []byte(report), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	fmt.Print(report)
	for _, r := range results {
		for _, w := range r.worse {
			t.Errorf("%s: %s", r.name, w)
		}
	}
}

// runCorpusSpec imports one spec, both stateful and stateless, and fills in r. It records
// which families liar recognized and what the validation, the walks and the comparison found.
func runCorpusSpec(t *testing.T, spec *Spec, r *corpusSpec) {
	t.Helper()
	stateful, problems, err := serveSpec(spec, Options{}, t.TempDir())
	if err != nil {
		r.importErr = err.Error()
		return
	}
	r.validate = problems
	items := map[string]bool{}
	for _, sp := range stateful.plan.stores {
		for _, f := range sp.families {
			items[f.item] = true
		}
	}
	why := map[string]string{}
	for _, m := range stateful.plan.report.Misses {
		for _, p := range m.Paths {
			if _, ok := why[p]; !ok {
				why[p] = m.Why
			}
		}
	}
	skipped := map[string]string{}
	if entries, err := newAnalyzer(spec).pathEntries(); err == nil {
		for _, e := range entries {
			skipped[e.path] = e.why
		}
	}
	for _, f := range r.families {
		pattern, unserved := liarPattern(f.item)
		if unserved == "" {
			unserved = skipped[f.item]
		}
		switch {
		case unserved != "":
			r.misses = append(r.misses, fmt.Sprintf("%s: not served: %s", f.item, unserved))
		case items[pattern]:
			r.recognized = append(r.recognized, f)
		case why[f.item] != "":
			r.misses = append(r.misses, fmt.Sprintf("%s: %s", f.item, why[f.item]))
		default:
			r.misses = append(r.misses, fmt.Sprintf("%s: no family of liar's covers it", f.item))
		}
	}
	r.walks = walk(stateful)
	fresh, _, err := serveSpec(spec, Options{}, t.TempDir())
	if err != nil {
		r.importErr = err.Error()
		return
	}
	stateless, _, err := serveSpec(spec, Options{Stateless: true}, t.TempDir())
	if err != nil {
		r.importErr = "--stateless: " + err.Error()
		return
	}
	r.worse, r.compared, r.notCompared, r.seeded = neverWorse(stateless, fresh)
}

// corpusReport returns the report of the check. It gives the recognition rate overall and for
// each spec. Then it gives what failed in each spec, and every miss with its reason.
func corpusReport(results []corpusSpec) string {
	var b strings.Builder
	families, recognized, imported, walked, walkedClean, worse, compared, notCompared, seeded := 0, 0, 0, 0, 0, 0, 0, 0, 0
	for _, r := range results {
		families += len(r.families)
		recognized += len(r.recognized)
		if r.importErr == "" {
			imported++
		}
		for _, w := range r.walks {
			walked++
			if len(w.problems) == 0 {
				walkedClean++
			}
		}
		worse += len(r.worse)
		compared += r.compared
		notCompared += len(r.notCompared)
		seeded += len(r.seeded)
	}
	fmt.Fprintf(&b, "liar import corpus check: %d specs, %d imported\n", len(results), imported)
	fmt.Fprintf(&b, "recognition rate: %d of %d CRUD-looking families stateful (%s)\n", recognized, families, percent(recognized, families))
	fmt.Fprintf(&b, "walks: %d of %d stateful resources walked clean\n", walkedClean, walked)
	fmt.Fprintf(&b, "never worse: %d operations compared, %d answered worse stateful; %d not compared, for want of a request the check could draw\n", compared, worse, notCompared)
	fmt.Fprintf(&b, "seeded: %d answered outside the spec only where a data/ record the spec's own example seeded does, which liar check reports\n\n", seeded)
	fmt.Fprintf(&b, "%-60s %-24s %9s %6s %7s %6s\n", "spec", "style", "families", "rate", "walks", "worse")
	for _, r := range results {
		if r.importErr != "" {
			fmt.Fprintf(&b, "%-60s import failed: %s\n", r.name, oneLine(r.importErr))
			continue
		}
		clean := 0
		for _, w := range r.walks {
			if len(w.problems) == 0 {
				clean++
			}
		}
		fmt.Fprintf(&b, "%-60s %-24s %4d/%-4d %6s %3d/%-3d %6d\n", r.name, strings.Join(r.style, ", "), len(r.recognized), len(r.families), percent(len(r.recognized), len(r.families)), clean, len(r.walks), len(r.worse))
	}
	for _, r := range results {
		if r.importErr != "" && len(r.families) == 0 && len(r.validate) == 0 {
			continue
		}
		var lines []string
		for _, v := range r.validate {
			lines = append(lines, "  check: "+oneLine(v))
		}
		for _, w := range r.walks {
			for _, p := range w.problems {
				lines = append(lines, fmt.Sprintf("  walk of %s: %s", w.resource, oneLine(p)))
				if os.Getenv("CORPUS_FULL") != "" {
					lines = append(lines, p)
				}
			}
		}
		for _, w := range r.worse {
			lines = append(lines, "  "+oneLine(w))
		}
		for _, n := range r.notCompared {
			lines = append(lines, "  not compared: "+oneLine(n))
		}
		for _, n := range r.seeded {
			lines = append(lines, "  seeded: "+oneLine(n))
		}
		for _, m := range r.misses {
			lines = append(lines, "  miss "+m)
		}
		if len(lines) > 0 {
			fmt.Fprintf(&b, "\n%s\n%s\n", r.name, strings.Join(lines, "\n"))
		}
	}
	return b.String()
}

func percent(n, of int) string {
	if of == 0 {
		return "-"
	}
	return fmt.Sprintf("%.0f%%", 100*float64(n)/float64(of))
}
