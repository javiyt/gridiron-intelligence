package gridironintelligence

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestTicket27... pins the bounded statistical candidate-retrieval layer
// (issue #27): deterministic TF-IDF over an explicit corpus snapshot, the
// pluggable bounded candidate index keyed on team/event/person/time
// features, and the boundary rule that text similarity alone yields review
// candidates, never an automatic event match. Generic headlines and
// lexical false positives are the pinned cases. All tests are offline and
// deterministic; the index is caller-owned and the runtime core is
// unaffected by it.

// t27Index builds a bounded candidate index over the given features.
func t27Index(t *testing.T, fs ...Features) CandidateIndex {
	t.Helper()
	ix := NewBoundedCandidateIndex(CandidateIndexConfig{Capacity: 100, TopK: 10, WindowHours: 48, RarePhraseMaxDocs: 1})
	for _, f := range fs {
		ix.Add(f)
	}
	return ix
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}

func t27Has(fs []Features, id string) bool {
	for _, f := range fs {
		if f.Article.ID == id {
			return true
		}
	}
	return false
}

// AC-3: a generic headline and a specific IR story sharing a team are
// retrieved as review candidates, but Match never turns textual similarity
// into an automatic match: the generic headline has no structured events,
// so the pair can only be candidate or separate.
func TestT27GenericHeadlineIsCandidateOnly(t *testing.T) {
	e := newEngine(t)
	generic := extract(t, e, article("g", NFL, "Dolphins make roster moves", "The Miami Dolphins made several roster moves on Monday."))
	specific := extract(t, e, article("s", NFL, "Dolphins place John Smith on IR", ""))
	for _, ev := range generic.Events {
		if ev.Primary {
			t.Fatalf("generic headline must not create primary events: %+v", ev)
		}
	}
	ix := t27Index(t, generic, specific)
	got := ix.Retrieve(specific, 0)
	if !t27Has(got, "g") {
		t.Fatalf("generic headline must be a retrieval candidate, got %+v", got)
	}
	m := e.Match(generic, specific)
	if m.Decision == SameStory || m.Decision == Duplicate || m.Decision == Related {
		t.Fatalf("text similarity must not merge: %+v", m)
	}
	// The index result set is a function of the entry set, not insertion
	// order.
	ix2 := t27Index(t, specific, generic)
	if !reflect.DeepEqual(t27IDsOf(ix.Retrieve(specific, 0)), t27IDsOf(ix2.Retrieve(specific, 0))) {
		t.Fatal("retrieval depends on insertion order")
	}
}

func t27IDsOf(fs []Features) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Article.ID)
	}
	return out
}

// AC-3: lexical false positive. Same team, high textual overlap, but the
// structured events disagree: the index retrieves the pair, Match keeps
// them separate.
func TestT27LexicalFalsePositiveStaysSeparate(t *testing.T) {
	e := newEngine(t)
	a := extract(t, e, article("a", NFL, "Dolphins sign John Smith", ""))
	b := extract(t, e, article("b", NFL, "Dolphins sign John Smith to a one-year deal", ""))
	c := extract(t, e, article("c", NFL, "Dolphins hire new strength and conditioning coach", ""))
	ix := t27Index(t, a, b, c)
	got := t27IDsOf(ix.Retrieve(a, 0))
	if !contains(got, "b") || !contains(got, "c") {
		t.Fatalf("same-team articles must be retrieved: %v", got)
	}
	// a and b describe the same asserted action, so they legitimately
	// match; the false positive is that retrieval alone must not decide:
	// the decision comes from Match, and the unrelated coaching story
	// (different action) stays separate despite shared team vocabulary.
	if m := e.Match(a, b); m.Decision != SameStory {
		t.Fatalf("structured-compatible pair must match via Match: %+v", m)
	}
	m := e.Match(a, c)
	if m.Decision == SameStory || m.Decision == Related || m.Decision == Duplicate {
		t.Fatalf("lexical false positive must not merge: %+v", m)
	}
	// Same team in unrelated news is ranked but never auto-merged.
	if !contains(got, "c") {
		t.Fatal("unrelated same-team story missing")
	}
}

// AC-1/AC-2: the public corpus snapshot API is deterministic, bounded and
// rejects duplicate ids; unseen tokens and empty corpora score zero.
func TestT27PublicCorpusAPI(t *testing.T) {
	c, err := NewRetrievalCorpus([]RetrievalCorpusDocument{
		{ID: "d1", Text: "Dolphins place John Smith on injured reserve"},
		{ID: "d2", Text: "Lions place gadget player on injured reserve"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if c.Len() != 2 {
		t.Fatalf("len %d", c.Len())
	}
	w := c.TermWeights("Dolphins place John Smith on injured reserve")
	if len(w) == 0 {
		t.Fatal("expected weights")
	}
	for i := 1; i < len(w); i++ {
		if w[i-1].Term >= w[i].Term {
			t.Fatalf("weights not sorted: %+v", w)
		}
		if w[i].Weight <= 0 || math.IsNaN(w[i].Weight) {
			t.Fatalf("bad weight: %+v", w)
		}
	}
	s := c.Score("Dolphins place John Smith on injured reserve", "Lions place gadget player on injured reserve")
	if s <= 0 || s > 1 {
		t.Fatalf("score out of bounds: %v", s)
	}
	if z := c.Score("completely unseen vocabulary zzz", "Dolphins place John Smith"); z != 0 {
		t.Fatalf("unseen tokens must score 0: %v", z)
	}
	if _, err := NewRetrievalCorpus([]RetrievalCorpusDocument{{ID: "x"}, {ID: "x"}}); !errors.Is(err, ErrDuplicateCorpusID) {
		t.Fatalf("duplicate corpus id: %v", err)
	}
	// Rare phrases are multi-word, sorted and bounded by document count.
	r := c.RarePhrases(1)
	if len(r) == 0 {
		t.Fatal("expected rare phrases")
	}
	for _, p := range r {
		if !strings.Contains(p, " ") {
			t.Fatalf("rare phrases must be multi-word: %q", p)
		}
	}
}

// AC-2: the index is optional and bounded: an empty or disabled index
// retrieves nothing, capacity is honored and a keyless query abstains.
func TestT27IndexOptionalAndBounded(t *testing.T) {
	e := newEngine(t)
	a := extract(t, e, article("a", NFL, "Dolphins sign John Smith", ""))
	empty := NewBoundedCandidateIndex(CandidateIndexConfig{Capacity: 10, TopK: 5})
	if got := empty.Retrieve(a, 0); got != nil {
		t.Fatalf("empty index must retrieve nothing: %v", got)
	}
	disabled := NewBoundedCandidateIndex(CandidateIndexConfig{Capacity: 0})
	disabled.Add(a)
	if disabled.Len() != 0 || disabled.Retrieve(a, 0) != nil {
		t.Fatal("Capacity 0 must disable the index")
	}
	ix := t27Index(t, a)
	if ix.Len() != 1 {
		t.Fatalf("len %d", ix.Len())
	}
	// Published far outside the configured window: no structural keys and
	// no time key -> deterministic abstention.
	keyless := Features{Article: Article{ID: "k", Competition: NFL, Title: "unrelated words here", PublishedAt: time.Date(2026, 12, 10, 21, 0, 0, 0, time.UTC)}}
	if got := ix.Retrieve(keyless, 0); got != nil {
		t.Fatalf("keyless query must abstain: %v", t27IDsOf(got))
	}
	// The runtime core is unaffected: extraction and matching behave
	// identically with no index involved (Match never consults it).
	a2 := extract(t, e, article("a2", NFL, "Miami Dolphins sign John Smith", ""))
	if m := e.Match(a, a2); m.Decision != SameStory {
		t.Fatalf("core matching must be index-independent: %+v", m)
	}
}
