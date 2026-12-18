package corpusgate

// Ticket #102 unit tests: the gate compares confusion counts, names the axis
// at fault, and only reads baseline documents of the shape it writes. The
// committed baselines themselves are pinned by the repository-level test;
// these tests cover the comparison semantics on synthetic reports.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/eval"
)

func metrics(tp, fp, fn int) eval.Metrics {
	m := eval.Metrics{TP: tp, FP: fp, FN: fn}
	if tp+fp > 0 {
		p := float64(tp) / float64(tp+fp)
		m.Precision = &p
	}
	if tp+fn > 0 {
		r := float64(tp) / float64(tp+fn)
		m.Recall = &r
	}
	return m
}

func sampleReport() eval.Report {
	return eval.Report{
		Meta: eval.Meta{TaxonomyVersion: "9.9.9", ConfigSHA256: "deadbeef"},
		Extraction: eval.ExtractionReport{
			Overall: eval.SectionMetrics{Exact: metrics(4, 0, 1), Partial: metrics(4, 0, 1)},
			ByLeague: map[string]eval.SectionMetrics{
				"CFL": {Exact: metrics(2, 0, 0), Partial: metrics(2, 0, 0)},
			},
			ByFamily: map[string]eval.SectionMetrics{
				"roster_transaction": {Exact: metrics(1, 1, 2), Partial: metrics(1, 1, 2)},
			},
		},
		Pairwise: eval.PairwiseReport{
			Overall: eval.PairSection{PairCounts: eval.PairCounts{Metrics: metrics(1, 0, 1), TN: 3}},
			ByLeague: map[string]eval.PairSection{
				"CFL": {PairCounts: eval.PairCounts{Metrics: metrics(1, 0, 0), TN: 2}},
			},
		},
		Cluster: eval.ClusterReport{
			Overall: eval.ClusterSection{Metrics: metrics(3, 0, 2)},
		},
		Diagnostics: eval.DiagnosticsReport{
			Overall:  metrics(1, 2, 0),
			ByFamily: map[string]eval.Metrics{"coaching": metrics(1, 2, 0)},
		},
		Spans: eval.SpanReport{
			Overall: metrics(0, 1, 0),
		},
	}
}

// TestSnapshotFlattensEveryScoredAxis asserts the snapshot carries the
// overall, by-league and by-family axes of all five sections, with the key
// shape that names the family or the competition in the violation message.
func TestSnapshotFlattensEveryScoredAxis(t *testing.T) {
	axes := Snapshot(sampleReport())
	for _, want := range []string{
		"extraction.overall.exact",
		"extraction.overall.partial",
		"extraction.by_league.CFL.exact",
		"extraction.by_family.roster_transaction.exact",
		"pairwise.overall",
		"pairwise.by_league.CFL",
		"cluster.overall",
		"diagnostics.overall",
		"diagnostics.by_family.coaching",
		"spans.overall",
	} {
		if _, ok := axes[want]; !ok {
			t.Errorf("snapshot is missing axis %q", want)
		}
	}
	if got := axes["pairwise.overall"]; got.TN != 3 {
		t.Errorf("pairwise TN = %d, want 3 (true negatives must survive the snapshot)", got.TN)
	}
	if got := axes["extraction.by_family.roster_transaction.exact"]; got.TP != 1 || got.FP != 1 || got.FN != 2 {
		t.Errorf("family axis counts = %+v, want tp=1 fp=1 fn=2", got)
	}
	// Axis keys never embed the split: the baseline keys them per split.
	for k := range axes {
		if strings.Contains(k, "train") || strings.Contains(k, "test") {
			t.Errorf("axis key %q embeds a split name", k)
		}
	}
}

// TestViolationsNameTheAxisAtFault is the acceptance property: a regression
// in one family or league produces a violation whose message names it, and
// an axis that only exists on one side is reported instead of ignored.
func TestViolationsNameTheAxisAtFault(t *testing.T) {
	base := Snapshot(sampleReport())
	got := Snapshot(sampleReport())
	got["extraction.by_family.roster_transaction.exact"] = Counts{TP: 0, FP: 2, FN: 3}
	got["extraction.by_league.NFL.exact"] = Counts{TP: 1} // new axis
	delete(got, "spans.overall")                          // vanished axis

	vs := Violations(base, got)
	if len(vs) != 3 {
		t.Fatalf("got %d violations, want 3: %+v", len(vs), vs)
	}
	byAxis := map[string]Violation{}
	for _, v := range vs {
		byAxis[v.Axis] = v
	}
	fam, ok := byAxis["extraction.by_family.roster_transaction.exact"]
	if !ok {
		t.Fatalf("family regression not reported: %+v", vs)
	}
	if !strings.Contains(fam.String(), "roster_transaction") {
		t.Errorf("violation message does not name the family: %q", fam.String())
	}
	if !strings.Contains(fam.String(), "baseline tp=1") || !strings.Contains(fam.String(), "actual tp=0") {
		t.Errorf("violation message does not carry both count blocks: %q", fam.String())
	}
	if _, ok := byAxis["extraction.by_league.NFL.exact"]; !ok {
		t.Errorf("new axis not reported: %+v", vs)
	}
	if _, ok := byAxis["spans.overall"]; !ok {
		t.Errorf("vanished axis not reported: %+v", vs)
	}
}

// TestViolationsAreSorted pins the report order: sorted axis keys, so two
// runs over the same inputs print violations in the same order.
func TestViolationsAreSorted(t *testing.T) {
	base := map[string]Counts{"b.one": {TP: 1}, "a.two": {TP: 1}}
	got := map[string]Counts{"b.one": {TP: 2}, "a.two": {TP: 1}}
	vs := Violations(base, got)
	if len(vs) != 1 || vs[0].Axis != "b.one" {
		t.Fatalf("unexpected violations: %+v", vs)
	}
	base2 := map[string]Counts{"z": {TP: 0}, "m": {TP: 0}, "a": {TP: 0}}
	vs2 := Violations(base2, map[string]Counts{})
	for i := 1; i < len(vs2); i++ {
		if vs2[i-1].Axis > vs2[i].Axis {
			t.Fatalf("violations not sorted: %v", vs2)
		}
	}
}

// TestCheckReportsAMissingSplit fails a split the baseline never recorded
// instead of comparing nothing and passing.
func TestCheckReportsAMissingSplit(t *testing.T) {
	b := Baseline{Version: Version, Corpus: "c.json", PerSplit: map[string]map[string]Counts{
		"train": {"extraction.overall.exact": {TP: 1}},
	}}
	if vs := b.Check("dev", map[string]Counts{}); len(vs) != 1 || vs[0].Split != "dev" {
		t.Fatalf("missing split not reported: %+v", vs)
	}
	if vs := b.Check("train", map[string]Counts{"extraction.overall.exact": {TP: 1}}); len(vs) != 0 {
		t.Fatalf("identical axes reported: %+v", vs)
	}
}

// TestBaselineRoundTripIsByteIdentical pins the canonical document form:
// save then load yields the same document, and the bytes are stable.
func TestBaselineRoundTripIsByteIdentical(t *testing.T) {
	b := Build("corpus.json", map[string]eval.Report{"train": sampleReport()})
	if b.Taxonomy != "9.9.9" || b.ConfigSHA != "deadbeef" {
		t.Errorf("document metadata not recorded: %+v", b)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "baseline.json")
	if err := SaveBaseline(path, b); err != nil {
		t.Fatalf("save: %v", err)
	}
	first, err := os.ReadFile(path) // #nosec G304 -- test-local temp file
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if err := SaveBaseline(path, b); err != nil {
		t.Fatalf("re-save: %v", err)
	}
	second, err := os.ReadFile(path) // #nosec G304 -- test-local temp file
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	if string(first) != string(second) {
		t.Fatal("baseline is not byte-stable across saves")
	}
	loaded, err := LoadBaseline(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if len(loaded.PerSplit["train"]) != len(b.PerSplit["train"]) {
		t.Fatalf("round trip lost axes: %d vs %d", len(loaded.PerSplit["train"]), len(b.PerSplit["train"]))
	}
}

// TestLoadBaselineFailsClosed enumerates the documents the gate must refuse:
// an unknown version, a missing corpus, an empty split set and an empty axis
// set. A baseline that cannot be read is a failure, never a pass.
func TestLoadBaselineFailsClosed(t *testing.T) {
	good := Baseline{Version: Version, Corpus: "c.json", PerSplit: map[string]map[string]Counts{
		"train": {"extraction.overall.exact": {TP: 1}},
	}}
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	cases := map[string]string{
		"unknown version": `{"version":"2","corpus":"c.json","splits":{"train":{"a":{"tp":0}}}}`,
		"missing corpus":  `{"version":"1","splits":{"train":{"a":{"tp":0}}}}`,
		"no splits":       `{"version":"1","corpus":"c.json","splits":{}}`,
		"empty axis set":  `{"version":"1","corpus":"c.json","splits":{"train":{}}}`,
		"malformed JSON":  `{`,
	}
	for name, body := range cases {
		if _, err := LoadBaseline(write(name+".json", body)); err == nil {
			t.Errorf("%s: load succeeded, want failure", name)
		}
	}
	if _, err := LoadBaseline(filepath.Join(dir, "absent.json")); err == nil {
		t.Error("absent file: load succeeded, want failure")
	}
	if err := SaveBaseline(filepath.Join(dir, "ok.json"), good); err != nil {
		t.Fatalf("save: %v", err)
	}
	if _, err := LoadBaseline(filepath.Join(dir, "ok.json")); err != nil {
		t.Errorf("good baseline rejected: %v", err)
	}
}
