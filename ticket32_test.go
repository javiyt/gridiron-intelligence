package gridironintelligence

// Ticket #32: evaluation CLI quality metrics. These tests run the real
// pipeline over the shipped labeled corpus, verify the metric definitions
// against hand-checkable recomputation, verify held-out split separation
// and pin the reproducible baseline report (testdata/eval/baseline.json).

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/diagnostics"
	"github.com/javiyt/gridiron-intelligence/internal/eval"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/taxonomy"
)

func t32Input(t *testing.T, split string) eval.Input {
	t.Helper()
	c, feats := t31Setup(t)
	in := eval.Input{
		Corpus:      c,
		Config:      DefaultConfig(),
		Extracted:   map[string][]Event{},
		Decisions:   map[string]Decision{},
		Clusters:    map[string]string{},
		Diagnostics: map[string][]diagnostics.Diagnostic{},
		Split:       split,
		TaxVersion:  taxonomy.Version,
	}
	for _, a := range c.Articles {
		in.Extracted[a.ID] = feats[a.ID].Events
		in.Diagnostics[a.ID] = feats[a.ID].Diagnostics
	}
	for _, p := range c.Pairs {
		m := t31Eng.Match(feats[p.A], feats[p.B])
		in.Decisions[eval.PairKey(p.A, p.B)] = m.Decision
	}
	fs := make([]Features, 0, len(c.Articles))
	for _, a := range c.Articles {
		fs = append(fs, feats[a.ID])
	}
	g := t31Eng.Group(fs)
	for _, c := range g.Clusters {
		for _, mem := range c.Members {
			in.Clusters[mem.ArticleID] = c.ID
		}
	}
	return in
}

// The report reproduces hand-checkable counts derived directly from the
// corpus annotations: extraction true positives equal the annotated events
// (the pipeline extracts every annotated event exactly — pinned in
// ticket #31 tests), and pairwise true positives equal the positive pairs
// the pipeline decides same-story for.
func TestT32BaselineMatchesHandRecount(t *testing.T) {
	c, _ := t31Setup(t)
	rep := eval.Evaluate(t32Input(t, "all"))

	goldEvents := 0
	families := map[string]int{}
	for _, a := range c.Articles {
		goldEvents += len(a.Annotation.Events)
		families[a.Annotation.Family] += len(a.Annotation.Events)
	}
	if rep.Extraction.Overall.Exact.TP != goldEvents || rep.Extraction.Overall.Exact.FN != 0 {
		t.Fatalf("extraction TP/FN vs hand count: got %d/%d, annotated=%d", rep.Extraction.Overall.Exact.TP, rep.Extraction.Overall.Exact.FN, goldEvents)
	}
	for fam, n := range families {
		got := rep.Extraction.ByFamily[fam].Exact
		if got.TP != n {
			t.Fatalf("family %s: TP=%d annotated=%d", fam, got.TP, n)
		}
	}
	posPairs := 0
	for _, p := range c.Pairs {
		if p.Label == evalcorpus.LabelPositive {
			posPairs++
		}
	}
	pw := rep.Pairwise.Overall
	if pw.TP+pw.FN != posPairs {
		t.Fatalf("pairwise TP+FN=%d must equal positive pairs=%d", pw.TP+pw.FN, posPairs)
	}
	if pw.TP != posPairs || pw.FP != 0 || pw.FN != 0 {
		t.Fatalf("pipeline should decide all positive pairs same-story without false positives: %+v", pw)
	}
}

// The pinned baseline report is byte-reproducible from the shipped corpus
// and records the corpus, fingerprint, taxonomy and configuration versions.
func TestT32BaselinePinnedAndVersioned(t *testing.T) {
	c, _ := t31Setup(t)
	rep := eval.Evaluate(t32Input(t, "all"))
	got, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile("testdata/eval/baseline.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(got)+"\n" != string(want) {
		t.Fatalf("report does not match pinned baseline; regenerate testdata/eval/baseline.json\ngot:\n%s\nwant:\n%s", got, want)
	}
	if rep.Meta.CorpusVersion != c.Version || rep.Meta.TaxonomyVersion != taxonomy.Version || rep.Meta.FingerprintVersion != FingerprintVersion() || rep.Meta.ConfigSHA256 == "" || rep.Meta.Split != "all" {
		t.Fatalf("versions not recorded: %+v", rep.Meta)
	}
}

// Held-out evaluation stays separate from tuning: a test-split report
// never includes test-split stories and can differ from the full report.
func TestT32HeldOutSeparation(t *testing.T) {
	_, _ = t31Setup(t)
	full := eval.Evaluate(t32Input(t, "all"))
	test := eval.Evaluate(t32Input(t, "test"))
	if test.Meta.Split != "test" {
		t.Fatalf("split not recorded: %q", test.Meta.Split)
	}
	// TP+FP+FN over pairwise must shrink relative to the full run, and
	// the test run must strictly evaluate a subset of pairs.
	if full.Pairwise.Overall.TP+full.Pairwise.Overall.FP+full.Pairwise.Overall.FN+full.Pairwise.Overall.TN <= test.Pairwise.Overall.TP+test.Pairwise.Overall.FP+test.Pairwise.Overall.FN+test.Pairwise.Overall.TN {
		t.Fatalf("test split must evaluate a strict subset: full=%+v test=%+v", full.Pairwise.Overall, test.Pairwise.Overall)
	}
	if test.Pairwise.Overall.TP+test.Pairwise.Overall.FP+test.Pairwise.Overall.FN+test.Pairwise.Overall.TN == 0 {
		t.Fatal("no pairs evaluated in test split")
	}
	// Tuning (train) and held-out (test) never share stories: article
	// counts must add up with dev to the full article count.
	train := eval.Evaluate(t32Input(t, "train"))
	dev := eval.Evaluate(t32Input(t, "dev"))
	if train.Extraction.Overall.Exact.TP+dev.Extraction.Overall.Exact.TP+test.Extraction.Overall.Exact.TP != full.Extraction.Overall.Exact.TP {
		t.Fatal("split extraction counts must partition the full report")
	}
}

// No release thresholds are fabricated: the report carries metrics only.
// The baseline file is the recorded baseline against which future release
// thresholds may be set (ARCHITECTURE.md B10).
func TestT32NoThresholds(t *testing.T) {
	rep := eval.Evaluate(t32Input(t, "all"))
	b, err := json.Marshal(rep)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"threshold", "thresholds", "pass", "fail"} {
		if _, ok := raw[k]; ok {
			t.Fatalf("report must not carry %q keys", k)
		}
	}
}
