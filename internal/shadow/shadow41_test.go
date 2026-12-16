package shadow

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"testing"
)

// The fixture the agreement and dispute tests share: three articles of a
// Dolphins corpus. The incumbent keeps the two roster-move articles apart; the
// candidate merges them, which is the ExtraMerge case the acceptance criteria
// exist to catch.
var (
	t41Articles = []string{"a1", "b1", "c1"}
	t41Inc      = map[string]string{"a1": "i:a1", "b1": "i:b1", "c1": "i:c1"}
	t41Cand     = map[string]string{"a1": "c:a1", "b1": "c:a1", "c1": "c:c1"}
)

// t41Compare runs a comparison over the union of both groupings, so a test can
// use any article ids it likes and never has to enumerate them by hand.
func t41Compare(t *testing.T, cfg Config, inc, cand map[string]string) Report {
	t.Helper()
	rep, err := Compare(cfg,
		NewGrouping("incumbent", t41Union(inc, cand), inc),
		NewGrouping("candidate", t41Union(inc, cand), cand))
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	return rep
}

func t41Union(maps ...map[string]string) []string {
	seen := map[string]bool{}
	var out []string
	for _, m := range maps {
		for k := range m {
			if !seen[k] {
				seen[k] = true
				out = append(out, k)
			}
		}
	}
	return out
}

// t41Apart builds a grouping in which every article is its own cluster, and
// t41Together one in which every article shares a single cluster.
func t41Apart(prefix string, ids []string) map[string]string {
	m := make(map[string]string, len(ids))
	for _, id := range ids {
		m[id] = prefix + ":" + id
	}
	return m
}

func t41Together(prefix string, ids []string) map[string]string {
	m := make(map[string]string, len(ids))
	for _, id := range ids {
		m[id] = prefix + ":all"
	}
	return m
}

func t41Rate(t *testing.T, r *float64) float64 {
	t.Helper()
	if r == nil {
		t.Fatal("ratio is nil; expected a measured value")
	}
	return *r
}

func containsReason(reasons []string, want string) bool {
	for _, r := range reasons {
		if strings.HasPrefix(r, want) {
			return true
		}
	}
	return false
}

// TestT41AgreementCountsEveryPair pins the pair enumeration: n articles give
// n(n-1)/2 pairs, and every pair lands in exactly one cell. A comparison that
// silently skipped pairs would report agreement it never measured.
func TestT41AgreementCountsEveryPair(t *testing.T) {
	rep := t41Compare(t, DefaultConfig(), t41Inc, t41Cand)

	if rep.Agreement.Pairs != 3 {
		t.Fatalf("pairs = %d, want 3 (3 articles taken two at a time)", rep.Agreement.Pairs)
	}
	if rep.Agreement.Agreeing+rep.Agreement.Disputing != rep.Agreement.Pairs {
		t.Fatalf("agreeing %d + disputing %d != pairs %d",
			rep.Agreement.Agreeing, rep.Agreement.Disputing, rep.Agreement.Pairs)
	}
	if rep.Agreement.Merging+rep.Agreement.Apart+rep.Agreement.Disputing != rep.Agreement.Pairs {
		t.Fatalf("merging %d + apart %d + disputing %d != pairs %d",
			rep.Agreement.Merging, rep.Agreement.Apart, rep.Agreement.Disputing, rep.Agreement.Pairs)
	}
	if got, want := rep.ExtraMerges+rep.MissedMerges, rep.Agreement.Disputing; got != want {
		t.Fatalf("extra %d + missed %d != disputing %d", got, want, rep.Agreement.Disputing)
	}
	if got, want := t41Rate(t, rep.Agreement.Rate), 2.0/3.0; math.Abs(got-want) > 1e-9 {
		t.Fatalf("rate = %v, want 2/3", got)
	}
}

// TestT41ExtraMergeIsTheFalseMergeRisk pins the asymmetry: the candidate merged
// a pair the incumbent kept apart, and that is an ExtraMerge — never a
// MissedMerge, and never netted against the other kind.
func TestT41ExtraMergeIsTheFalseMergeRisk(t *testing.T) {
	rep := t41Compare(t, DefaultConfig(), t41Inc, t41Cand)

	if rep.ExtraMerges != 1 {
		t.Fatalf("extra merges = %d, want 1", rep.ExtraMerges)
	}
	if rep.MissedMerges != 0 {
		t.Fatalf("missed merges = %d, want 0", rep.MissedMerges)
	}
	if len(rep.Disputes) != 1 {
		t.Fatalf("disputes = %d, want 1", len(rep.Disputes))
	}
	d := rep.Disputes[0]
	if d.A != "a1" || d.B != "b1" {
		t.Fatalf("dispute pair = (%s,%s), want (a1,b1)", d.A, d.B)
	}
	if d.Kind != ExtraMerge {
		t.Fatalf("dispute kind = %q, want %q", d.Kind, ExtraMerge)
	}
	// The clusters each side assigned are what locates the review.
	if d.IncumbentA != "i:a1" || d.IncumbentB != "i:b1" {
		t.Fatalf("incumbent clusters = (%s,%s), want (i:a1,i:b1)", d.IncumbentA, d.IncumbentB)
	}
	if d.CandidateA != "c:a1" || d.CandidateB != "c:a1" {
		t.Fatalf("candidate clusters = (%s,%s), want (c:a1,c:a1)", d.CandidateA, d.CandidateB)
	}
}

// TestT41MissedMergeIsTheRecallRisk is the mirror: the incumbent merged, the
// candidate kept apart. It is a different kind and must not be counted as an
// extra merge.
func TestT41MissedMergeIsTheRecallRisk(t *testing.T) {
	inc := map[string]string{"a1": "i:ab", "b1": "i:ab", "c1": "i:c1"}
	cand := map[string]string{"a1": "c:a1", "b1": "c:b1", "c1": "c:c1"}
	rep := t41Compare(t, DefaultConfig(), inc, cand)

	if rep.MissedMerges != 1 {
		t.Fatalf("missed merges = %d, want 1", rep.MissedMerges)
	}
	if rep.ExtraMerges != 0 {
		t.Fatalf("extra merges = %d, want 0", rep.ExtraMerges)
	}
	if got := rep.Disputes[0].Kind; got != MissedMerge {
		t.Fatalf("dispute kind = %q, want %q", got, MissedMerge)
	}
}

// TestT41TradingOneForTheOtherIsNotAnImprovement is the reason the two kinds
// are never netted. The candidate recovers the pair the incumbent merged and
// invents a different merge in its place: the totals cancel, but the safety of
// the system got worse, so it must not read as progress.
func TestT41TradingOneForTheOtherIsNotAnImprovement(t *testing.T) {
	inc := map[string]string{"a1": "i:ab", "b1": "i:ab", "c1": "i:c1"}
	cand := map[string]string{"a1": "c:a1", "b1": "c:bc", "c1": "c:bc"}
	rep := t41Compare(t, DefaultConfig(), inc, cand)

	if rep.MissedMerges != 1 {
		t.Fatalf("missed merges = %d, want 1 (a1,b1 split)", rep.MissedMerges)
	}
	if rep.ExtraMerges != 1 {
		t.Fatalf("extra merges = %d, want 1 (b1,c1 fused)", rep.ExtraMerges)
	}
	// Agreement is unchanged from a candidate that did nothing, and both bounds
	// are breached even though the dispute count is the same as a candidate
	// that merely split a story.
	v := DefaultCriteria().Evaluate(rep)
	if v.CutOver {
		t.Fatal("verdict opened the switch for a swapped merge")
	}
	if !containsReason(v.Reasons, "extra_merge") {
		t.Fatalf("verdict reasons lack extra_merge: %v", v.Reasons)
	}
}

// TestT41UnclusteredIsNotAMerge pins a subtle rule: two empty cluster ids are
// not "together". An article an implementation did not cluster is not a story,
// so two implementations that both declined to cluster anything agree — on
// having no stories, not on having one.
func TestT41UnclusteredIsNotAMerge(t *testing.T) {
	empty := map[string]string{"a1": "", "b1": "", "c1": ""}
	rep := t41Compare(t, DefaultConfig(), empty, map[string]string{"a1": "", "b1": "", "c1": ""})

	if rep.Agreement.Merging != 0 {
		t.Fatalf("merging = %d, want 0; empty ids are not a cluster", rep.Agreement.Merging)
	}
	if rep.Agreement.Apart != rep.Agreement.Pairs {
		t.Fatalf("apart = %d, want every pair (%d)", rep.Agreement.Apart, rep.Agreement.Pairs)
	}
	if got := t41Rate(t, rep.Agreement.Rate); got != 1 {
		t.Fatalf("rate = %v, want 1: both implementations agree there is no story", got)
	}
	// And one side clustering everything is then a total false-merge risk.
	one := t41Compare(t, DefaultConfig(), empty, t41Together("c", t41Articles))
	if one.ExtraMerges != 3 {
		t.Fatalf("extra merges = %d, want 3", one.ExtraMerges)
	}
}

// TestT41DroppedArticleIsADispute pins that an article the incumbent clustered
// and the candidate dropped is visible. A missing entry is a real position, not
// an omission the comparison shrugs at.
func TestT41DroppedArticleIsADispute(t *testing.T) {
	inc := map[string]string{"a1": "i:ab", "b1": "i:ab"}
	cand := map[string]string{"a1": "c:a1"} // b1 dropped entirely
	rep := t41Compare(t, DefaultConfig(), inc, cand)

	if rep.Articles != 2 {
		t.Fatalf("articles = %d, want the union of both groupings", rep.Articles)
	}
	if rep.MissedMerges != 1 {
		t.Fatalf("missed merges = %d, want 1 for the dropped article", rep.MissedMerges)
	}
	if got := rep.Disputes[0].CandidateB; got != "" {
		t.Fatalf("candidate cluster for the dropped article = %q, want empty", got)
	}
}

// TestT41EmptyComparisonIsNotPerfectAgreement is the undefined-must-fail rule
// from the release gate applied here: a corpus with one article has no
// comparable pair, so the rate is nil and the switch stays closed.
func TestT41EmptyComparisonIsNotPerfectAgreement(t *testing.T) {
	rep, err := Compare(DefaultConfig(),
		NewGrouping("incumbent", []string{"only"}, map[string]string{"only": "i:only"}),
		NewGrouping("candidate", []string{"only"}, map[string]string{"only": "c:only"}))
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if rep.Agreement.Pairs != 0 {
		t.Fatalf("pairs = %d, want 0", rep.Agreement.Pairs)
	}
	if rep.Agreement.Rate != nil {
		t.Fatalf("rate = %v, want nil: one article has no comparable pair", *rep.Agreement.Rate)
	}
	v := DefaultCriteria().Evaluate(rep)
	if v.CutOver {
		t.Fatal("the switch opened on a comparison with no measurable pair")
	}
	if v.Measured {
		t.Fatal("verdict claims a measurable comparison")
	}
	if !strings.Contains(v.String(), "no measurable pair") {
		t.Fatalf("verdict text = %q, want it to say why", v.String())
	}
}

// TestT41NothingToCompareIsAnError keeps "we cannot tell what we are
// comparing" from being silently reported as agreement.
func TestT41NothingToCompareIsAnError(t *testing.T) {
	if _, err := Compare(DefaultConfig(), Grouping{Implementation: "a"}, Grouping{Implementation: "b"}); err == nil {
		t.Fatal("comparing two empty groupings succeeded")
	}
}

// TestT41ReviewCeilingTruncatesButNeverUndercounts pins that the bound applies
// to the listing only. A truncated comparison still knows the true counts, and
// says it was truncated so the criteria can refuse it.
func TestT41ReviewCeilingTruncatesButNeverUndercounts(t *testing.T) {
	// Six articles, incumbent all apart, candidate all in one cluster: 15 pairs,
	// every one of them an extra merge.
	ids := []string{"a", "b", "c", "d", "e", "f"}
	rep := t41Compare(t, Config{ReviewLimit: 4}, t41Apart("i", ids), t41Together("c", ids))

	if len(rep.Disputes) != 4 {
		t.Fatalf("disputes = %d, want the ceiling of 4", len(rep.Disputes))
	}
	if rep.ExtraMerges != 15 {
		t.Fatalf("extra merges = %d, want 15: the count must stay exact", rep.ExtraMerges)
	}
	if rep.Truncated != 11 {
		t.Fatalf("truncated = %d, want 11 dropped", rep.Truncated)
	}
	v := DefaultCriteria().Evaluate(rep)
	if v.CutOver {
		t.Fatal("the switch opened on a truncated comparison")
	}
	if !containsReason(v.Reasons, "review") {
		t.Fatalf("verdict reasons lack review: %v", v.Reasons)
	}

	// With the ceiling lifted the listing is complete: the review criterion is
	// satisfied and the extra-merge bound is the only one left to refuse it.
	full := t41Compare(t, Config{ReviewLimit: 64}, t41Apart("i", ids), t41Together("c", ids))
	if full.Truncated != 0 || len(full.Disputes) != 15 {
		t.Fatalf("full listing = %d disputes, %d truncated; want 15 and 0", len(full.Disputes), full.Truncated)
	}
	if reasons := DefaultCriteria().Evaluate(full).Reasons; len(reasons) != 2 || !containsReason(reasons, "extra_merge") {
		t.Fatalf("expected an extra-merge refusal and nothing about review: %v", reasons)
	}
}

// TestT41SwitchClosesOnEveryBreach pins that the verdict reports every failed
// criterion at once. A cutover decision needs the whole picture; finding out
// one breach per run wastes a cycle.
func TestT41SwitchClosesOnEveryBreach(t *testing.T) {
	ids := []string{"a", "b", "c", "d"}
	rep := t41Compare(t, Config{ReviewLimit: 2}, t41Apart("i", ids), t41Together("c", ids))

	if rep.ExtraMerges != 6 {
		t.Fatalf("extra merges = %d, want 6 (4 articles, every pair)", rep.ExtraMerges)
	}
	v := DefaultCriteria().Evaluate(rep)
	if v.CutOver {
		t.Fatal("switch opened")
	}
	for _, want := range []string{"agreement", "extra_merge", "review"} {
		if !containsReason(v.Reasons, want) {
			t.Fatalf("reasons lack %q: %v", want, v.Reasons)
		}
	}
	if len(v.Reasons) != 3 {
		t.Fatalf("reasons = %v, want exactly the three breaches", v.Reasons)
	}
	if !strings.Contains(v.String(), "3 acceptance criterion") {
		t.Fatalf("verdict text = %q, want the count", v.String())
	}
}

// TestT41SwitchOpensWhenEveryCriterionIsMet is the other direction: a
// candidate that only splits what the incumbent merged, inside the tolerant
// bound, opens the switch. Without it the refusals above could be vacuous.
func TestT41SwitchOpensWhenEveryCriterionIsMet(t *testing.T) {
	// 15 articles: 105 pairs, so the single allowed missed merge keeps the
	// agreement rate above the minimum. A corpus small enough to make one
	// dispute fatal is a corpus too small to validate a cutover with, which is
	// the behaviour TestT41AgreementMinimumIsStrictOnASmallCorpus pins.
	var ids []string
	for i := 0; i < 15; i++ {
		ids = append(ids, fmt.Sprintf("a%02d", i))
	}
	inc := t41Apart("i", ids)
	inc["a00"] = "i:a00a01" // the incumbent merges exactly one pair
	inc["a01"] = "i:a00a01"
	cand := t41Apart("c", ids)
	rep := t41Compare(t, DefaultConfig(), inc, cand)

	if rep.ExtraMerges != 0 {
		t.Fatalf("extra merges = %d, want 0", rep.ExtraMerges)
	}
	if rep.MissedMerges != 1 {
		t.Fatalf("missed merges = %d, want 1", rep.MissedMerges)
	}
	if got := t41Rate(t, rep.Agreement.Rate); got < DefaultCriteria().AgreementMinimum {
		t.Fatalf("rate = %v, want at least %v", got, DefaultCriteria().AgreementMinimum)
	}
	v := DefaultCriteria().Evaluate(rep)
	if !v.CutOver {
		t.Fatalf("switch closed: %v", v.Reasons)
	}
	if len(v.Reasons) != 0 {
		t.Fatalf("reasons = %v, want none on an open switch", v.Reasons)
	}
	if !v.Measured {
		t.Fatal("verdict claims nothing was measured")
	}
	if !strings.Contains(v.String(), "switch open") {
		t.Fatalf("verdict text = %q, want it to say the switch is open", v.String())
	}
}

// TestT41AgreementMinimumIsStrictOnASmallCorpus pins a deliberate property: the
// agreement bound is a rate, so on a handful of articles a single dispute is
// already fatal. That is the intent — you cannot validate a cutover from four
// articles — and it is why the per-kind maxima, not the rate, carry the fine
// judgement.
func TestT41AgreementMinimumIsStrictOnASmallCorpus(t *testing.T) {
	ids := []string{"a", "b", "c", "d"}
	inc := t41Apart("i", ids)
	cand := t41Apart("c", ids)
	cand["b"] = "c:a" // only the (a,b) pair is merged by the candidate
	rep := t41Compare(t, DefaultConfig(), inc, cand)

	if rep.ExtraMerges != 1 {
		t.Fatalf("extra merges = %d, want 1", rep.ExtraMerges)
	}
	rate := t41Rate(t, rep.Agreement.Rate)
	if math.Abs(rate-5.0/6.0) > 1e-9 {
		t.Fatalf("rate = %v, want 5/6", rate)
	}
	v := DefaultCriteria().Evaluate(rep)
	if v.CutOver {
		t.Fatal("switch opened on a four-article corpus with one dispute")
	}
	if !containsReason(v.Reasons, "agreement") {
		t.Fatalf("reasons lack agreement: %v", v.Reasons)
	}
	// The same disagreement on a corpus large enough for the rate to be
	// meaningful passes the agreement bound and is judged on the merges.
	big := map[string]string{}
	var bigIDs []string
	for i := 0; i < 40; i++ {
		id := fmt.Sprintf("b%02d", i)
		bigIDs = append(bigIDs, id)
		big[id] = "i:" + id
	}
	big["b00"] = "c:b00b01"
	bigCand := t41Apart("c", bigIDs)
	bigCand["b00"] = "c:b00b01"
	wide := t41Compare(t, DefaultConfig(), big, bigCand)
	if got := t41Rate(t, wide.Agreement.Rate); got < DefaultCriteria().AgreementMinimum {
		t.Fatalf("rate on 40 articles = %v, want at least the minimum", got)
	}
}

// TestT41RatiosMatchTheAgreementCells pins the derived ratios and that the
// incumbent is treated as a reference rather than ground truth.
func TestT41RatiosMatchTheAgreementCells(t *testing.T) {
	// a1,b1 are the roster-move pair both implementations merge; c1,d1 are two
	// articles the incumbent keeps apart and the candidate fuses.
	inc := map[string]string{"a1": "i:ab", "b1": "i:ab", "c1": "i:c1", "d1": "i:d1"}
	cand := map[string]string{"a1": "c:ab", "b1": "c:ab", "c1": "c:cd", "d1": "c:cd"}
	rep := t41Compare(t, DefaultConfig(), inc, cand)

	// The cells the ratios come from are the ones the report already carries.
	if rep.Agreement.Merging != 1 || rep.ExtraMerges != 1 || rep.MissedMerges != 0 || rep.Agreement.Apart != 4 {
		t.Fatalf("cells = merging %d extra %d missed %d apart %d, want 1, 1, 0 and 4",
			rep.Agreement.Merging, rep.ExtraMerges, rep.MissedMerges, rep.Agreement.Apart)
	}
	if got, want := rep.Agreement.Merging+rep.ExtraMerges+rep.MissedMerges+rep.Agreement.Apart,
		rep.Agreement.Pairs; got != want {
		t.Fatalf("cells sum to %d, want the %d compared pairs", got, want)
	}
	r := rep.Ratios()
	if got, want := t41Rate(t, r.Precision), 0.5; math.Abs(got-want) > 1e-9 {
		t.Fatalf("precision = %v, want 1/2: one of the candidate's two merges was refused", got)
	}
	if got, want := t41Rate(t, r.Recall), 1.0; math.Abs(got-want) > 1e-9 {
		t.Fatalf("recall = %v, want 1: the candidate kept every merge the incumbent made", got)
	}
	if got, want := t41Rate(t, r.F1), 2.0/3.0; math.Abs(got-want) > 1e-9 {
		t.Fatalf("F1 = %v, want 2/3", got)
	}
}

// TestT41RatiosLeaveUndefinedRatiosNil keeps "no pair of that kind" from
// becoming a fabricated 1.0.
func TestT41RatiosLeaveUndefinedRatiosNil(t *testing.T) {
	rep, err := Compare(DefaultConfig(),
		NewGrouping("incumbent", []string{"only"}, map[string]string{"only": "i:only"}),
		NewGrouping("candidate", []string{"only"}, map[string]string{"only": "c:only"}))
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	r := rep.Ratios()
	if r.Precision != nil || r.Recall != nil || r.F1 != nil {
		t.Fatal("ratios were fabricated for a comparison with no pair")
	}

	// A candidate that merged nothing has an undefined precision, not a zero
	// one: there were no positive predictions to be right about.
	none := t41Compare(t, DefaultConfig(),
		map[string]string{"a1": "i:ab", "b1": "i:ab"},
		map[string]string{"a1": "c:a", "b1": "c:b"})
	if got := none.Ratios(); got.Precision != nil {
		t.Fatalf("precision = %v, want nil when the candidate merged nothing", *got.Precision)
	}
}

// TestT41Determinism pins that a comparison is a function of its inputs. A
// report that cannot be reproduced cannot be reviewed, and the dispute order
// must not depend on map iteration.
func TestT41Determinism(t *testing.T) {
	// Supplied out of order on purpose. The incumbent merges (c1,d1); the
	// candidate merges (a1,b1) instead, so the report holds one dispute of
	// each kind and the order it lists them in is a property of the article set.
	ids := []string{"d1", "a1", "c1", "b1"}
	inc := map[string]string{"a1": "i:a", "b1": "i:b", "c1": "i:cd", "d1": "i:cd"}
	cand := map[string]string{"a1": "c:ab", "b1": "c:ab", "c1": "c:c", "d1": "c:d"}

	var first Report
	for i := 0; i < 12; i++ {
		rep, err := Compare(DefaultConfig(), NewGrouping("incumbent", ids, inc),
			NewGrouping("candidate", ids, cand))
		if err != nil {
			t.Fatalf("Compare: %v", err)
		}
		if i == 0 {
			first = rep
			continue
		}
		a, _ := json.Marshal(first)
		b, _ := json.Marshal(rep)
		if string(a) != string(b) {
			t.Fatalf("run %d differs from the first run:\n%s\n%s", i, a, b)
		}
	}
	// Pairs are enumerated over the sorted id list, so the first dispute is the
	// lowest pair regardless of the order the ids were supplied in.
	if len(first.Disputes) == 0 {
		t.Fatal("no disputes recorded")
	}
	if len(first.Disputes) != 2 {
		t.Fatalf("disputes = %d, want 2: %+v", len(first.Disputes), first.Disputes)
	}
	if got, want := first.Disputes[0].Key(), "a1\x00b1"; got != want {
		t.Fatalf("first dispute key = %q, want %q", got, want)
	}
	if got, want := first.Disputes[1].Key(), "c1\x00d1"; got != want {
		t.Fatalf("second dispute key = %q, want %q", got, want)
	}
	if first.Disputes[0].Kind != ExtraMerge || first.Disputes[1].Kind != MissedMerge {
		t.Fatalf("kinds = %q then %q, want extra then missed", first.Disputes[0].Kind, first.Disputes[1].Kind)
	}
	if first.ExtraMerges != 1 || first.MissedMerges != 1 || first.Agreement.Merging != 0 {
		t.Fatalf("extra %d missed %d merging %d, want 1, 1 and 0",
			first.ExtraMerges, first.MissedMerges, first.Agreement.Merging)
	}
}

// TestT41ReportRoundTrips keeps a stored comparison readable: a shadow report
// is an artefact the consumer persists and reviews later.
func TestT41ReportRoundTrips(t *testing.T) {
	rep := t41Compare(t, Config{CorpusVersion: "2026-12"}, t41Inc, t41Cand)

	b, err := json.Marshal(rep)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var got Report
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if got.ShadowVersion != ShadowVersion || got.CorpusVersion != "2026-12" {
		t.Fatalf("round-tripped header = %q/%q", got.ShadowVersion, got.CorpusVersion)
	}
	if got.Incumbent != "incumbent" || got.Candidate != "candidate" {
		t.Fatalf("round-tripped implementations = %q/%q", got.Incumbent, got.Candidate)
	}
	if got.Agreement.Pairs != rep.Agreement.Pairs || got.ExtraMerges != rep.ExtraMerges {
		t.Fatal("round-tripped counts differ")
	}
	if len(got.Disputes) != len(rep.Disputes) || got.Disputes[0].Kind != rep.Disputes[0].Kind {
		t.Fatalf("round-tripped disputes differ: %+v", got.Disputes)
	}
	back, _ := json.Marshal(got)
	if string(back) != string(b) {
		t.Fatalf("re-encoding differs:\n%s\n%s", back, b)
	}
}

// TestT41SummaryStatesTheVerdictNumbers pins the human view, which must come
// from the same numbers as the JSON.
func TestT41SummaryStatesTheVerdictNumbers(t *testing.T) {
	sum := t41Compare(t, DefaultConfig(), t41Inc, t41Cand).Summary()
	for _, want := range []string{"incumbent", "candidate", "extra      1", "missed     0"} {
		if !strings.Contains(sum, want) {
			t.Fatalf("summary lacks %q:\n%s", want, sum)
		}
	}
}

// TestT41SummarySaysWhenAgreementIsUndefined keeps the empty case honest.
func TestT41SummarySaysWhenAgreementIsUndefined(t *testing.T) {
	rep, err := Compare(DefaultConfig(),
		NewGrouping("incumbent", []string{"only"}, map[string]string{"only": "i:x"}),
		NewGrouping("candidate", []string{"only"}, map[string]string{"only": "c:x"}))
	if err != nil {
		t.Fatalf("Compare: %v", err)
	}
	if !strings.Contains(rep.Summary(), "undefined") {
		t.Fatalf("summary does not admit the comparison is unmeasured:\n%s", rep.Summary())
	}
}

// TestT41ConfigRejectsANegativeCeiling keeps a nonsensical bound from silently
// becoming "record nothing".
func TestT41ConfigRejectsANegativeCeiling(t *testing.T) {
	if err := (Config{ReviewLimit: -1}).Validate(); err == nil {
		t.Fatal("a negative review limit was accepted")
	}
	for _, ok := range []Config{{}, DefaultConfig(), {ReviewLimit: 0}, {ReviewLimit: 1 << 20}} {
		if err := ok.Validate(); err != nil {
			t.Fatalf("valid config %+v rejected: %v", ok, err)
		}
	}
	if _, err := Compare(Config{ReviewLimit: -1},
		NewGrouping("a", []string{"x"}, nil), NewGrouping("b", []string{"x"}, nil)); err == nil {
		t.Fatal("Compare accepted a negative ceiling")
	}
}

// TestT41ZeroCeilingFallsBackToTheDefault pins that 0 means "shipped default",
// not "record nothing": a consumer who leaves the field alone still gets a
// reviewable listing. 130 articles give 8385 pairs, far above the default
// ceiling, so the fallback is observable.
func TestT41ZeroCeilingFallsBackToTheDefault(t *testing.T) {
	var ids []string
	for i := 0; i < 130; i++ {
		ids = append(ids, fmt.Sprintf("x%03d", i))
	}
	rep := t41Compare(t, Config{}, t41Apart("i", ids), t41Together("c", ids))

	if len(rep.Disputes) != DefaultReviewLimit {
		t.Fatalf("disputes = %d, want the default ceiling %d", len(rep.Disputes), DefaultReviewLimit)
	}
	if want := 8385; rep.ExtraMerges != want {
		t.Fatalf("extra merges = %d, want %d: the count stays exact past the ceiling", rep.ExtraMerges, want)
	}
	if trunc := 8385 - DefaultReviewLimit; rep.Truncated != trunc {
		t.Fatalf("truncated = %d, want %d", rep.Truncated, trunc)
	}
}

// TestT41DefaultCriteriaIsAsymmetric pins the shipped bar, so loosening it is a
// deliberate, test-visible decision rather than a quiet edit.
func TestT41DefaultCriteriaIsAsymmetric(t *testing.T) {
	c := DefaultCriteria()
	if c.ExtraMergeMaximum >= c.MissedMergeMaximum {
		t.Fatalf("criteria are symmetric: extra %d, missed %d; the bar must be tighter on extra merges",
			c.ExtraMergeMaximum, c.MissedMergeMaximum)
	}
	if c.AgreementMinimum <= 0 || c.AgreementMinimum > 1 {
		t.Fatalf("agreement minimum = %v, want a rate in (0,1]", c.AgreementMinimum)
	}
	if !c.ReviewLimitIsMet {
		t.Fatal("the shipped criteria accept a truncated listing")
	}
}
