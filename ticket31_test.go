package gridironintelligence

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
)

// TestTicket31... pins the labeled multi-competition evaluation corpus
// (issue #31): the shipped corpus validates against the schema contract,
// covers NFL/NCAA/CFL/UFL with positive/partial/negative pairs, splits by
// underlying story without leakage, and — the whole point of an
// evaluation corpus — the labeled pairs agree with what the pipeline
// actually decides. Everything is offline: no network, no fixtures from
// copyrighted sources, deterministic counts.

func t31Load(t *testing.T) evalcorpus.Corpus {
	t.Helper()
	b, err := os.ReadFile("testdata/corpus/corpus.json")
	if err != nil {
		t.Fatal(err)
	}
	var c evalcorpus.Corpus
	if err := json.Unmarshal(b, &c); err != nil {
		t.Fatal(err)
	}
	return c
}

func t31Article(a evalcorpus.Article) Article {
	return Article{
		ID:          a.ID,
		Competition: Competition(a.Competition),
		URL:         a.Source.URL,
		Title:       a.Title,
		Content:     a.Content,
		PublishedAt: a.Source.PublishedAt,
	}
}

// AC-1/AC-2: the shipped corpus validates, covers all four leagues with
// all three labels and records its reconstruction licensing.
func TestT31CorpusValidatesAndCovers(t *testing.T) {
	c := t31Load(t)
	if err := evalcorpus.Validate(c); err != nil {
		t.Fatalf("shipped corpus must validate: %v", err)
	}
	r, err := c.Report()
	if err != nil {
		t.Fatal(err)
	}
	for _, league := range []string{"NFL", "NCAA", "CFL", "UFL"} {
		if r.ArticlesByLeague[league] == 0 {
			t.Fatalf("league %s not represented: %+v", league, r.ArticlesByLeague)
		}
	}
	for _, label := range []string{"positive", "partial", "negative"} {
		if r.PairsByLabel[label] == 0 {
			t.Fatalf("label %s not represented: %+v", label, r.PairsByLabel)
		}
	}
	if r.HardNegatives < 4 {
		t.Fatalf("expected the shipped hard-negative families: %+v", r)
	}
	if r.CorpusVersion != evalcorpus.CorpusVersion {
		t.Fatalf("corpus version drift: %s", r.CorpusVersion)
	}
	if c.License.Policy != "reconstructed-fixtures" {
		t.Fatalf("licensing policy must be recorded: %+v", c.License)
	}
	for _, a := range c.Articles {
		if !a.Source.Reconstructed || a.Source.License == "" {
			t.Fatalf("article %s missing reconstruction record", a.ID)
		}
	}
}

// AC-3/splits: story-level splitting keeps positive/partial pairs inside
// one split and uses every split.
func TestT31SplitStrategyNoLeakage(t *testing.T) {
	c := t31Load(t)
	byID := map[string]evalcorpus.Article{}
	for _, a := range c.Articles {
		byID[a.ID] = a
	}
	splits := map[string]bool{}
	for _, a := range c.Articles {
		splits[evalcorpus.SplitFor(a.StoryID)] = true
	}
	for _, s := range []string{"train", "dev", "test"} {
		if !splits[s] {
			t.Fatalf("split %s empty: %+v", s, splits)
		}
	}
	for _, p := range c.Pairs {
		if p.Label == "negative" {
			continue
		}
		sa, sb := evalcorpus.SplitFor(byID[p.A].StoryID), evalcorpus.SplitFor(byID[p.B].StoryID)
		if sa != sb {
			t.Fatalf("pair %s/%s leaks across splits (%s vs %s)", p.A, p.B, sa, sb)
		}
	}
}

// The annotations are ground truth the extractor must honor: every
// annotated event is actually extracted from its article.
func TestT31AnnotationsExtracted(t *testing.T) {
	c := t31Load(t)
	e := newEngine(t)
	for _, a := range c.Articles {
		f := extract(t, e, t31Article(a))
		got := map[string]bool{}
		for _, ev := range f.Events {
			if ev.Person != nil {
				got[ev.Action+"|"+ev.Person.Name] = true
			}
		}
		for _, ev := range a.Annotation.Events {
			if !got[ev.Action+"|"+ev.Person] {
				t.Fatalf("article %s: annotated event %s|%s not extracted (got %v)", a.ID, ev.Action, ev.Person, got)
			}
		}
	}
}

// The core promise: the labeled pairs agree with the pipeline. Positive
// pairs match as duplicate/same_story, partial pairs as related/candidate
// (never a full match, never separate), negative pairs never match as a
// story, and hard negatives stay fully separate.
func TestT31PairLabelsAgreeWithPipeline(t *testing.T) {
	c := t31Load(t)
	e := newEngine(t)
	feats := map[string]Features{}
	for _, a := range c.Articles {
		feats[a.ID] = extract(t, e, t31Article(a))
	}
	for _, p := range c.Pairs {
		m := e.Match(feats[p.A], feats[p.B])
		switch p.Label {
		case "positive":
			if m.Decision != Duplicate && m.Decision != SameStory {
				t.Fatalf("pair %s/%s labeled positive but decided %s", p.A, p.B, m.Decision)
			}
		case "partial":
			if m.Decision != Related && m.Decision != Candidate {
				t.Fatalf("pair %s/%s labeled partial but decided %s", p.A, p.B, m.Decision)
			}
		case "negative":
			if m.Decision == Duplicate || m.Decision == SameStory {
				t.Fatalf("pair %s/%s labeled negative but decided %s", p.A, p.B, m.Decision)
			}
			if p.HardNegative && m.Decision != Separate {
				t.Fatalf("hard negative pair %s/%s decided %s (want separate)", p.A, p.B, m.Decision)
			}
		}
	}
}

// Grouping over the whole corpus keeps every story in its own cluster:
// articles of one story cluster together, distinct stories never merge —
// the end-to-end check that the corpus is a usable evaluation set.
func TestT31CorpusGroupingMatchesStories(t *testing.T) {
	c := t31Load(t)
	e := newEngine(t)
	feats := make([]Features, 0, len(c.Articles))
	for _, a := range c.Articles {
		feats = append(feats, extract(t, e, t31Article(a)))
	}
	g := e.Group(feats)
	clusterOf := map[string]string{}
	for _, cl := range g.Clusters {
		for _, m := range cl.Members {
			clusterOf[m.ArticleID] = cl.ID
		}
	}
	steroid := map[string]string{}
	for _, a := range c.Articles {
		steroid[a.ID] = a.StoryID
	}
	// Two articles of one story must share a cluster; two articles of
	// different stories must not.
	for _, p := range c.Pairs {
		ca, cb := clusterOf[p.A], clusterOf[p.B]
		if steroid[p.A] == steroid[p.B] {
			if p.Label == "positive" && ca == "" || p.Label == "positive" && ca != cb {
				t.Fatalf("positive pair %s/%s did not cluster together (%q vs %q)", p.A, p.B, ca, cb)
			}
		} else if ca != "" && ca == cb {
			t.Fatalf("stories %s and %s merged into one cluster", steroid[p.A], steroid[p.B])
		}
	}
}
