package release

// Release readiness gate (ticket #40).
//
// A tag is a promise. Before v1.0.0 could be tagged, the project had to show
// measured evidence that the pipeline meets documented thresholds — not a
// claim, and not a number invented after the fact.
//
// This file holds that gate: the thresholds, the evaluation, and the violations
// a failing run reports. It is a pure function of a committed evaluation report
// and the threshold table, so it is deterministic, offline and reviewable: the
// thresholds live in source, next to the code they describe, and a change to
// them is a diff a reviewer reads.
//
// Two rules shape the design.
//
// An undefined ratio is a failure, not a pass. eval.Metrics leaves Precision
// nil when the denominator is zero; treating nil as "nothing to complain
// about" would let an empty report satisfy the gate. A metric with no measured
// value cannot meet a minimum.
//
// A threshold names one metric. The gate reports every violation it finds
// rather than stopping at the first, because a release decision needs the whole
// picture: fixing one of five shortfalls and re-running to discover the next
// wastes a cycle.

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/javiyt/gridiron-intelligence/internal/eval"
)

// GateVersion names the threshold table. It moves when a threshold changes, so
// a release records which gate it was judged against.
const GateVersion = "1"

// BaselineName is the committed evaluation report the gate reads.
const BaselineName = "testdata/eval/baseline.json"

// Threshold is one documented minimum a release must meet.
type Threshold struct {
	// Metric names the measured value, as "<section>.<scope>.<ratio>", for
	// example "extraction.overall.exact.precision".
	Metric string `json:"metric"`
	// Minimum is the smallest acceptable value, inclusive.
	Minimum float64 `json:"minimum"`
	// Reason says why this threshold exists. A number without a reason invites
	// being lowered to make a release pass.
	Reason string `json:"reason"`
}

// Thresholds is an ordered threshold table.
type Thresholds []Threshold

// DefaultThresholds returns the evaluation gate for v1.0.0.
//
// Every value here is measured, not aspirational. The extraction and pairwise
// gates are set at 1.0 because the committed corpus is scored exactly: 20 of 20
// gold events, and all 5 positive pairs with no false merges. The clustering
// gate is deliberately lower, at 0.6 recall, because the committed corpus has
// three known missed matches (see CALIBRATION.md); publishing a 1.0 recall gate
// would be a claim the evidence does not support, and lowering the measured
// number to fit a rounder gate would be worse.
func DefaultThresholds() Thresholds {
	return Thresholds{
		// Extraction: the pipeline must find every annotated event, exactly.
		{Metric: "extraction.overall.exact.precision", Minimum: 1.0, Reason: "every extracted event must carry a gold annotation"},
		{Metric: "extraction.overall.exact.recall", Minimum: 1.0, Reason: "no annotated event may be missed"},
		{Metric: "extraction.overall.partial.precision", Minimum: 1.0, Reason: "partial matching must not invent events"},
		{Metric: "extraction.overall.partial.recall", Minimum: 1.0, Reason: "no annotated event may be missed under partial matching"},

		// Pairwise: same-story decisions must be right in both directions.
		{Metric: "pairwise.overall.precision", Minimum: 1.0, Reason: "no pair may be called same-story without a gold match"},
		{Metric: "pairwise.overall.recall", Minimum: 1.0, Reason: "every gold same-story pair must be decided"},

		// Clustering: precision is exact, recall is bounded by the known
		// missed matches in the committed corpus.
		{Metric: "cluster.overall.precision", Minimum: 1.0, Reason: "no cluster may merge two gold-distinct stories"},
		{Metric: "cluster.overall.recall", Minimum: 0.6, Reason: "three missed matches are documented in CALIBRATION.md"},
	}
}

// Violation is one threshold a measured report does not meet.
type Violation struct {
	// Metric is the threshold that failed.
	Metric string `json:"metric"`
	// Minimum is the documented floor.
	Minimum float64 `json:"minimum"`
	// Actual is the measured value. Zero when the metric was not measured.
	Actual float64 `json:"actual"`
	// Measured reports whether the report carried a value at all. A false
	// Actual means the metric was undefined, which fails the gate.
	Measured bool `json:"measured"`
	// Reason is the documented reason the threshold exists.
	Reason string `json:"reason"`
}

// String renders one violation for a human reader.
func (v Violation) String() string {
	if !v.Measured {
		return fmt.Sprintf("%s: not measured, minimum %.3f (%s)", v.Metric, v.Minimum, v.Reason)
	}
	return fmt.Sprintf("%s: %.3f is below the minimum %.3f (%s)", v.Metric, v.Actual, v.Minimum, v.Reason)
}

// GateResult is the outcome of one gate run.
type GateResult struct {
	// GateVersion is the threshold table the run used.
	GateVersion string `json:"gate_version"`
	// Violations lists every threshold the report does not meet, in metric
	// order. An empty list means the gate passed.
	Violations []Violation `json:"violations"`
	// Checked is how many thresholds were evaluated.
	Checked int `json:"checked"`
}

// Passed reports whether the gate is satisfied.
func (g GateResult) Passed() bool { return len(g.Violations) == 0 }

// Evaluate runs a threshold table against an evaluation report. It never
// returns an error for a failing report: a gate that fails is a result, not a
// malfunction. An error means the table or the report could not be read.
func Evaluate(report eval.Report, thresholds Thresholds) (GateResult, error) {
	if len(thresholds) == 0 {
		return GateResult{}, fmt.Errorf("release: the threshold table is empty")
	}
	result := GateResult{GateVersion: GateVersion, Checked: len(thresholds)}
	seen := map[string]bool{}
	for _, th := range thresholds {
		if seen[th.Metric] {
			return GateResult{}, fmt.Errorf("release: threshold %q is listed twice", th.Metric)
		}
		seen[th.Metric] = true
		if th.Minimum <= 0 || th.Minimum > 1 {
			return GateResult{}, fmt.Errorf("release: threshold %q has minimum %v, want a ratio in (0, 1]", th.Metric, th.Minimum)
		}
		if th.Reason == "" {
			return GateResult{}, fmt.Errorf("release: threshold %q states no reason", th.Metric)
		}
		actual, measured, err := lookupMetric(report, th.Metric)
		if err != nil {
			return GateResult{}, err
		}
		if !measured || actual < th.Minimum {
			result.Violations = append(result.Violations, Violation{
				Metric:   th.Metric,
				Minimum:  th.Minimum,
				Actual:   actual,
				Measured: measured,
				Reason:   th.Reason,
			})
		}
	}
	sort.Slice(result.Violations, func(i, j int) bool {
		return result.Violations[i].Metric < result.Violations[j].Metric
	})
	return result, nil
}

// lookupMetric reads one metric out of a report. The metric path is fixed and
// enumerated rather than reflected, so a typo is an error instead of a silent
// zero that would either pass or fail for the wrong reason.
//
// Two shapes exist. Pairwise and clustering metrics are
// "<section>.<scope>.<ratio>". Extraction metrics carry the matching strictness
// as well: "<section>.<scope>.<exact|partial>.<ratio>".
func lookupMetric(r eval.Report, metric string) (float64, bool, error) {
	parts := strings.Split(metric, ".")
	if len(parts) < 3 || len(parts) > 4 {
		return 0, false, fmt.Errorf("release: metric %q is not a metric path", metric)
	}
	section, scope := parts[0], parts[1]
	if scope != "overall" {
		return 0, false, fmt.Errorf("release: metric %q gates only the overall scope", metric)
	}

	switch section {
	case "extraction":
		if len(parts) != 4 {
			return 0, false, fmt.Errorf("release: metric %q must name the exact or partial block", metric)
		}
		block, err := extractionBlock(r, parts[2])
		if err != nil {
			return 0, false, err
		}
		return ratioOfRational(block, parts[3])
	case "pairwise":
		if len(parts) != 3 {
			return 0, false, fmt.Errorf("release: metric %q takes no matching strictness", metric)
		}
		return ratioOfRational(r.Pairwise.Overall.Metrics, parts[2])
	case "cluster":
		if len(parts) != 3 {
			return 0, false, fmt.Errorf("release: metric %q takes no matching strictness", metric)
		}
		return ratioOfRational(r.Cluster.Overall.Metrics, parts[2])
	default:
		return 0, false, fmt.Errorf("release: metric %q names the unknown section %q", metric, section)
	}
}

// extractionBlock picks the exact or partial confusion block.
func extractionBlock(r eval.Report, strictness string) (eval.Metrics, error) {
	switch strictness {
	case "exact":
		return r.Extraction.Overall.Exact, nil
	case "partial":
		return r.Extraction.Overall.Partial, nil
	default:
		return eval.Metrics{}, fmt.Errorf("release: extraction metric names the unknown block %q", strictness)
	}
}

// ratioOfRational reads one ratio out of a confusion block. A nil ratio is
// reported as unmeasured rather than as zero, because an undefined ratio means
// nothing was measured and nothing can meet a minimum.
func ratioOfRational(m eval.Metrics, ratio string) (float64, bool, error) {
	switch ratio {
	case "precision":
		if m.Precision == nil {
			return 0, false, nil
		}
		return *m.Precision, true, nil
	case "recall":
		if m.Recall == nil {
			return 0, false, nil
		}
		return *m.Recall, true, nil
	case "f1":
		if m.F1 == nil {
			return 0, false, nil
		}
		return *m.F1, true, nil
	default:
		return 0, false, fmt.Errorf("release: %q is not a ratio this gate reads", ratio)
	}
}

// ReadBaseline reads a committed evaluation report from a path.
func ReadBaseline(path string) (eval.Report, error) {
	body, err := os.ReadFile(path) // #nosec G304 -- caller-supplied report path
	if err != nil {
		return eval.Report{}, fmt.Errorf("release: reading the evaluation report: %w", err)
	}
	var report eval.Report
	if err := json.Unmarshal(body, &report); err != nil {
		return eval.Report{}, fmt.Errorf("release: decoding the evaluation report: %w", err)
	}
	return report, nil
}

// CheckBaseline runs the default gate against a committed evaluation report.
func CheckBaseline(path string) (GateResult, error) {
	report, err := ReadBaseline(path)
	if err != nil {
		return GateResult{}, err
	}
	return Evaluate(report, DefaultThresholds())
}

// String renders a gate result as the lines a release log should carry.
func (g GateResult) String() string {
	var b strings.Builder
	fmt.Fprintf(&b, "gate         %s (%d thresholds)\n", g.GateVersion, g.Checked)
	if g.Passed() {
		b.WriteString("result       PASS: every threshold is met by the committed report\n")
		return b.String()
	}
	fmt.Fprintf(&b, "result       FAIL: %d of %d thresholds are not met\n", len(g.Violations), g.Checked)
	for _, v := range g.Violations {
		fmt.Fprintf(&b, "  - %s\n", v.String())
	}
	return b.String()
}
