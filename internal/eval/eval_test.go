package eval

import (
	"encoding/json"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/diagnostics"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
)

// TestTicket32... pins the evaluation metric definitions with tiny
// hand-labeled fixtures whose TP/FP/FN are computed by hand: exact vs
// partial annotation matching, pairwise same-story counting where partial
// is never same-story, cluster co-membership with false merges and missed
// matches, zero-denominator cases and reproducibility.

func ev(action, person, team string) domain.Event {
	e := domain.Event{Action: action, Team: team, Status: domain.Asserted, Primary: true}
	e.Person = &domain.Person{Name: person, Key: "person:" + person}
	return e
}

func corpus1() evalcorpus.Corpus {
	return evalcorpus.Corpus{
		Version: evalcorpus.CorpusVersion,
		License: evalcorpus.Policy{Policy: "reconstructed-fixtures", Notes: "synthetic"},
		Articles: []evalcorpus.Article{
			{ID: "a1", Competition: "NFL", StoryID: "s1", Title: "t", Content: "c",
				Source: evalcorpus.Source{Kind: "reconstructed", URL: "https://example.invalid/a1", License: "l", Reconstructed: true},
				Annotation: evalcorpus.Annotation{Family: "transaction", Events: []evalcorpus.Event{
					{Action: "signed", Person: "John Smith", Team: "nfl.miami_dolphins", Competition: "NFL", Status: "asserted"},
					{Action: "waived", Person: "Robert Jones", Team: "nfl.miami_dolphins", Competition: "NFL", Status: "asserted"},
				}}},
			{ID: "a2", Competition: "NFL", StoryID: "s1", Title: "t", Content: "c",
				Source: evalcorpus.Source{Kind: "reconstructed", URL: "https://example.invalid/a2", License: "l", Reconstructed: true},
				Annotation: evalcorpus.Annotation{Family: "transaction", Events: []evalcorpus.Event{
					{Action: "signed", Person: "John Smith", Team: "nfl.miami_dolphins", Competition: "NFL", Status: "asserted"},
				}}},
		},
		Pairs: []evalcorpus.Pair{
			{A: "a1", B: "a2", Label: evalcorpus.LabelPositive, StoryID: "s1"},
		},
	}
}

// Hand computation for corpus1 with predictions:
//
//	a1 extracted: signed John Smith @dolphins (exact TP), waived Robert
//	             Jones @bills (partial-only: team differs, exact FP),
//	             signed Extra Person (exact FP).
//	a2 extracted: signed John Smith @dolphins (exact TP).
//
// Exact:   TP=2, FP=2, FN=1 => P=1/2, R=2/3.
// Partial: TP=3, FP=1 (Extra Person matches nothing under partial too),
//
//	FN=0 => P=3/4, R=1.
//
// Pairwise a1/a2 positive + same_story: TP=1.
// Cluster: a1+a2 same story and same cluster: TP=1.
func TestHandComputedMetrics(t *testing.T) {
	in := Input{
		Corpus: corpus1(),
		Extracted: map[string][]domain.Event{
			"a1": {ev("signed", "John Smith", "nfl.miami_dolphins"), ev("waived", "Robert Jones", "nfl.buffalo_bills"), ev("signed", "Extra Person", "nfl.miami_dolphins")},
			"a2": {ev("signed", "John Smith", "nfl.miami_dolphins")},
		},
		Decisions:  map[string]domain.Decision{PairKey("a1", "a2"): domain.SameStory},
		Clusters:   map[string]string{"a1": "c:a1", "a2": "c:a1"},
		Split:      "all",
		TaxVersion: "test",
	}
	rep := Evaluate(in)

	ex := rep.Extraction.Overall.Exact
	if ex.TP != 2 || ex.FP != 2 || ex.FN != 1 {
		t.Fatalf("exact counts: %+v", ex)
	}
	if *ex.Precision != 0.5 || *ex.Recall != 2.0/3.0 {
		t.Fatalf("exact ratios: %+v", ex)
	}
	pa := rep.Extraction.Overall.Partial
	if pa.TP != 3 || pa.FP != 1 || pa.FN != 0 || *pa.Precision != 0.75 || *pa.Recall != 1 {
		t.Fatalf("partial metrics: %+v", pa)
	}
	pw := rep.Pairwise.Overall
	if pw.TP != 1 || pw.FP != 0 || pw.FN != 0 || pw.TN != 0 || *pw.Recall != 1 {
		t.Fatalf("pairwise: %+v", pw)
	}
	cl := rep.Cluster.Overall
	if cl.TP != 1 || cl.FP != 0 || cl.FN != 0 || len(cl.FalseMerges) != 0 || len(cl.Missed) != 0 {
		t.Fatalf("cluster: %+v", cl)
	}
	if rep.Meta.CorpusVersion != evalcorpus.CorpusVersion || rep.Meta.TaxonomyVersion != "test" || rep.Meta.ConfigSHA256 == "" {
		t.Fatalf("meta versions not recorded: %+v", rep.Meta)
	}
}

// Partial relationships are never same-story: a partial pair decided
// related counts as a true negative, and a partial pair wrongly decided
// same_story counts as a false positive.
func TestPartialNeverSameStory(t *testing.T) {
	c := corpus1()
	c.Pairs = []evalcorpus.Pair{
		{A: "a1", B: "a2", Label: evalcorpus.LabelPartial, StoryID: "s1"},
	}
	in := Input{Corpus: c, Extracted: map[string][]domain.Event{}, Decisions: map[string]domain.Decision{}, Split: "all"}
	in.Decisions[PairKey("a1", "a2")] = domain.Related
	rep := Evaluate(in)
	if rep.Pairwise.Overall.TN != 1 || rep.Pairwise.Overall.TP != 0 || rep.Pairwise.Overall.FP != 0 {
		t.Fatalf("partial+related must be TN: %+v", rep.Pairwise.Overall)
	}
	in.Decisions[PairKey("a1", "a2")] = domain.SameStory
	rep = Evaluate(in)
	if rep.Pairwise.Overall.FP != 1 || rep.Pairwise.Overall.TN != 0 {
		t.Fatalf("partial+same_story must be FP: %+v", rep.Pairwise.Overall)
	}
}

// An all-negative pair set has defined precision (when anything is
// predicted) but undefined recall and F1 — never a fabricated 0 or 1.
func TestAllNegativeZeroCases(t *testing.T) {
	c := corpus1()
	c.Pairs = []evalcorpus.Pair{
		{A: "a1", B: "a2", Label: evalcorpus.LabelNegative, StoryID: "s-other"},
	}
	c.Articles[1].StoryID = "s-other"
	in := Input{Corpus: c, Extracted: map[string][]domain.Event{}, Decisions: map[string]domain.Decision{}, Split: "all"}
	in.Decisions[PairKey("a1", "a2")] = domain.SameStory // a false merge
	rep := Evaluate(in)
	pw := rep.Pairwise.Overall
	if pw.FP != 1 || pw.TN != 0 || pw.TP != 0 || pw.FN != 0 {
		t.Fatalf("counts: %+v", pw)
	}
	if pw.Precision == nil || *pw.Precision != 0 {
		t.Fatalf("precision must be defined and 0: %+v", pw.Precision)
	}
	if pw.Recall != nil || pw.F1 != nil {
		t.Fatalf("recall/F1 must be undefined: %+v %+v", pw.Recall, pw.F1)
	}
	// With no gold and no predicted events at all, every ratio is
	// undefined — never a fabricated 0 or 1.
	emptyCorpus := corpus1()
	emptyCorpus.Articles = emptyCorpus.Articles[:1]
	emptyCorpus.Articles[0].Annotation.Events = nil
	emptyCorpus.Pairs = nil
	empty := Evaluate(Input{Corpus: emptyCorpus, Extracted: map[string][]domain.Event{}, Decisions: map[string]domain.Decision{}, Clusters: map[string]string{}, Split: "all"})
	if empty.Extraction.Overall.Exact.Precision != nil || empty.Extraction.Overall.Exact.Recall != nil || empty.Extraction.Overall.Exact.F1 != nil {
		t.Fatalf("empty extraction ratios must be nil: %+v", empty.Extraction.Overall.Exact)
	}
}

// Cluster quality separates false merges from missed matches.
func TestFalseMergesAndMisses(t *testing.T) {
	c := corpus1()
	c.Articles[1].StoryID = "s2" // a1 and a2 now report different stories
	c.Pairs = nil
	in := Input{
		Corpus:    c,
		Extracted: map[string][]domain.Event{},
		Clusters:  map[string]string{"a1": "c:a1", "a2": "c:a1"}, // wrongly merged
		Split:     "all",
	}
	rep := Evaluate(in)
	cl := rep.Cluster.Overall
	if cl.FP != 1 || len(cl.FalseMerges) != 1 || cl.FalseMerges[0].A != "a1" || cl.FalseMerges[0].B != "a2" {
		t.Fatalf("false merge not reported: %+v", cl)
	}
	in.Clusters = map[string]string{"a1": "c:a1", "a2": "c:a2"}
	rep = Evaluate(Input{Corpus: c, Extracted: map[string][]domain.Event{}, Clusters: in.Clusters, Split: "all"})
	if rep.Cluster.Overall.FN != 0 || rep.Cluster.Overall.FP != 0 {
		t.Fatalf("distinct stories in distinct clusters: %+v", rep.Cluster.Overall)
	}
	// Missed match: one story split across clusters.
	c.Articles[1].StoryID = "s1"
	rep = Evaluate(Input{Corpus: c, Extracted: map[string][]domain.Event{}, Clusters: in.Clusters, Split: "all"})
	if rep.Cluster.Overall.FN != 1 || len(rep.Cluster.Overall.Missed) != 1 {
		t.Fatalf("missed match not reported: %+v", rep.Cluster.Overall)
	}
}

// Split selection keeps held-out data separate: a train report never
// includes test-story articles or their pairs.
func TestSplitSeparation(t *testing.T) {
	c := corpus1()
	// s1 -> some split; force a second story into another split.
	c.Articles = append(c.Articles, evalcorpus.Article{
		ID: "a3", Competition: "CFL", StoryID: "s-cfl-x", Title: "t", Content: "c",
		Source:     evalcorpus.Source{Kind: "reconstructed", URL: "https://example.invalid/a3", License: "l", Reconstructed: true},
		Annotation: evalcorpus.Annotation{Family: "transaction", Events: []evalcorpus.Event{{Action: "signed", Person: "Zed", Team: "cfl.bc_lions", Competition: "CFL", Status: "asserted"}}},
	})
	c.Pairs = append(c.Pairs, evalcorpus.Pair{A: "a1", B: "a3", Label: evalcorpus.LabelNegative, StoryID: "s-cfl-x"})
	s1, s3 := evalcorpus.SplitFor("s1"), evalcorpus.SplitFor("s-cfl-x")
	if s1 == s3 {
		t.Skip("fixture stories landed in one split")
	}
	in := Input{Corpus: c, Extracted: map[string][]domain.Event{}, Decisions: map[string]domain.Decision{}, Clusters: map[string]string{}, Split: s1}
	arts, pairs := in.selected()
	for _, a := range arts {
		if evalcorpus.SplitFor(a.StoryID) != s1 {
			t.Fatalf("article %s outside split %s", a.ID, s1)
		}
	}
	for _, p := range pairs {
		a, _ := in.article(p.A)
		b, _ := in.article(p.B)
		if evalcorpus.SplitFor(a.StoryID) != s1 && evalcorpus.SplitFor(b.StoryID) != s1 {
			t.Fatalf("pair %s/%s fully outside split %s", p.A, p.B, s1)
		}
	}
}

// Extraction errors are enumerated with their analysis context (league,
// family, source format, event type) so systematic false positives and
// false negatives can be categorized (ticket #33).
func TestErrorEnumeration(t *testing.T) {
	c := corpus1()
	c.Articles[0].Annotation.Events = append(c.Articles[0].Annotation.Events, evalcorpus.Event{
		Action: "waived", Person: "Missed Person", Team: "nfl.miami_dolphins", Competition: "NFL", Status: "asserted",
	})
	in := Input{
		Corpus: c,
		Extracted: map[string][]domain.Event{
			"a1": {ev("signed", "John Smith", "nfl.miami_dolphins"), ev("signed", "Phantom Person", "nfl.miami_dolphins")},
			"a2": {ev("signed", "John Smith", "nfl.miami_dolphins")},
		},
		Decisions: map[string]domain.Decision{},
		Clusters:  map[string]string{},
		Split:     "all",
	}
	rep := Evaluate(in)
	got := map[string]ErrorRef{}
	for _, e := range rep.Extraction.Errors {
		got[e.Category+":"+e.Person+e.Action] = e
	}
	fp, ok := got["false_positive:Phantom Personsigned"]
	if !ok {
		t.Fatalf("phantom FP not enumerated: %+v", rep.Extraction.Errors)
	}
	if fp.Article != "a1" || fp.League != "NFL" || fp.Family != "transaction" || fp.SourceKind != "reconstructed" || fp.Action != "signed" {
		t.Fatalf("FP context incomplete: %+v", fp)
	}
	if _, ok := got["false_negative:Missed Personwaived"]; !ok {
		t.Fatalf("missed gold event not enumerated: %+v", rep.Extraction.Errors)
	}
	am := rep.Extraction.ByAction["signed"]
	if am.TP != 2 || am.FP != 1 {
		t.Fatalf("by-action signed: %+v", am)
	}
	if am := rep.Extraction.ByAction["waived"]; am.FN != 2 || am.FP != 0 {
		t.Fatalf("by-action waived: %+v", am)
	}
}

// Reports are deterministic: identical inputs produce byte-identical JSON,
// and the human summary is derived from the same numbers.
func TestReportReproducibility(t *testing.T) {
	in := Input{
		Corpus: corpus1(),
		Extracted: map[string][]domain.Event{
			"a1": {ev("signed", "John Smith", "nfl.miami_dolphins")},
			"a2": {ev("signed", "John Smith", "nfl.miami_dolphins")},
		},
		Decisions:  map[string]domain.Decision{PairKey("a1", "a2"): domain.Duplicate},
		Clusters:   map[string]string{"a1": "c:a1", "a2": "c:a1"},
		Split:      "all",
		TaxVersion: "test",
	}
	a, err := json.Marshal(Evaluate(in))
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(Evaluate(in))
	if err != nil {
		t.Fatal(err)
	}
	if string(a) != string(b) {
		t.Fatalf("reports differ:\n%s\n%s", a, b)
	}
	rep := Evaluate(in)
	s := rep.Summary()
	if len(s) == 0 {
		t.Fatal("empty summary")
	}
}

// TestDiagnosticsAndSpansScoring pins the new axes with a hand-checkable
// fixture: a family expects two diagnostics and one evidence span; the engine
// emits one of the two diagnostics and the span. Diagnostics score one true
// positive and one miss; the span scores one true positive. The per-family
// breakdown must carry the same counts, so a regression in one family is not
// averaged away.
func TestDiagnosticsAndSpansScoring(t *testing.T) {
	c := evalcorpus.Corpus{
		Version: evalcorpus.CorpusVersion,
		License: evalcorpus.Policy{Policy: "reconstructed-fixtures", Notes: "synthetic"},
		Articles: []evalcorpus.Article{
			{ID: "a1", Competition: "NFL", StoryID: "s1",
				Annotation: evalcorpus.Annotation{Family: "transaction",
					Diagnostics: []evalcorpus.Diagnostic{{Code: "missing_event_date"}, {Code: "no_structured_event"}},
					Spans:       []evalcorpus.Span{{Field: "content", Start: 0, End: 3}},
				}},
		},
	}
	in := Input{
		Corpus: c,
		Extracted: map[string][]domain.Event{
			"a1": {ev("signed", "John Smith", "nfl.miami_dolphins")},
		},
		Diagnostics: map[string][]diagnostics.Diagnostic{
			"a1": {{Code: diagnostics.CodeMissingEventDate}},
		},
		Decisions: map[string]domain.Decision{},
		Clusters:  map[string]string{},
		Split:     "all",
	}
	// The event carries no evidence span of its own; add one on content:0:3.
	in.Extracted["a1"][0].Evidence = []domain.Evidence{{Field: "content", Start: 0, End: 3}}

	rep := Evaluate(in)

	if got := rep.Diagnostics.Overall; got.TP != 1 || got.FP != 0 || got.FN != 1 {
		t.Errorf("diagnostics overall = %+v, want tp=1 fp=0 fn=1", got)
	}
	fam, ok := rep.Diagnostics.ByFamily["transaction"]
	if !ok {
		t.Fatal("diagnostics report no transaction family")
	}
	if fam.TP != 1 || fam.FP != 0 || fam.FN != 1 {
		t.Errorf("diagnostics transaction = %+v, want tp=1 fp=0 fn=1", fam)
	}
	if got := rep.Spans.Overall; got.TP != 1 || got.FP != 0 || got.FN != 0 {
		t.Errorf("spans overall = %+v, want tp=1 fp=0 fn=0", got)
	}
	league, ok := rep.Spans.ByLeague["NFL"]
	if !ok {
		t.Fatal("spans report no NFL league")
	}
	if league.TP != 1 {
		t.Errorf("spans NFL = %+v, want tp=1", league)
	}
}

// TestDiagnosticsExtraAndMissing pins that an unexpected diagnostic is a false
// positive and an unemitted one is a false negative, scored separately.
func TestDiagnosticsExtraAndMissing(t *testing.T) {
	c := evalcorpus.Corpus{
		Version: evalcorpus.CorpusVersion,
		License: evalcorpus.Policy{Policy: "reconstructed-fixtures", Notes: "synthetic"},
		Articles: []evalcorpus.Article{
			{ID: "a1", Competition: "NFL", StoryID: "s1",
				Annotation: evalcorpus.Annotation{Family: "transaction",
					Diagnostics: []evalcorpus.Diagnostic{{Code: "no_structured_event"}}}},
		},
	}
	in := Input{
		Corpus:      c,
		Extracted:   map[string][]domain.Event{},
		Diagnostics: map[string][]diagnostics.Diagnostic{"a1": {{Code: diagnostics.CodeAmbiguousTeamAlias}}},
		Decisions:   map[string]domain.Decision{},
		Clusters:    map[string]string{},
		Split:       "all",
	}
	rep := Evaluate(in)
	if got := rep.Diagnostics.Overall; got.TP != 0 || got.FP != 1 || got.FN != 1 {
		t.Errorf("diagnostics overall = %+v, want tp=0 fp=1 fn=1", got)
	}
}
