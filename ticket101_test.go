package gridironintelligence

// Ticket #101: report corpus metrics through gireval and set release
// thresholds. The acceptance bar is that a deliberate regression in one rule
// family fails the release gate, proved by a negative test rather than by
// inspection. These tests regress a single family's extraction and prove the
// gate both fails and names the exact family threshold that broke — the axis
// that stops a regression in one family from being averaged away by strength
// elsewhere.

import (
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/eval"
	"github.com/javiyt/gridiron-intelligence/internal/release"
)

// TestT101OneFamilyRegressionFailsTheGate is the negative test the ticket asks
// for: the real pipeline runs over the shipped corpus, then one rule family's
// extracted events are deliberately removed, and the gate must fail — on that
// family's own threshold, not merely on the overall one.
func TestT101OneFamilyRegressionFailsTheGate(t *testing.T) {
	in := t32Input(t, "all")

	// The unregressed report must pass, so the failure below is caused by the
	// regression and not by a gate that never passed.
	baseline := eval.Evaluate(in)
	if res, err := release.Evaluate(baseline, release.DefaultThresholds()); err != nil {
		t.Fatalf("running the gate on the baseline: %v", err)
	} else if !res.Passed() {
		t.Fatalf("the unregressed corpus does not meet the gate:\n%s", res.String())
	}

	// The family to regress: the one carrying the most labelled events, so the
	// regression is unambiguous.
	target := familyWithMostGoldEvents(in)
	if target == "" {
		t.Fatal("the corpus has no labelled events to regress")
	}

	// The deliberate regression: drop every extracted event of the target
	// family. The gold annotations are untouched, so the family's extraction
	// recall collapses while the other families are unaffected.
	for _, a := range in.Corpus.Articles {
		if a.Annotation.Family == target {
			in.Extracted[a.ID] = nil
		}
	}

	regressed := eval.Evaluate(in)
	res, err := release.Evaluate(regressed, release.DefaultThresholds())
	if err != nil {
		t.Fatalf("running the gate on the regressed report: %v", err)
	}
	if res.Passed() {
		t.Fatalf("the gate passed after regressing family %q; a family regression must fail the gate:\n%s", target, res.String())
	}

	// The gate must name the regressed family's own threshold, proving the
	// per-family axis carries the failure rather than the overall one alone.
	want := "extraction.by_family." + target + ".exact.recall"
	found := false
	for _, v := range res.Violations {
		if v.Metric == want {
			found = true
			if v.Actual >= v.Minimum {
				t.Errorf("%s reports %.3f against a minimum of %.3f; the regression did not lower it", v.Metric, v.Actual, v.Minimum)
			}
		}
	}
	if !found {
		t.Fatalf("the gate did not report %s; it reported %v", want, res.Violations)
	}

	// The other families must be unaffected: their thresholds still pass, so the
	// failure is isolated to the regressed family rather than spreading.
	for _, v := range res.Violations {
		if len(v.Metric) > len("extraction.by_family.") && v.Metric != want &&
			startsAfterFamily(v.Metric, target) {
			t.Errorf("the regression touched another family's threshold %q", v.Metric)
		}
	}
}

// TestT101GateCoversEveryFamilyAndNewAxis pins that the threshold table covers
// each rule family's exact recall and the diagnostics and evidence-span axes,
// so a family can never be silently ungated.
func TestT101GateCoversEveryFamilyAndNewAxis(t *testing.T) {
	metrics := map[string]bool{}
	for _, th := range release.DefaultThresholds() {
		metrics[th.Metric] = true
	}
	for _, f := range t101Families {
		m := "extraction.by_family." + f + ".exact.recall"
		if !metrics[m] {
			t.Errorf("the gate holds no threshold for %s", m)
		}
	}
	for _, m := range []string{
		"diagnostics.overall.precision",
		"diagnostics.overall.recall",
		"spans.overall.precision",
		"spans.overall.recall",
	} {
		if !metrics[m] {
			t.Errorf("the gate holds no threshold for %s", m)
		}
	}
}

var t101Families = []string{"coaching", "game", "injury_transaction", "roster_transaction", "transfer_portal"}

// familyWithMostGoldEvents returns the rule family carrying the most labelled
// events, chosen dynamically so the test tracks the corpus rather than a pinned
// count.
func familyWithMostGoldEvents(in eval.Input) string {
	counts := map[string]int{}
	for _, a := range in.Corpus.Articles {
		counts[a.Annotation.Family] += len(a.Annotation.Events)
	}
	best, bestN := "", 0
	for f, n := range counts {
		if n > bestN {
			best, bestN = f, n
		}
	}
	return best
}

// startsAfterFamily reports whether metric is an extraction family threshold for
// a family other than target.
func startsAfterFamily(metric, target string) bool {
	prefix := "extraction.by_family."
	if len(metric) <= len(prefix) || metric[:len(prefix)] != prefix {
		return false
	}
	rest := metric[len(prefix):]
	for i := 0; i < len(rest); i++ {
		if rest[i] == '.' {
			return rest[:i] != target
		}
	}
	return rest != target
}
