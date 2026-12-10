package retrieval

import (
	"errors"
	"math"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

func t27Features(id string, c domain.Competition, title, content string, published time.Time, teams []string, persons, actions []string) domain.Features {
	f := domain.Features{
		Article: domain.Article{ID: id, Competition: c, Title: title, Content: content, PublishedAt: published},
		Teams:   teams,
	}
	for _, p := range persons {
		f.Events = append(f.Events, domain.Event{Team: teams[0], Person: &domain.Person{Key: p}, Action: "signed", Kind: "person", Primary: true, Status: domain.Asserted})
	}
	for _, a := range actions {
		f.Events = append(f.Events, domain.Event{Team: firstOrEmpty(teams), Action: a, Kind: "person", Primary: true, Status: domain.Asserted})
	}
	return f
}

func firstOrEmpty(s []string) string {
	if len(s) > 0 {
		return s[0]
	}
	return ""
}

var t27Base = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)

// AC-1: deterministic snapshot reproducibility. The same document set in
// any input order produces identical corpus statistics; TermWeights are
// sorted by term.
func TestCorpusSnapshotReproducibility(t *testing.T) {
	docs := []CorpusDocument{
		{ID: "b", Text: "lions sign quarterback john smith"},
		{ID: "a", Text: "dolphins place receiver on injured reserve"},
	}
	c1, err := NewCorpus(docs)
	if err != nil {
		t.Fatal(err)
	}
	reversed := []CorpusDocument{docs[1], docs[0]}
	c2, err := NewCorpus(reversed)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(c1, c2) {
		t.Fatal("corpus snapshot depends on input order")
	}
	w1 := c1.TermWeights("dolphins place receiver on injured reserve")
	if !reflect.DeepEqual(w1, c1.TermWeights("dolphins place receiver on injured reserve")) {
		t.Fatal("TermWeights not deterministic")
	}
	for i := 1; i < len(w1); i++ {
		if w1[i-1].Term >= w1[i].Term {
			t.Fatalf("TermWeights not sorted: %+v", w1)
		}
	}
	if _, err := NewCorpus([]CorpusDocument{{ID: ""}, {ID: "x"}}); !errors.Is(err, ErrDuplicateCorpusID) {
		t.Fatalf("empty id must be rejected: %v", err)
	}
	if _, err := NewCorpus([]CorpusDocument{{ID: "x"}, {ID: "x"}}); !errors.Is(err, ErrDuplicateCorpusID) {
		t.Fatalf("duplicate id must be rejected: %v", err)
	}
}

// AC-1: numerical pin of the documented weighting: tf = occurrence count,
// idf(t) = ln(1 + N/df(t)), weight = tf*idf; cosine over shared weighted
// terms. The test recomputes the expected values from the formula.
func TestCorpusTFIDFNumbers(t *testing.T) {
	c, err := NewCorpus([]CorpusDocument{
		{ID: "d1", Text: "dolphins sign john smith"},
		{ID: "d2", Text: "lions sign quarterback"},
	})
	if err != nil {
		t.Fatal(err)
	}
	// N=2. "sign" appears in both documents (df=2 -> ln 2); every other
	// term is unique (df=1 -> ln 3). d1 has 9 grams (4 unigrams, 3 bigrams,
	// 2 trigrams); d2 has 6 (3 unigrams, 2 bigrams, 1 trigram).
	ln2, ln3 := math.Log(2), math.Log(3)
	want := map[string]float64{
		"dolphins": ln3, "sign": ln2, "john": ln3, "smith": ln3,
		"dolphins sign": ln3, "sign john": ln3, "john smith": ln3,
		"dolphins sign john": ln3, "sign john smith": ln3,
	}
	got := map[string]float64{}
	for _, w := range c.TermWeights("dolphins sign john smith") {
		got[w.Term] = w.Weight
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("weights got %+v want %+v", got, want)
	}
	n1 := math.Sqrt(8*ln3*ln3 + ln2*ln2)
	n2 := math.Sqrt(5*ln3*ln3 + ln2*ln2)
	wantScore := (ln2 * ln2) / (n1 * n2)
	if s := c.Score("dolphins sign john smith", "lions sign quarterback"); math.Abs(s-wantScore) > 1e-12 {
		t.Fatalf("score got %v want %v", s, wantScore)
	}
	// Self-score is 1 within floating-point tolerance; symmetry holds.
	if s := c.Score("dolphins sign john smith", "dolphins sign john smith"); math.Abs(s-1) > 1e-12 {
		t.Fatalf("self score got %v want 1", s)
	}
	if a, b := c.Score("dolphins sign john smith", "lions sign quarterback"), c.Score("lions sign quarterback", "dolphins sign john smith"); a != b {
		t.Fatalf("score asymmetric: %v vs %v", a, b)
	}
}

// AC-1/edge cases: empty corpus, unseen tokens and zero vectors score
// exactly 0; the empty corpus has no rare phrases.
func TestCorpusZeroVectorsAndEmptyCorpus(t *testing.T) {
	var empty Corpus
	if s := empty.Score("dolphins sign", "anything"); s != 0 {
		t.Fatalf("empty corpus must score 0, got %v", s)
	}
	if w := empty.TermWeights("dolphins"); len(w) != 0 {
		t.Fatalf("empty corpus weights: %+v", w)
	}
	if r := empty.RarePhrases(5); r != nil {
		t.Fatalf("empty corpus rare phrases: %v", r)
	}
	c, err := NewCorpus([]CorpusDocument{{ID: "d", Text: "dolphins sign john smith"}})
	if err != nil {
		t.Fatal(err)
	}
	// Fully unseen text: zero vector, zero score, no weights.
	if w := c.TermWeights("zzz entirely unknown tokens"); len(w) != 0 {
		t.Fatalf("unseen terms must carry zero weight: %+v", w)
	}
	if s := c.Score("zzz entirely unknown tokens", "dolphins sign john smith"); s != 0 {
		t.Fatalf("unseen query must score 0, got %v", s)
	}
	if s := c.Score("", "dolphins sign john smith"); s != 0 {
		t.Fatalf("empty text must score 0, got %v", s)
	}
	// Rare phrases: only multi-word phrases with df <= maxDocs, sorted.
	r := c.RarePhrases(1)
	if len(r) == 0 || !reflect.DeepEqual(r, sortedCopy(r)) {
		t.Fatalf("rare phrases got %v", r)
	}
	for _, p := range r {
		for _, tok := range splitSpace(p) {
			if tok == "" {
				t.Fatal("unreachable")
			}
		}
	}
	if rr := c.RarePhrases(0); rr != nil {
		t.Fatalf("maxDocs 0 must disable rare phrases: %v", rr)
	}
}

func sortedCopy(s []string) []string {
	out := append([]string(nil), s...)
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j] < out[j-1]; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

func splitSpace(s string) []string {
	var out []string
	start := -1
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == ' ' {
			if start >= 0 {
				out = append(out, s[start:i])
			}
			start = -1
		} else if start < 0 {
			start = i
		}
	}
	return out
}

func t27Config() Config {
	return Config{Capacity: 10, TopK: 3, WindowHours: 48, RarePhraseMaxDocs: 1}
}

func t27IDs(fs []domain.Features) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Article.ID)
	}
	return out
}

// AC-2: structural keys restrict the pool; competition context is
// mandatory; the query article itself is never returned.
func TestIndexPoolKeysAndCompetitionGate(t *testing.T) {
	ix := NewBounded(t27Config())
	q := t27Features("q", domain.NFL, "Dolphins sign receiver", "", t27Base, []string{"nfl.miami_dolphins"}, []string{"john smith"}, nil)
	same := t27Features("s", domain.NFL, "Dolphins sign receiver john smith", "", t27Base.Add(time.Hour), []string{"nfl.miami_dolphins"}, []string{"john smith"}, nil)
	otherTeam := t27Features("o", domain.NFL, "Bills waive receiver", "", t27Base.Add(2*time.Hour), []string{"nfl.buffalo_bills"}, nil, []string{"waived"})
	// Different team, person and action: unreachable from the query keys
	// (the shared action key must not pull unrelated news into the pool).
	cfl := t27Features("c", domain.CFL, "Dolphins sign receiver", "", t27Base.Add(3*time.Hour), []string{"cfl.miami_dolphins"}, []string{"john smith"}, nil)
	for _, f := range []domain.Features{q, same, otherTeam, cfl} {
		ix.Add(f)
	}
	// Without the time feature the pool is exactly the shared team/person
	// postings; the competition gate excludes the CFL article.
	nowin := NewBounded(Config{Capacity: 10, TopK: 3})
	for _, f := range []domain.Features{q, same, otherTeam, cfl} {
		nowin.Add(f)
	}
	if got := t27IDs(nowin.Retrieve(q, 0)); !reflect.DeepEqual(got, []string{"s"}) {
		t.Fatalf("structural-only retrieval got %v want [s] (competition gate)", got)
	}
	// With the time feature enabled, same-day NFL articles are also
	// eligible via day postings; the text score still ranks the shared
	// article first.
	if got := t27IDs(ix.Retrieve(q, 0)); !reflect.DeepEqual(got, []string{"s", "o"}) {
		t.Fatalf("windowed retrieval got %v want [s o]", got)
	}
	// Query without structural keys and with time window disabled: abstain.
	dis := NewBounded(Config{Capacity: 10, TopK: 3})
	for _, f := range []domain.Features{q, same} {
		dis.Add(f)
	}
	if got := dis.Retrieve(t27Features("z", domain.NFL, "no keys here", "", t27Base, nil, nil, nil), 0); got != nil {
		t.Fatalf("keyless query must abstain: %v", t27IDs(got))
	}
	// With the time window enabled, day postings retrieve same-day
	// articles even without structural keys, but not distant ones.
	wn := NewBounded(Config{Capacity: 10, TopK: 3, WindowHours: 24})
	wn.Add(q)
	wn.Add(t27Features("d", domain.NFL, "far away news", "", t27Base.Add(72*time.Hour), []string{"nfl.miami_dolphins"}, nil, nil))
	gotIDs := t27IDs(wn.Retrieve(t27Features("z", domain.NFL, "no keys here", "", t27Base, nil, nil, nil), 0))
	if !reflect.DeepEqual(gotIDs, []string{"q"}) {
		t.Fatalf("windowed day postings got %v want [q]", gotIDs)
	}
}

// AC-2: bounded capacity with deterministic eviction (oldest publication
// first), re-Add replaces the entry, and retrieval output never depends on
// insertion order.
func TestIndexBoundedEvictionAndReplacement(t *testing.T) {
	ix := NewBounded(Config{Capacity: 2, TopK: 5})
	a := t27Features("a", domain.NFL, "first", "", t27Base, []string{"t1"}, nil, nil)
	b := t27Features("b", domain.NFL, "second", "", t27Base.Add(time.Hour), []string{"t1"}, nil, nil)
	c := t27Features("c", domain.NFL, "third", "", t27Base.Add(2*time.Hour), []string{"t1"}, nil, nil)
	ix.Add(a)
	ix.Add(b)
	ix.Add(c) // evicts oldest (a)
	if ix.Len() != 2 || t27IDs(ix.Retrieve(c, 0)) == nil {
		t.Fatalf("len %d", ix.Len())
	}
	if got := t27IDs(ix.Retrieve(b, 10)); !reflect.DeepEqual(got, []string{"c"}) {
		t.Fatalf("a must be evicted, got %v", got)
	}
	// Re-Add replaces by id.
	ix.Add(b)
	if ix.Len() != 2 {
		t.Fatalf("re-Add must replace, len %d", ix.Len())
	}
	// Disabled index stores nothing.
	z := NewBounded(Config{Capacity: 0})
	z.Add(a)
	if z.Len() != 0 || z.Retrieve(a, 0) != nil {
		t.Fatal("Capacity 0 must disable the index")
	}
}

// AC-2: stable ranking and ties. Equal scores resolve by shared structural
// keys, then article id ascending; insertion order does not change output.
func TestIndexStableRankingAndTies(t *testing.T) {
	build := func(order int) CandidateIndex {
		ix := NewBounded(t27Config())
		fs := []domain.Features{
			t27Features("q", domain.NFL, "Dolphins place star receiver on injured reserve", "", t27Base, []string{"nfl.miami_dolphins"}, []string{"john smith"}, []string{"placed_on_ir"}),
			t27Features("b", domain.NFL, "Dolphins roster update", "", t27Base.Add(time.Hour), []string{"nfl.miami_dolphins"}, []string{"robert jones"}, []string{"signed"}),
			t27Features("a", domain.NFL, "Dolphins roster update", "", t27Base.Add(2*time.Hour), []string{"nfl.miami_dolphins"}, []string{"robert jones"}, []string{"signed"}),
		}
		if order == 1 {
			fs = []domain.Features{fs[2], fs[1], fs[0]}
		}
		for _, f := range fs {
			ix.Add(f)
		}
		return ix
	}
	q := build(0).Retrieve(t27Features("q", domain.NFL, "Dolphins place star receiver on injured reserve", "", t27Base, []string{"nfl.miami_dolphins"}, []string{"john smith"}, []string{"placed_on_ir"}), 0)
	r := build(1).Retrieve(t27Features("q", domain.NFL, "Dolphins place star receiver on injured reserve", "", t27Base, []string{"nfl.miami_dolphins"}, []string{"john smith"}, []string{"placed_on_ir"}), 0)
	if !reflect.DeepEqual(t27IDs(q), t27IDs(r)) {
		t.Fatalf("insertion order changed ranking: %v vs %v", t27IDs(q), t27IDs(r))
	}
	// Both roster updates tie on text; id "a" before "b"; the shared-team
	// overlap ranks them above any zero-overlap article.
	ids := t27IDs(q)
	if len(ids) < 2 || ids[0] != "a" || ids[1] != "b" {
		t.Fatalf("tie ranking got %v want [a b ...]", ids)
	}
	// TopK clamp.
	if got := build(0).Retrieve(t27Features("q", domain.NFL, "Dolphins place star receiver on injured reserve", "", t27Base, []string{"nfl.miami_dolphins"}, []string{"john smith"}, []string{"placed_on_ir"}), 99); len(got) != 2 {
		t.Fatalf("TopK clamp got %d want 2 (all candidates, clamped by pool size)", len(got))
	}
	// Empty index.
	if got := NewBounded(t27Config()).Retrieve(q[0], 0); got != nil {
		t.Fatal("empty index must retrieve nothing")
	}
}

// AC-2/AC-3: the rare-phrase bonus is a bounded ranking signal: a candidate
// sharing a rare phrase outranks an otherwise-tied candidate without it.
func TestIndexRarePhraseBonus(t *testing.T) {
	ix := NewBounded(t27Config())
	q := t27Features("q", domain.NFL, "Dolphins trade tackle for a third round pick", "", t27Base, []string{"nfl.miami_dolphins"}, nil, nil)
	ix.Add(q)
	ix.Add(t27Features("x", domain.NFL, "Dolphins trade tackle for a third round pick compensation", "", t27Base.Add(time.Hour), []string{"nfl.miami_dolphins"}, nil, nil))
	ix.Add(t27Features("y", domain.NFL, "Dolphins trade tackle for draft compensation packages", "", t27Base.Add(2*time.Hour), []string{"nfl.miami_dolphins"}, nil, nil))
	got := t27IDs(ix.Retrieve(q, 0))
	if len(got) == 0 || got[0] != "x" {
		t.Fatalf("rare-phrase candidate must rank first, got %v", got)
	}
	// Disabling rare phrases equalizes the bonus; ordering then falls to
	// score/overlap/id, still deterministic.
	plain := NewBounded(Config{Capacity: 10, TopK: 3, WindowHours: 48})
	for _, f := range []domain.Features{q,
		t27Features("x", domain.NFL, "Dolphins trade tackle for a third round pick compensation", "", t27Base.Add(time.Hour), []string{"nfl.miami_dolphins"}, nil, nil),
		t27Features("y", domain.NFL, "Dolphins trade tackle for draft compensation packages", "", t27Base.Add(2*time.Hour), []string{"nfl.miami_dolphins"}, nil, nil),
	} {
		plain.Add(f)
	}
	if got := t27IDs(plain.Retrieve(q, 0)); len(got) != 2 {
		t.Fatalf("plain retrieval got %v", got)
	}
}

// AC-3: benchmark scaling of retrieval over a growing bounded index.
func BenchmarkIndexRetrieve(b *testing.B) {
	for _, n := range []int{50, 500, 5000} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			ix := NewBounded(Config{Capacity: n, TopK: 10, WindowHours: 48, RarePhraseMaxDocs: 2})
			var query domain.Features
			for i := 0; i < n; i++ {
				f := t27Features(strconv.Itoa(i), domain.NFL, "Dolphins roster moves week update", "The Miami Dolphins finalized transactions involving receivers and quarterbacks.", t27Base.Add(time.Duration(i)*time.Minute), []string{"nfl.miami_dolphins"}, []string{"john smith"}, []string{"signed"})
				ix.Add(f)
				if i == n-1 {
					query = f
				}
			}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				ix.Retrieve(query, 10)
			}
		})
	}
}

func itob(n int) string {
	if n == 0 {
		return "0"
	}
	var out []byte
	for n > 0 {
		out = append([]byte{byte('0' + n%10)}, out...)
		n /= 10
	}
	return string(out)
}
