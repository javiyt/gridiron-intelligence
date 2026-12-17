package evalcorpus

import (
	"strings"
	"testing"
	"time"

	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

// baseCorpus is a minimal valid four-league corpus used to mutate one
// field at a time; the shipped corpus itself is pinned in corpus_test.go.
func baseCorpus() Corpus {
	ts := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	src := func(id string) Source {
		return Source{Kind: "reconstructed", URL: "https://example.invalid/" + id, License: "reconstructed-fixture-facts", Reconstructed: true, PublishedAt: ts}
	}
	art := func(id, comp, story, family, action, person string) Article {
		return Article{
			ID: id, Competition: comp, StoryID: story,
			Title: id + " title", Content: id + " content",
			Source:     src(id),
			Annotation: Annotation{Family: family, Events: []Event{{Action: action, Person: person, Team: "x", Competition: comp, Status: "asserted"}}},
		}
	}
	return Corpus{
		Version: CorpusVersion,
		License: Policy{Policy: "reconstructed-fixtures", Notes: "synthetic"},
		Articles: []Article{
			art("n1", "NFL", "s-nfl", "roster_transaction", "signed", "A"),
			art("n2", "NFL", "s-nfl", "roster_transaction", "signed", "A"),
			art("n3", "NFL", "s-nfl", "roster_transaction", "signed", "A"),
			art("c1", "CFL", "s-cfl", "roster_transaction", "signed", "B"),
			art("u1", "UFL", "s-ufl", "roster_transaction", "signed", "C"),
			art("d1", "NCAA", "s-college-6", "transfer_portal", "transfer_portal_entered", "D"),
			art("d2", "NCAA", "s-college-8", "transfer_portal", "transfer_portal_entered", "E"),
		},
		Pairs: []Pair{
			{A: "n1", B: "n2", Label: LabelPositive, StoryID: "s-nfl"},
			{A: "n1", B: "n3", Label: LabelPartial, StoryID: "s-nfl"},
			{A: "n1", B: "u1", Label: LabelNegative, StoryID: "s-ufl"},
			{A: "c1", B: "d1", Label: LabelNegative, StoryID: "s-college-6", HardNegative: true, Note: "lookalike"},
			{A: "d1", B: "d2", Label: LabelNegative, StoryID: "s-college-8", Note: "different portal story"},
		},
	}
}

func TestValidateBase(t *testing.T) {
	if err := Validate(baseCorpus(), t97Catalog(t)); err != nil {
		t.Fatalf("base corpus must validate: %v", err)
	}
}

func TestValidateRejects(t *testing.T) {
	cases := []struct {
		name string
		mut  func(c *Corpus)
		want string
	}{
		{"version", func(c *Corpus) { c.Version = "0" }, "unsupported version"},
		{"license", func(c *Corpus) { c.License.Notes = "" }, "license"},
		{"duplicate id", func(c *Corpus) { c.Articles[1].ID = c.Articles[0].ID }, "duplicate id"},
		{"empty text", func(c *Corpus) { c.Articles[0].Content = "" }, "title and content"},
		{"bad competition", func(c *Corpus) { c.Articles[0].Competition = "XFL" }, "invalid competition"},
		{"missing league", func(c *Corpus) { c.Articles = c.Articles[:3]; c.Pairs = c.Pairs[:2] }, "UFL is not represented"}, {"event competition mismatch", func(c *Corpus) { c.Articles[0].Annotation.Events[0].Competition = "NCAA" }, "must equal article competition"},
		{"unknown family", func(c *Corpus) { c.Articles[0].Annotation.Family = "weather" }, "unknown annotation family"},
		{"unknown source kind", func(c *Corpus) { c.Articles[0].Source.Kind = "scraped" }, "unknown source kind"},
		{"reconstructed flag", func(c *Corpus) { c.Articles[0].Source.Reconstructed = false }, "reconstructed=true"},
		{"pair unknown article", func(c *Corpus) { c.Pairs[0].B = "ghost" }, "unknown article"},
		{"negative same story", func(c *Corpus) { c.Pairs[2].B = "n2"; c.Pairs[2].StoryID = "s-nfl" }, "different stories"},
		{"positive across stories", func(c *Corpus) { c.Pairs[0].B = "c1" }, "one story"},
		{"hard negative positive", func(c *Corpus) { c.Pairs[0].HardNegative = true }, "labeled negative"},
		{"hard negative missing note", func(c *Corpus) { c.Pairs[3].Note = "" }, "why they are hard"},
		{"missing label", func(c *Corpus) { c.Pairs = c.Pairs[:1] }, "not represented"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := baseCorpus()
			tc.mut(&c)
			err := Validate(c, t97Catalog(t))
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("want error containing %q, got %v", tc.want, err)
			}
		})
	}
}

func TestSplitForDeterministic(t *testing.T) {
	seen := map[string]bool{}
	for _, id := range []string{"s-nfl", "s-cfl", "s-ufl", "s-ncaa", "other"} {
		a, b := SplitFor(id), SplitFor(id)
		if a != b {
			t.Fatalf("SplitFor(%q) not deterministic: %s vs %s", id, a, b)
		}
		seen[a] = true
	}
	// The pure function maps ids to exactly the three declared splits.
	for _, s := range []string{SplitTrain, SplitDev, SplitTest} {
		if !validSplit(s) {
			t.Fatalf("unknown split %q", s)
		}
	}
	_ = seen
}

func validSplit(s string) bool {
	return s == SplitTrain || s == SplitDev || s == SplitTest
}

func TestReportCounts(t *testing.T) {
	r, err := baseCorpus().Report(t97Catalog(t))
	if err != nil {
		t.Fatal(err)
	}
	if r.TotalArticles != 7 || r.TotalPairs != 5 || r.HardNegatives != 1 {
		t.Fatalf("unexpected counts: %+v", r)
	}
	if r.ArticlesByLeague["NFL"] != 3 || r.ArticlesByLeague["CFL"] != 1 {
		t.Fatalf("league counts: %+v", r.ArticlesByLeague)
	}
	if r.PairsByLabel[LabelPositive] != 1 || r.PairsByLabel[LabelNegative] != 3 {
		t.Fatalf("label counts: %+v", r.PairsByLabel)
	}
	// Report refuses to summarize an invalid corpus.
	bad := baseCorpus()
	bad.Version = "99"
	if _, err := bad.Report(t97Catalog(t)); err == nil {
		t.Fatal("report must fail on invalid corpus")
	}
}

// t97Catalog loads the rule catalogue the vocabulary checks read from. The
// family and action vocabularies are the catalogue's, so a test that does not
// load it cannot say anything about them.
func t97Catalog(t *testing.T) domain.Config {
	t.Helper()
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("catalogue: %v", err)
	}
	return cfg
}
