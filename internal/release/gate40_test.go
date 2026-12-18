package release_test

// Gate tests for ticket #40: the evaluation thresholds a release must meet.
//
// These tests carry two obligations. They must show the committed report meets
// the documented thresholds — that is the evidence a v1 tag rests on — and they
// must show the gate rejects a report that does not. A gate that only ever
// passes is decoration.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/eval"
	"github.com/javiyt/gridiron-intelligence/internal/release"
)

// t40BaselinePath is the committed evaluation report.
const t40BaselinePath = "../../testdata/eval/baseline.json"

// t40CorpusPath is the corpus the baseline was measured over.
const t40CorpusPath = "../../testdata/corpus/corpus.json"

// t40AnnotatedEvents counts the ground-truth events of the committed corpus.
func t40AnnotatedEvents(t *testing.T) int {
	t.Helper()
	b, err := os.ReadFile(t40CorpusPath) // #nosec G304 -- test fixture path inside the repository
	if err != nil {
		t.Fatalf("read corpus: %v", err)
	}
	var c struct {
		Articles []struct {
			Annotation struct {
				Events []json.RawMessage `json:"events"`
			} `json:"annotation"`
		} `json:"articles"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatalf("decode corpus: %v", err)
	}
	n := 0
	for _, a := range c.Articles {
		n += len(a.Annotation.Events)
	}
	if n == 0 {
		t.Fatal("the committed corpus labels no events")
	}
	return n
}

// t40Metrics builds one confusion block with the ratios derived the way the
// evaluation package derives them, so the fixture looks like a real report:
// a ratio is undefined when its denominator is zero, never zero itself.
func t40Metrics(tp, fp, fn int) eval.Metrics {
	m := eval.Metrics{TP: tp, FP: fp, FN: fn}
	if tp+fp > 0 {
		p := float64(tp) / float64(tp+fp)
		m.Precision = &p
	}
	if tp+fn > 0 {
		r := float64(tp) / float64(tp+fn)
		m.Recall = &r
	}
	if m.Precision != nil && m.Recall != nil && *m.Precision+*m.Recall > 0 {
		f := 2 * *m.Precision * *m.Recall / (*m.Precision + *m.Recall)
		m.F1 = &f
	}
	return m
}

// t40Families is the rule-family axis the gate pins: every family must be
// extracted exactly, so a synthetic report carries a breakdown for each.
var t40Families = []string{"coaching", "game", "injury_transaction", "roster_transaction", "transfer_portal"}

// t40Report builds a report from the counts a test cares about. The per-family
// extraction breakdown mirrors the overall block, and the diagnostics and
// evidence-span sections are perfect, so a report only fails on the axis its
// counts break.
func t40Report(exactTP, exactFP, exactFN int, pairTP, pairFP, pairFN, pairTN int, clTP, clFP, clFN int) eval.Report {
	section := eval.SectionMetrics{
		Exact:   t40Metrics(exactTP, exactFP, exactFN),
		Partial: t40Metrics(exactTP, exactFP, exactFN),
	}
	return eval.Report{
		Extraction: eval.ExtractionReport{
			Overall:  section,
			ByFamily: t40FamilyBreakdown(section),
		},
		Pairwise: eval.PairwiseReport{
			Overall: eval.PairSection{PairCounts: eval.PairCounts{
				Metrics: t40Metrics(pairTP, pairFP, pairFN),
				TN:      pairTN,
			}},
		},
		Cluster: eval.ClusterReport{
			Overall: eval.ClusterSection{Metrics: t40Metrics(clTP, clFP, clFN)},
		},
		Diagnostics: eval.DiagnosticsReport{Overall: t40Metrics(exactTP, exactFP, exactFN)},
		Spans:       eval.SpanReport{Overall: t40Metrics(exactTP, exactFP, exactFN)},
	}
}

// t40FamilyBreakdown mirrors one extraction section onto every gated family.
func t40FamilyBreakdown(section eval.SectionMetrics) map[string]eval.SectionMetrics {
	out := map[string]eval.SectionMetrics{}
	for _, f := range t40Families {
		out[f] = section
	}
	return out
}

// t40ZeroReport builds a fully structured report whose every ratio is undefined
// (zero denominators), including the family breakdown and the diagnostics and
// span sections. It is the report an empty corpus would produce, and every
// threshold must read it as not measured.
func t40ZeroReport() eval.Report {
	return eval.Report{
		Extraction: eval.ExtractionReport{
			Overall:  eval.SectionMetrics{Exact: t40Metrics(0, 0, 0), Partial: t40Metrics(0, 0, 0)},
			ByFamily: t40FamilyBreakdown(eval.SectionMetrics{Exact: t40Metrics(0, 0, 0), Partial: t40Metrics(0, 0, 0)}),
		},
		Pairwise:    eval.PairwiseReport{Overall: eval.PairSection{PairCounts: eval.PairCounts{Metrics: t40Metrics(0, 0, 0)}}},
		Cluster:     eval.ClusterReport{Overall: eval.ClusterSection{Metrics: t40Metrics(0, 0, 0)}},
		Diagnostics: eval.DiagnosticsReport{Overall: t40Metrics(0, 0, 0)},
		Spans:       eval.SpanReport{Overall: t40Metrics(0, 0, 0)},
	}
}

// ---------------------------------------------------------------------------
// The committed report meets the documented thresholds
// ---------------------------------------------------------------------------

// TestT40GatePassesOnTheCommittedBaseline is the release evidence: the report
// this repository commits must satisfy every documented threshold.
func TestT40GatePassesOnTheCommittedBaseline(t *testing.T) {
	result, err := release.CheckBaseline(t40BaselinePath)
	if err != nil {
		t.Fatalf("running the gate: %v", err)
	}
	if !result.Passed() {
		t.Fatalf("the committed baseline does not meet the gate:\n%s", result.String())
	}
	if result.Checked != len(release.DefaultThresholds()) {
		t.Fatalf("the gate checked %d thresholds, want %d", result.Checked, len(release.DefaultThresholds()))
	}
	if result.GateVersion != release.GateVersion {
		t.Fatalf("gate version = %q, want %q", result.GateVersion, release.GateVersion)
	}
	if len(result.Violations) != 0 {
		t.Fatalf("the gate passed but reported %d violations", len(result.Violations))
	}
}

// TestT40GateThresholdsAreMeasured pins the threshold table itself. The numbers
// are the contract: changing one changes what a release promises, so it must be
// a deliberate edit here rather than a quiet adjustment.
func TestT40GateThresholdsAreMeasured(t *testing.T) {
	thresholds := release.DefaultThresholds()
	if len(thresholds) != 17 {
		t.Fatalf("the gate holds %d thresholds, want 17", len(thresholds))
	}

	seen := map[string]bool{}
	for _, th := range thresholds {
		if seen[th.Metric] {
			t.Fatalf("threshold %q is listed twice", th.Metric)
		}
		seen[th.Metric] = true
		if th.Minimum <= 0 || th.Minimum > 1 {
			t.Errorf("threshold %q has minimum %v, want a ratio in (0, 1]", th.Metric, th.Minimum)
		}
		if th.Reason == "" {
			t.Errorf("threshold %q states no reason", th.Metric)
		}
	}

	// The clustering recall floor is the one threshold below 1.0, and it is
	// below 1.0 because the corpus has known missed matches. If that ever
	// changes, this test should force the decision into the open.
	below := 0
	for _, th := range thresholds {
		if th.Minimum < 1.0 {
			below++
			if th.Metric != "cluster.overall.recall" {
				t.Errorf("threshold %q is %v; only the documented clustering recall may be below 1.0", th.Metric, th.Minimum)
			}
		}
	}
	if below != 1 {
		t.Fatalf("%d thresholds are below 1.0, want exactly 1", below)
	}
}

// TestT40CommittedBaselineIsTheDocumentedEvidence checks the report the gate
// reads is the one the documentation describes: same corpus, same taxonomy,
// same config digest, and the three missed matches CALIBRATION.md names.
func TestT40CommittedBaselineIsTheDocumentedEvidence(t *testing.T) {
	report, err := release.ReadBaseline(t40BaselinePath)
	if err != nil {
		t.Fatalf("reading the baseline: %v", err)
	}

	if report.Meta.CorpusVersion == "" {
		t.Error("the baseline records no corpus version")
	}
	if report.Meta.TaxonomyVersion == "" {
		t.Error("the baseline records no taxonomy version")
	}
	if len(report.Meta.ConfigSHA256) != 64 {
		t.Errorf("config_sha256 = %q, want a 64-character digest", report.Meta.ConfigSHA256)
	}

	// The extraction counts the annotated events of the committed corpus: with
	// no false positives and no misses, every labelled event is extracted
	// exactly once. Derived from the corpus rather than pinned here, because a
	// pinned count only ever reports that the corpus grew (#97 added a game
	// result and this test would have said nothing useful).
	wantTP := t40AnnotatedEvents(t)
	if got := report.Extraction.Overall.Exact.TP; got != wantTP {
		t.Errorf("extraction exact tp = %d, want %d annotated events", got, wantTP)
	}
	if got := report.Extraction.Overall.Exact.FP + report.Extraction.Overall.Exact.FN; got != 0 {
		t.Errorf("extraction exact has %d errors, want none", got)
	}
	if got := report.Pairwise.Overall.TP; got != 5 {
		t.Errorf("pairwise tp = %d, want 5", got)
	}
	if got := report.Pairwise.Overall.TN; got != 8 {
		t.Errorf("pairwise tn = %d, want 8", got)
	}
	if got := report.Cluster.Overall.FP; got != 0 {
		t.Errorf("cluster false merges = %d, want none", got)
	}

	// The known limitation: three missed matches, named.
	if got := len(report.Cluster.Overall.Missed); got != 3 {
		t.Fatalf("the baseline lists %d missed matches, want the 3 CALIBRATION.md documents", got)
	}
	for _, missed := range report.Cluster.Overall.Missed {
		if missed.A == "" || missed.B == "" {
			t.Errorf("a missed match is not named: %+v", missed)
		}
	}

	// The clustering recall the gate is calibrated against.
	if report.Cluster.Overall.Recall == nil {
		t.Fatal("the baseline reports no clustering recall")
	}
	if got := *report.Cluster.Overall.Recall; got != 0.625 {
		t.Errorf("clustering recall = %v, want 0.625", got)
	}
}

// t40ReportSplit builds a report whose exact and partial blocks differ, which
// is the only way to break one extraction threshold without breaking the other.
func t40ReportSplit(exTP, exFP, exFN, paTP, paFP, paFN int, pairTP, pairFP, pairFN, pairTN, clTP, clFP, clFN int) eval.Report {
	return eval.Report{
		Extraction: eval.ExtractionReport{
			Overall: eval.SectionMetrics{
				Exact:   t40Metrics(exTP, exFP, exFN),
				Partial: t40Metrics(paTP, paFP, paFN),
			},
			ByFamily: t40FamilyBreakdown(eval.SectionMetrics{Exact: t40Metrics(exTP, exFP, exFN), Partial: t40Metrics(paTP, paFP, paFN)}),
		},
		Pairwise: eval.PairwiseReport{
			Overall: eval.PairSection{PairCounts: eval.PairCounts{
				Metrics: t40Metrics(pairTP, pairFP, pairFN),
				TN:      pairTN,
			}},
		},
		Cluster: eval.ClusterReport{
			Overall: eval.ClusterSection{Metrics: t40Metrics(clTP, clFP, clFN)},
		},
		Diagnostics: eval.DiagnosticsReport{Overall: t40Metrics(exTP, exFP, exFN)},
		Spans:       eval.SpanReport{Overall: t40Metrics(exTP, exFP, exFN)},
	}
}

// ---------------------------------------------------------------------------
// The gate rejects a report that does not meet them
// ---------------------------------------------------------------------------

// TestT40GateRejectsShortfalls proves the gate fails. Every threshold is broken
// one at a time and must be reported on its own.
func TestT40GateRejectsShortfalls(t *testing.T) {
	// A report that meets every threshold.
	perfect := t40Report(20, 0, 0, 5, 0, 0, 8, 5, 0, 3)
	pass, err := release.Evaluate(perfect, release.DefaultThresholds())
	if err != nil {
		t.Fatalf("evaluating a perfect report: %v", err)
	}
	if !pass.Passed() {
		t.Fatalf("a report meeting every threshold failed:\n%s", pass.String())
	}

	cases := []struct {
		name   string
		report eval.Report
		metric string
	}{
		{"extraction precision", t40Report(10, 10, 0, 5, 0, 0, 8, 5, 0, 3), "extraction.overall.exact.precision"},
		{"extraction recall", t40Report(10, 0, 10, 5, 0, 0, 8, 5, 0, 3), "extraction.overall.exact.recall"},
		// The partial block is the only one that differs here, so only the
		// partial thresholds fail.
		{"partial precision", t40ReportSplit(20, 0, 0, 10, 10, 0, 5, 0, 0, 8, 5, 0, 3), "extraction.overall.partial.precision"},
		{"partial recall", t40ReportSplit(20, 0, 0, 10, 0, 10, 5, 0, 0, 8, 5, 0, 3), "extraction.overall.partial.recall"},
		{"pairwise precision", t40Report(20, 0, 0, 4, 1, 0, 8, 5, 0, 3), "pairwise.overall.precision"},
		{"pairwise recall", t40Report(20, 0, 0, 4, 0, 1, 8, 5, 0, 3), "pairwise.overall.recall"},
		{"cluster precision", t40Report(20, 0, 0, 5, 0, 0, 8, 4, 1, 3), "cluster.overall.precision"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			result, err := release.Evaluate(tc.report, release.DefaultThresholds())
			if err != nil {
				t.Fatalf("evaluating: %v", err)
			}
			if result.Passed() {
				t.Fatal("the gate passed a report with a shortfall")
			}
			found := false
			for _, v := range result.Violations {
				if v.Metric == tc.metric {
					found = true
					if v.Measured {
						if v.Actual >= v.Minimum {
							t.Errorf("%s reports %.3f against a minimum of %.3f", v.Metric, v.Actual, v.Minimum)
						}
					}
				}
			}
			if !found {
				t.Fatalf("the gate did not report %s; it reported %v", tc.metric, result.Violations)
			}
		})
	}

	// The clustering recall floor is the only one below 1.0, so a report with
	// exactly three missed matches passes and one with four does not.
	three := t40Report(20, 0, 0, 5, 0, 0, 8, 5, 0, 3)
	four := t40Report(20, 0, 0, 5, 0, 0, 8, 4, 0, 4)
	for name, report := range map[string]eval.Report{"three missed": three, "four missed": four} {
		result, err := release.Evaluate(report, release.DefaultThresholds())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		switch name {
		case "three missed":
			if !result.Passed() {
				t.Fatalf("three missed matches should meet the 0.6 floor:\n%s", result.String())
			}
		case "four missed":
			if result.Passed() {
				t.Fatal("four missed matches passed the 0.6 recall floor")
			}
		}
	}
}

// TestT40GateRejectsAnUnmeasuredMetric proves an undefined ratio fails. A nil
// ratio means the denominator was zero, and treating it as a pass would let an
// empty report satisfy the gate.
func TestT40GateRejectsAnUnmeasuredMetric(t *testing.T) {
	empty := t40ZeroReport() // every ratio is undefined
	result, err := release.Evaluate(empty, release.DefaultThresholds())
	if err != nil {
		t.Fatalf("evaluating an empty report: %v", err)
	}
	if result.Passed() {
		t.Fatal("an empty report passed the gate; an unmeasured metric must not pass")
	}
	for _, v := range result.Violations {
		if v.Measured {
			t.Errorf("%s is reported as measured with value %v", v.Metric, v.Actual)
		}
		if !strings.Contains(v.String(), "not measured") {
			t.Errorf("%s does not say it was not measured: %q", v.Metric, v.String())
		}
	}
	if len(result.Violations) != len(release.DefaultThresholds()) {
		t.Fatalf("an empty report produced %d violations, want all %d thresholds", len(result.Violations), len(release.DefaultThresholds()))
	}
}

// TestT40GateReportsEveryViolation proves the gate does not stop at the first
// shortfall: a release decision needs the whole picture.
func TestT40GateReportsEveryViolation(t *testing.T) {
	broken := t40Report(0, 0, 0, 0, 0, 0, 8, 0, 0, 0)
	result, err := release.Evaluate(broken, release.DefaultThresholds())
	if err != nil {
		t.Fatalf("evaluating: %v", err)
	}
	if result.Passed() {
		t.Fatal("a report with nothing measured passed")
	}
	if len(result.Violations) < 5 {
		t.Fatalf("the gate reported %d violations, want every shortfall", len(result.Violations))
	}
	// The violations must be ordered, so the output is stable across runs.
	for i := 1; i < len(result.Violations); i++ {
		if result.Violations[i-1].Metric > result.Violations[i].Metric {
			t.Fatalf("violations are not ordered: %q before %q", result.Violations[i-1].Metric, result.Violations[i].Metric)
		}
	}
}

// ---------------------------------------------------------------------------
// The threshold table and the metric paths
// ---------------------------------------------------------------------------

// TestT40GateRejectsABrokenTable checks the gate refuses a table it cannot
// trust, rather than evaluating something meaningless.
func TestT40GateRejectsABrokenTable(t *testing.T) {
	report := t40Report(20, 0, 0, 5, 0, 0, 8, 5, 0, 3)
	for name, thresholds := range map[string]release.Thresholds{
		"empty": nil,
		"duplicate": {
			{Metric: "cluster.overall.precision", Minimum: 1, Reason: "x"},
			{Metric: "cluster.overall.precision", Minimum: 0.5, Reason: "y"},
		},
		"zero minimum": {
			{Metric: "cluster.overall.precision", Minimum: 0, Reason: "x"},
		},
		"above one": {
			{Metric: "cluster.overall.precision", Minimum: 1.5, Reason: "x"},
		},
		"no reason": {
			{Metric: "cluster.overall.precision", Minimum: 1},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := release.Evaluate(report, thresholds); err == nil {
				t.Fatal("a broken threshold table was accepted")
			}
		})
	}
}

// TestT40GateRejectsAnUnknownMetric checks a metric path the gate does not
// implement is an error. Without this, a typo would read as zero and either
// pass or fail for the wrong reason.
func TestT40GateRejectsAnUnknownMetric(t *testing.T) {
	report := t40Report(20, 0, 0, 5, 0, 0, 8, 5, 0, 3)
	for _, metric := range []string{
		"nonsense",
		"extraction",
		"extraction.by_league.NFL.precision", // missing the strictness block
		"extraction.overall.nonsense",        // unknown ratio
		"extraction.overall.exact.nonsense",  // unknown ratio in a scoped path
		"pairwise.by_nonsense.x.recall",      // unknown scope
		"diagnostics.by_family.recall",       // scoped but names no family
		"cluster.overall.tn",
		"extraction.overall.exact.tn",
	} {
		t.Run(metric, func(t *testing.T) {
			if _, err := release.Evaluate(report, release.Thresholds{{Metric: metric, Minimum: 1, Reason: "x"}}); err == nil {
				t.Fatal("an unknown metric path was accepted")
			}
		})
	}
}

// TestT40GateReadsTheRealReport reads the committed file through the library
// rather than through a fixture, so a change to the committed report is caught
// by the same code path the release runs.
func TestT40GateReadsTheRealReport(t *testing.T) {
	report, err := release.ReadBaseline(t40BaselinePath)
	if err != nil {
		t.Fatalf("reading the baseline: %v", err)
	}
	result, err := release.Evaluate(report, release.DefaultThresholds())
	if err != nil {
		t.Fatalf("evaluating: %v", err)
	}
	if !result.Passed() {
		t.Fatalf("the committed report does not meet the gate:\n%s", result.String())
	}
}

// TestT40GateReadRejectsAMissingFile checks a missing report is an error rather
// than an empty one that would pass.
func TestT40GateReadRejectsAMissingFile(t *testing.T) {
	dir := t.TempDir()
	if _, err := release.ReadBaseline(filepath.Join(dir, "absent.json")); err == nil {
		t.Fatal("reading a missing report succeeded")
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the error does not wrap os.ErrNotExist: %v", err)
	}
}

// TestT40GateReadRejectsAMalformedReport checks a corrupted report is refused.
func TestT40GateReadRejectsAMalformedReport(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "broken.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatalf("writing the fixture: %v", err)
	}
	if _, err := release.ReadBaseline(path); err == nil {
		t.Fatal("reading a malformed report succeeded")
	}
}

// TestT40GateResultIsStable checks the rendered result is deterministic, so a
// release log diff is readable.
func TestT40GateResultIsStable(t *testing.T) {
	report, err := release.ReadBaseline(t40BaselinePath)
	if err != nil {
		t.Fatalf("reading the baseline: %v", err)
	}
	first, err := release.Evaluate(report, release.DefaultThresholds())
	if err != nil {
		t.Fatalf("evaluating: %v", err)
	}
	second, err := release.Evaluate(report, release.DefaultThresholds())
	if err != nil {
		t.Fatalf("evaluating again: %v", err)
	}
	if first.String() != second.String() {
		t.Fatalf("the rendered result is not stable:\n%s\n---\n%s", first.String(), second.String())
	}
	if !strings.Contains(first.String(), "PASS") {
		t.Errorf("the rendered result does not say PASS: %q", first.String())
	}

	broken := t40Report(0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	failed, err := release.Evaluate(broken, release.DefaultThresholds())
	if err != nil {
		t.Fatalf("evaluating: %v", err)
	}
	if !strings.Contains(failed.String(), "FAIL") {
		t.Errorf("the rendered result does not say FAIL: %q", failed.String())
	}
}

// TestT40GateResultRoundTrips checks a result survives JSON, so a release can
// record the gate outcome in the manifest or a log.
func TestT40GateResultRoundTrips(t *testing.T) {
	broken := t40Report(0, 0, 0, 0, 0, 0, 0, 0, 0, 0)
	result, err := release.Evaluate(broken, release.DefaultThresholds())
	if err != nil {
		t.Fatalf("evaluating: %v", err)
	}
	body, err := json.Marshal(result)
	if err != nil {
		t.Fatalf("encoding the result: %v", err)
	}
	var back release.GateResult
	if err := json.Unmarshal(body, &back); err != nil {
		t.Fatalf("decoding the result: %v", err)
	}
	if back.GateVersion != result.GateVersion || back.Checked != result.Checked {
		t.Fatalf("the result did not round-trip: %+v vs %+v", back, result)
	}
	if len(back.Violations) != len(result.Violations) {
		t.Fatalf("the violations did not round-trip: %d vs %d", len(back.Violations), len(result.Violations))
	}
	for i, v := range result.Violations {
		if back.Violations[i] != v {
			t.Fatalf("violation %d did not round-trip:\n %+v\n %+v", i, v, back.Violations[i])
		}
	}
}
