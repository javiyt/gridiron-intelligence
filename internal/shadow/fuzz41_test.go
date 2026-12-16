// Fuzz targets for the shadow-comparison contract (ticket #41).
//
// Each target asserts a promise the package already makes rather than
// discovering new behaviour: the cells of a report always account for every
// compared pair, a ratio is never fabricated for an empty denominator, the
// dispute listing is bounded and never contradicts its own counts, and a
// comparison is reproducible. Those are the properties a consumer's rollout
// decision rests on, so they are checked against inputs no unit test would
// think to write.
//
// Run the bounded smoke variant in CI:
//
//	go test ./internal/shadow -run '^$' -fuzz FuzzShadowCompare -fuzztime 20s
//
// Failing inputs are written by the go tool to testdata/fuzz/<FuzzName>/ and
// become permanent regression seeds.
package shadow_test

import (
	"math"
	"reflect"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/shadow"
)

// t41MaxFuzzSpec bounds the specification text of every target in this file, so
// a fuzzing run cannot turn the quadratic comparison into an
// input-amplification test.
const t41MaxFuzzSpec = 4096

// t41Grouping builds a grouping from a whitespace-separated list of
// "article=cluster" tokens. A bare article id means unclustered, which is a
// real position rather than a missing entry, so a fuzz input can express a
// split without having to invent a sentinel.
func t41Grouping(implementation, spec string) shadow.Grouping {
	ids := map[string]bool{}
	clusterOf := map[string]string{}
	for _, tok := range strings.Fields(spec) {
		id, cluster, found := strings.Cut(tok, "=")
		if id == "" {
			continue
		}
		ids[id] = true
		if found {
			clusterOf[id] = cluster
		}
	}
	list := make([]string, 0, len(ids))
	for id := range ids {
		list = append(list, id)
	}
	return shadow.NewGrouping(implementation, list, clusterOf)
}

// t41SeedSpecs are the seed corpus: the empty case, an agreement, a fusion, a
// split, an unclustered article on one side only, and a corpus whose two
// groupings share no article at all.
var t41SeedSpecs = []struct{ inc, cand string }{
	{"", ""},
	{"a=1 b=1", "a=1 b=1"},
	{"a=1 b=2", "a=1 b=1"},
	{"a=1 b=1", "a=1 b=2"},
	{"a=1 b=2", "a=1 b"},
	{"a b", "a b"},
	{"a=1", "b=1"},
	{"", "a=1 b=1 c=1"},
	{"a=1 b=1 c=2", "a=1 b=2 c=2 d=1"},
	{"=1 a= b=1", "a=1"},
	{"a b c d e f g h", "a=b=c=d=e=f=g=h=1"},
}

// FuzzShadowCompare asserts the accounting contract of a comparison over
// arbitrary groupings: no panic, exact cells, a bounded listing that never
// contradicts the counts, and reproducibility.
func FuzzShadowCompare(f *testing.F) {
	for _, seed := range t41SeedSpecs {
		f.Add(seed.inc, seed.cand)
	}
	// A deliberately lopsided corpus: one grouping clustered, the other not at
	// all, which is the case a union-based comparison exists to catch.
	f.Add("a=1 b=1 c=1 d=1", "a b c d")
	f.Add("a=1 b=1", "a=1 b=1 c=1 d=1 e=1")

	f.Fuzz(func(t *testing.T, incSpec, candSpec string) {
		if len(incSpec) > t41MaxFuzzSpec || len(candSpec) > t41MaxFuzzSpec {
			t.Skipf("input exceeds the fuzz bound (%d/%d bytes)", len(incSpec), len(candSpec))
		}
		inc := t41Grouping("incumbent", incSpec)
		cand := t41Grouping("candidate", candSpec)

		if len(inc.ClusterOf) == 0 && len(cand.ClusterOf) == 0 {
			// Nothing to compare is an error, not a clean report: a caller that
			// cannot say what it compared must not read an empty report as an
			// empty result. One side being empty is different and legitimate —
			// "this implementation published no stories" is a real position,
			// and the union still gives a well-defined comparison.
			if _, err := shadow.Compare(shadow.DefaultConfig(), inc, cand); err == nil {
				t.Fatal("two empty groupings compared without error")
			}
			return
		}

		rep, err := shadow.Compare(shadow.DefaultConfig(), inc, cand)
		if err != nil {
			t.Fatalf("compare: %v", err)
		}

		// The cells account for every pair, and nothing is counted twice.
		sum := rep.Agreement.Merging + rep.Agreement.Apart + rep.ExtraMerges + rep.MissedMerges
		if sum != rep.Agreement.Pairs {
			t.Fatalf("cells %d+%d+%d+%d = %d, want %d pairs",
				rep.Agreement.Merging, rep.Agreement.Apart, rep.ExtraMerges, rep.MissedMerges,
				sum, rep.Agreement.Pairs)
		}
		// A negative count would mean a pair was deducted twice.
		if rep.Agreement.Agreeing+rep.Agreement.Disputing != rep.Agreement.Pairs {
			t.Fatalf("agreeing %d + disputing %d != %d pairs",
				rep.Agreement.Agreeing, rep.Agreement.Disputing, rep.Agreement.Pairs)
		}
		// An extra or missed merge is by definition a disagreement.
		if rep.ExtraMerges+rep.MissedMerges > rep.Agreement.Disputing {
			t.Fatalf("%d disputes counted but only %d are disagreements",
				rep.ExtraMerges+rep.MissedMerges, rep.Agreement.Disputing)
		}
		// The rate agrees with the cells, or is absent when there are no pairs.
		if rep.Agreement.Pairs == 0 {
			if rep.Agreement.Rate != nil {
				t.Fatal("an agreement rate was fabricated for an empty corpus")
			}
		} else if rep.Agreement.Rate == nil {
			t.Fatal("no agreement rate for a non-empty corpus")
		} else if math.IsNaN(*rep.Agreement.Rate) || *rep.Agreement.Rate < 0 || *rep.Agreement.Rate > 1 {
			t.Fatalf("agreement rate %v is not in [0,1]", *rep.Agreement.Rate)
		}

		// The listing is bounded and consistent with the counts.
		limit := shadow.DefaultConfig().ReviewLimit
		if len(rep.Disputes) > limit {
			t.Fatalf("listed %d disputes above the limit of %d", len(rep.Disputes), limit)
		}
		if want := rep.ExtraMerges + rep.MissedMerges; len(rep.Disputes)+rep.Truncated != want {
			t.Fatalf("listed %d + truncated %d != %d disputes",
				len(rep.Disputes), rep.Truncated, want)
		}
		seen := map[string]bool{}
		for _, d := range rep.Disputes {
			switch d.Kind {
			case shadow.ExtraMerge, shadow.MissedMerge:
			default:
				t.Fatalf("unknown dispute kind %q", d.Kind)
			}
			if d.A == "" || d.B == "" {
				t.Fatalf("dispute has no articles: %+v", d)
			}
			if d.A >= d.B {
				t.Fatalf("dispute %s/%s is not in sorted order", d.A, d.B)
			}
			if seen[d.Key()] {
				t.Fatalf("dispute %s listed twice", d.Key())
			}
			seen[d.Key()] = true
		}

		// The verdict is derived, never a second opinion: it may only refuse.
		v := shadow.DefaultCriteria().Evaluate(rep)
		if v.CutOver && len(v.Reasons) != 0 {
			t.Fatalf("an accepted cutover carries reasons: %v", v.Reasons)
		}
		if !v.CutOver && len(v.Reasons) == 0 {
			t.Fatal("a refused cutover gave no reason")
		}

		// Reproducibility: the same two groupings, built again from the same
		// specification, produce a byte-identical report.
		again, err := shadow.Compare(shadow.DefaultConfig(),
			t41Grouping("incumbent", incSpec), t41Grouping("candidate", candSpec))
		if err != nil {
			t.Fatalf("re-compare: %v", err)
		}
		if !reflect.DeepEqual(again, rep) {
			t.Fatal("the same two groupings produced different reports")
		}
	})
}

// FuzzShadowTruncation asserts that bounding the dispute listing changes only
// the listing: the counts a rollout decision is made on stay exact however
// small the ceiling is, and an unset ceiling is the default rather than a
// silently empty listing.
func FuzzShadowTruncation(f *testing.F) {
	for _, seed := range t41SeedSpecs {
		f.Add(seed.inc, seed.cand, 1, 3, 64)
	}
	f.Fuzz(func(t *testing.T, incSpec, candSpec string, a, b, c int) {
		if len(incSpec) > t41MaxFuzzSpec || len(candSpec) > t41MaxFuzzSpec {
			t.Skipf("input exceeds the fuzz bound (%d/%d bytes)", len(incSpec), len(candSpec))
		}
		inc := t41Grouping("incumbent", incSpec)
		cand := t41Grouping("candidate", candSpec)
		if len(inc.ClusterOf) == 0 && len(cand.ClusterOf) == 0 {
			return
		}
		// Clamp the supplied ceilings into a usable range. Zero is not a
		// ceiling: it means "unset", and an unset ceiling is the documented
		// default rather than a listing that silently records nothing.
		limit := func(n int) int {
			if n <= 0 {
				return shadow.DefaultReviewLimit
			}
			if n > 64 {
				return 64
			}
			return n
		}

		// An effectively unbounded report, against which every bounded one is
		// checked.
		full, err := shadow.Compare(shadow.Config{ReviewLimit: limit(c)}, inc, cand)
		if err != nil {
			t.Fatalf("compare: %v", err)
		}
		tight, err := shadow.Compare(shadow.Config{ReviewLimit: limit(a)}, inc, cand)
		if err != nil {
			t.Fatalf("compare: %v", err)
		}
		// Agreement carries a *float64 rate, so it is compared field by
		// field: comparing the structs would compare the pointers, which are
		// distinct allocations even for identical values.
		if full.Agreement.Pairs != tight.Agreement.Pairs ||
			full.Agreement.Agreeing != tight.Agreement.Agreeing ||
			full.Agreement.Disputing != tight.Agreement.Disputing ||
			full.Agreement.Merging != tight.Agreement.Merging ||
			full.Agreement.Apart != tight.Agreement.Apart ||
			full.ExtraMerges != tight.ExtraMerges || full.MissedMerges != tight.MissedMerges {
			t.Fatal("tightening the ceiling changed the counts")
		}
		if !t41SameRate(full.Agreement.Rate, tight.Agreement.Rate) {
			t.Fatal("tightening the ceiling changed the agreement rate")
		}
		if len(tight.Disputes) > limit(a) {
			t.Fatalf("listed %d disputes above the ceiling of %d", len(tight.Disputes), limit(a))
		}
		want := full.ExtraMerges + full.MissedMerges
		if len(tight.Disputes)+tight.Truncated != want {
			t.Fatalf("listed %d + truncated %d != %d disputes",
				len(tight.Disputes), tight.Truncated, want)
		}

		// A tighter ceiling never lists more than a looser one.
		loose, err := shadow.Compare(shadow.Config{ReviewLimit: limit(b)}, inc, cand)
		if err != nil {
			t.Fatalf("compare: %v", err)
		}
		if limit(a) <= limit(b) && len(tight.Disputes) > len(loose.Disputes) {
			t.Fatalf("a ceiling of %d listed more than a ceiling of %d", limit(a), limit(b))
		}

		// An unset ceiling is the default, in counts and in listing length.
		unset, err := shadow.Compare(shadow.Config{}, inc, cand)
		if err != nil {
			t.Fatalf("compare: %v", err)
		}
		def, err := shadow.Compare(shadow.DefaultConfig(), inc, cand)
		if err != nil {
			t.Fatalf("compare default: %v", err)
		}
		if !reflect.DeepEqual(unset, def) {
			t.Fatal("an unset review limit is not the documented default")
		}

		// And a negative ceiling is refused rather than clamped: silently
		// turning it into a default would hide a caller's mistake.
		if _, err := shadow.Compare(shadow.Config{ReviewLimit: -1}, inc, cand); err == nil {
			t.Fatal("a negative review limit was accepted")
		}
	})
}

// t41SameRate compares two nilable ratios by value.
func t41SameRate(a, b *float64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
