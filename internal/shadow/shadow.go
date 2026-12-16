// Package shadow implements the side-by-side comparison a consumer runs before
// adopting a new story-clustering path (ticket #41, ARCHITECTURE.md B14).
//
// Shadow mode means two things at once: the incumbent system keeps producing
// the published clustering, and the candidate produces its own clustering of
// the same corpus in parallel without publishing it. This package is the
// comparison step. It takes two groupings of one corpus — article id to
// cluster id — and reports where they agree and where they disagree, so the
// disagreement is a reviewable list rather than a surprise in production.
//
// The asymmetry that drives the whole design:
//
//   - A pair the candidate merged and the incumbent kept apart is an
//     ExtraMerge. It is a false-merge risk: two stories the consumer was
//     showing separately are now one. Wrong merges destroy information the
//     consumer can never recover, because the split is not recorded anywhere
//     after the fact.
//   - A pair the incumbent merged and the candidate kept apart is a
//     MissedMerge. It is a recall risk: the stories stay separate, and the
//     consumer can still merge them by hand.
//
// The two are counted separately and never netted against each other. A
// candidate that trades one missed merge for one extra merge has not improved;
// it has swapped a recoverable mistake for an irreversible one. That is why
// the acceptance criteria have a separate maximum for each kind.
//
// Contract:
//
//   - Pure and deterministic. Compare is a function of its two groupings: the
//     same inputs always produce the same report, byte for byte, with no
//     timestamp and no randomness. A comparison that cannot be reproduced
//     cannot be reviewed.
//   - No I/O. This package reads no file, opens no connection and writes
//     nothing. The consumer persists the report in its own store; the runtime
//     core never sees it (ARCHITECTURE.md A9).
//   - Bounded. Disputes are recorded up to a configured ceiling and the report
//     says how many were dropped, so a large corpus cannot turn into unbounded
//     output. Counts are always exact, even when the listing is truncated.
//   - Undefined is not a pass. When the corpus has no comparable pair, the
//     ratios are nil — never a fabricated 1.0 — and the rollback switch stays
//     off, for the same reason the release gate fails an unmeasured metric.
//
// The package never cuts anything over. It evaluates a documented set of
// criteria and returns a verdict; acting on that verdict, publishing the
// candidate, flipping a switch and persisting the report are all the
// consumer's decisions in the consumer's repository.
package shadow

import (
	"errors"
	"fmt"
	"sort"
	"strconv"

	"github.com/javiyt/gridiron-intelligence/internal/eval"
)

// ShadowVersion names the comparison schema this build implements. It is
// recorded in every report so a stored comparison can be told apart from one
// produced by a different shape of report.
const ShadowVersion = "1"

// DisputeKind classifies one disagreement between the two implementations.
type DisputeKind string

const (
	// ExtraMerge: the candidate placed the pair in one cluster and the
	// incumbent kept them apart. A false-merge risk, and the reason the
	// acceptance criteria bound it separately from MissedMerge.
	ExtraMerge DisputeKind = "extra_merge"

	// MissedMerge: the incumbent placed the pair in one cluster and the
	// candidate kept them apart. A recall risk; recoverable by hand.
	MissedMerge DisputeKind = "missed_merge"
)

// DefaultReviewLimit is the number of disputes a report records before it
// starts dropping them. The counts stay exact when the ceiling is reached; only
// the listing is truncated, and Truncated says so.
const DefaultReviewLimit = 128

// Config bounds one comparison. A non-positive ReviewLimit means the shipped
// default; it is a ceiling on the dispute listing, never on the counts.
type Config struct {
	// ReviewLimit bounds the number of disputes recorded in a report.
	ReviewLimit int `json:"review_limit"`
	// CorpusVersion is a consumer-supplied label for the corpus this
	// comparison ran over. The package never interprets it; it records it so a
	// stored report says which corpus it describes.
	CorpusVersion string `json:"corpus_version,omitempty"`
}

// DefaultConfig returns the shipped comparison policy.
func DefaultConfig() Config { return Config{ReviewLimit: DefaultReviewLimit} }

// Validate reports whether the configuration can produce a comparison.
func (c Config) Validate() error {
	if c.ReviewLimit < 0 {
		return fmt.Errorf("shadow: review_limit: must not be negative")
	}
	return nil
}

// Grouping is one implementation's clustering of one corpus: every article id
// it was given, mapped to the cluster the implementation placed it in. An empty
// cluster id means the implementation did not cluster that article, which is a
// real position and not a missing entry: it is what makes "the candidate split
// a story" observable.
type Grouping struct {
	// Implementation names the clustering being described. It is consumer
	// metadata — the package never interprets it — recorded so a stored
	// report says which two implementations were compared.
	Implementation string `json:"implementation"`
	// ClusterOf maps article id to cluster id. Ids not present are treated
	// as unclustered.
	ClusterOf map[string]string `json:"-"`
}

// NewGrouping returns a grouping for one implementation over the given
// articles. clusterOf may be nil, which means every article is unclustered.
func NewGrouping(implementation string, articles []string, clusterOf map[string]string) Grouping {
	g := Grouping{Implementation: implementation, ClusterOf: make(map[string]string, len(articles))}
	for _, id := range articles {
		g.ClusterOf[id] = clusterOf[id]
	}
	return g
}

// Dispute is one article pair the two implementations placed differently, with
// the cluster each side assigned. The cluster ids are what a reviewer needs:
// they locate the two stories in the incumbent's and the candidate's own
// output, which is where the review happens.
type Dispute struct {
	A string `json:"a"`
	B string `json:"b"`
	// Kind is ExtraMerge or MissedMerge.
	Kind DisputeKind `json:"kind"`
	// IncumbentA and IncumbentB are the cluster ids the incumbent assigned.
	IncumbentA string `json:"incumbent_a"`
	IncumbentB string `json:"incumbent_b"`
	// CandidateA and CandidateB are the cluster ids the candidate assigned.
	CandidateA string `json:"candidate_a"`
	CandidateB string `json:"candidate_b"`
}

// Key is the pair identity, normalized so (a,b) and (b,a) are one dispute.
func (d Dispute) Key() string { return eval.PairKey(d.A, d.B) }

// Agreement is the pair-level agreement between two implementations: how many
// of the comparable pairs they placed identically. Pairs is the number of
// article pairs compared, which is the whole corpus taken two at a time, and
// is exactly Merging + Apart + Disputing.
type Agreement struct {
	Pairs     int `json:"pairs"`
	Agreeing  int `json:"agreeing"`
	Disputing int `json:"disputing"`
	// Merging counts the pairs both implementations placed together. It is the
	// cell the co-membership precision and recall are computed from.
	Merging int `json:"merging"`
	// Apart counts the pairs both implementations kept apart.
	Apart int `json:"apart"`
	// Rate is the fraction of pairs both implementations placed the same
	// way. It is nil when Pairs is 0 — an empty comparison has no agreement,
	// not perfect agreement.
	Rate *float64 `json:"rate"`
}

// Report is the result of one shadow comparison. Every count is exact; only
// the dispute listing is bounded.
type Report struct {
	ShadowVersion string    `json:"shadow_version"`
	CorpusVersion string    `json:"corpus_version"`
	Incumbent     string    `json:"incumbent"`
	Candidate     string    `json:"candidate"`
	Articles      int       `json:"articles"`
	Agreement     Agreement `json:"agreement"`
	ExtraMerges   int       `json:"extra_merges"`
	MissedMerges  int       `json:"missed_merges"`
	Disputes      []Dispute `json:"disputes,omitempty"`
	// Truncated is the number of disputes the ceiling dropped. It is never
	// zero while the counts disagree with the listing length.
	Truncated int `json:"truncated,omitempty"`
}

// ErrNilGrouping is returned when a grouping carries no articles at all.
var ErrNilGrouping = errors.New("shadow: grouping has no articles")

// Compare compares two groupings of one corpus. The article set is the union of
// both, so an article the incumbent clustered and the candidate dropped is a
// dispute rather than an invisible omission.
//
// Compare never fails on content: an empty cluster id, an unknown id or a
// missing implementation name are all usable inputs, because "the incumbent
// merged these and the candidate did not" must stay expressible. It returns
// ErrNilGrouping only when it cannot tell what it is comparing.
func Compare(cfg Config, inc, cand Grouping) (Report, error) {
	if err := cfg.Validate(); err != nil {
		return Report{}, err
	}
	if len(inc.ClusterOf) == 0 && len(cand.ClusterOf) == 0 {
		return Report{}, ErrNilGrouping
	}
	limit := cfg.ReviewLimit
	if limit <= 0 {
		limit = DefaultReviewLimit
	}

	ids := unionOf(inc.ClusterOf, cand.ClusterOf)
	rep := Report{
		ShadowVersion: ShadowVersion,
		CorpusVersion: cfg.CorpusVersion,
		Incumbent:     inc.Implementation,
		Candidate:     cand.Implementation,
		Articles:      len(ids),
	}

	// Pairs are enumerated over the sorted id list, so the dispute order is a
	// function of the article set and never of the input map order.
	agreeing, disputing, merging, apart := 0, 0, 0, 0
	truncated := 0
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			a, b := ids[i], ids[j]
			ia, ib := inc.ClusterOf[a], inc.ClusterOf[b]
			ca, cb := cand.ClusterOf[a], cand.ClusterOf[b]
			incSame, candSame := same(ia, ib), same(ca, cb)
			switch {
			case incSame == candSame:
				agreeing++
				if incSame {
					merging++
				} else {
					apart++
				}
			case candSame && !incSame:
				rep.ExtraMerges++
				disputing++
				truncated = record(&rep, limit, truncated, Dispute{
					A: a, B: b, Kind: ExtraMerge,
					IncumbentA: ia, IncumbentB: ib, CandidateA: ca, CandidateB: cb,
				})
			default:
				rep.MissedMerges++
				disputing++
				truncated = record(&rep, limit, truncated, Dispute{
					A: a, B: b, Kind: MissedMerge,
					IncumbentA: ia, IncumbentB: ib, CandidateA: ca, CandidateB: cb,
				})
			}
		}
	}
	// A single-article corpus has no comparable pair. That is a real result
	// and must not read as perfect agreement.
	pairs := agreeing + disputing
	rep.Agreement = Agreement{
		Pairs: pairs, Agreeing: agreeing, Disputing: disputing, Merging: merging, Apart: apart,
	}
	if pairs > 0 {
		r := float64(agreeing) / float64(pairs)
		rep.Agreement.Rate = &r
	}
	rep.Truncated = truncated
	return rep, nil
}

// record appends one dispute while the ceiling allows, and returns the new
// dropped count.
func record(rep *Report, limit int, dropped int, d Dispute) int {
	if len(rep.Disputes) >= limit {
		return dropped + 1
	}
	rep.Disputes = append(rep.Disputes, d)
	return dropped
}

// same reports whether two cluster ids place an article pair together. An
// empty id is never "together" with anything, including another empty id: an
// unclustered article is not a story.
func same(a, b string) bool { return a != "" && a == b }

// unionOf returns the sorted union of both key sets.
func unionOf(a, b map[string]string) []string {
	seen := make(map[string]bool, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, m := range []map[string]string{a, b} {
		for k := range m {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	sort.Strings(out)
	return out
}

// Criteria is the documented acceptance bar for cutting over. Every bound is a
// maximum on a count or a rate; a criterion the report cannot measure fails
// rather than passes, because an empty corpus is not evidence.
type Criteria struct {
	// AgreementMinimum is the least pair-level agreement with the incumbent.
	// Below it the two implementations are describing different things and the
	// disagreement is too broad to review pair by pair.
	AgreementMinimum float64 `json:"agreement_minimum"`
	// ExtraMergeMaximum is the most pairs the candidate merged that the
	// incumbent kept apart. Bounded tightly: an extra merge is irreversible.
	ExtraMergeMaximum int `json:"extra_merge_maximum"`
	// MissedMergeMaximum is the most pairs the incumbent merged that the
	// candidate kept apart. Bounded loosely: a missed merge stays recoverable.
	MissedMergeMaximum int `json:"missed_merge_maximum"`
	// ReviewLimitIsMet requires the dispute listing to be complete. A
	// truncated comparison has not been reviewed, however good the counts look.
	ReviewLimitIsMet bool `json:"review_limit_is_met"`
}

// DefaultCriteria is the shipped acceptance bar. It is deliberately strict
// about extra merges and deliberately tolerant about missed merges, which is
// the asymmetry this package exists to protect.
func DefaultCriteria() Criteria {
	return Criteria{
		AgreementMinimum:   0.99,
		ExtraMergeMaximum:  0,
		MissedMergeMaximum: 4,
		ReviewLimitIsMet:   true,
	}
}

// Verdict is what the rollback switch decided. It is a recommendation: the
// package never publishes a candidate, never flips a switch and never touches
// the consumer's store.
type Verdict struct {
	// CutOver reports whether every criterion is met.
	CutOver bool `json:"cut_over"`
	// Reasons lists every criterion that failed, sorted, as one line each. An
	// empty slice with CutOver true means the switch is open.
	Reasons []string `json:"reasons,omitempty"`
	// Measured reports whether the comparison had anything to measure. It is
	// false for a corpus with no comparable pair, which keeps the switch off.
	Measured bool `json:"measured"`
}

// String renders the verdict for a human. It is derived from the same fields as
// the JSON, so the two views cannot diverge.
func (v Verdict) String() string {
	if v.CutOver {
		return "switch open: every acceptance criterion is met by the shadow comparison"
	}
	if !v.Measured {
		return "switch closed: the comparison has no measurable pair"
	}
	return "switch closed: " + strconv.Itoa(len(v.Reasons)) + " acceptance criterion(s) not met"
}

// Evaluate applies the criteria to a comparison and returns the verdict the
// rollback switch reads. It reports every failure rather than stopping at the
// first, because a cutover decision needs the whole picture and a reviewer
// should not have to fix one criterion at a time to see the rest.
func (c Criteria) Evaluate(rep Report) Verdict {
	v := Verdict{CutOver: true, Measured: rep.Agreement.Pairs > 0}
	if !v.Measured {
		v.CutOver = false
		v.Reasons = append(v.Reasons, "agreement: no comparable pair; agreement is undefined, not perfect")
		return v
	}
	rate := 0.0
	if rep.Agreement.Rate != nil {
		rate = *rep.Agreement.Rate
	}
	if rate < c.AgreementMinimum {
		v.CutOver = false
		v.Reasons = append(v.Reasons, fmt.Sprintf(
			"agreement: %.4f is below the minimum %.4f (%d of %d pairs disputing)",
			rate, c.AgreementMinimum, rep.Agreement.Disputing, rep.Agreement.Pairs))
	}
	if rep.ExtraMerges > c.ExtraMergeMaximum {
		v.CutOver = false
		v.Reasons = append(v.Reasons, fmt.Sprintf(
			"extra_merge: %d is above the maximum %d; every extra merge must be reviewed and justified",
			rep.ExtraMerges, c.ExtraMergeMaximum))
	}
	if rep.MissedMerges > c.MissedMergeMaximum {
		v.CutOver = false
		v.Reasons = append(v.Reasons, fmt.Sprintf(
			"missed_merge: %d is above the maximum %d",
			rep.MissedMerges, c.MissedMergeMaximum))
	}
	if c.ReviewLimitIsMet && rep.Truncated > 0 {
		v.CutOver = false
		v.Reasons = append(v.Reasons, fmt.Sprintf(
			"review: %d dispute(s) were dropped by the review ceiling; the listing is incomplete",
			rep.Truncated))
	}
	sort.Strings(v.Reasons)
	return v
}

// Ratios holds the derived co-membership ratios of a comparison. A nil ratio
// means undefined — the denominator is zero — never a fabricated value, which
// is the rule the evaluation report and the release gate follow too.
type Ratios struct {
	// Precision is the fraction of the pairs the candidate placed together
	// that the incumbent also placed together.
	Precision *float64 `json:"precision"`
	// Recall is the fraction of the pairs the incumbent placed together that
	// the candidate also placed together.
	Recall *float64 `json:"recall"`
	// F1 is the harmonic mean of the two.
	F1 *float64 `json:"f1"`
}

// Ratios derives the co-membership ratios from the cells the report already
// carries, treating the incumbent as the reference:
//
//	TP  Merging      a pair both implementations placed together
//	FP  ExtraMerges  the candidate placed together, the incumbent kept apart
//	FN  MissedMerges the incumbent placed together, the candidate kept apart
//	TN  Apart        both kept apart
//
// The incumbent is a reference, not ground truth. This says how far apart the
// two implementations are, never which one is right — which is the whole point
// of shadow mode. A gold-labelled corpus answers the other question, and
// internal/eval answers it.
func (r Report) Ratios() Ratios {
	tp, fp, fn := r.Agreement.Merging, r.ExtraMerges, r.MissedMerges
	out := Ratios{}
	if tp+fp > 0 {
		p := float64(tp) / float64(tp+fp)
		out.Precision = &p
	}
	if tp+fn > 0 {
		rec := float64(tp) / float64(tp+fn)
		out.Recall = &rec
	}
	if out.Precision != nil && out.Recall != nil && *out.Precision+*out.Recall > 0 {
		f := 2 * *out.Precision * *out.Recall / (*out.Precision + *out.Recall)
		out.F1 = &f
	}
	return out
}

// Summary renders the report for a human. It is derived from the same numbers
// as the JSON, so the two views can never diverge.
func (r Report) Summary() string {
	out := fmt.Sprintf("shadow comparison %s\n", r.ShadowVersion)
	out += fmt.Sprintf("  incumbent  %s\n", r.Incumbent)
	out += fmt.Sprintf("  candidate  %s\n", r.Candidate)
	out += fmt.Sprintf("  articles   %d\n", r.Articles)
	if r.Agreement.Rate != nil {
		out += fmt.Sprintf("  agreement  %.4f (%d of %d pairs)\n", *r.Agreement.Rate, r.Agreement.Agreeing, r.Agreement.Pairs)
	} else {
		out += "  agreement  undefined (no comparable pair)\n"
	}
	out += fmt.Sprintf("  extra      %d (false-merge risk)\n", r.ExtraMerges)
	out += fmt.Sprintf("  missed     %d (recall risk)\n", r.MissedMerges)
	if r.Truncated > 0 {
		out += fmt.Sprintf("  truncated  %d dispute(s) dropped by the review ceiling\n", r.Truncated)
	}
	return out
}
