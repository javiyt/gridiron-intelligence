package calibrate

import (
	"encoding/json"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
)

// t33Feature builds a hand-crafted feature set for one article.
func t33Feature(id, comp, story, title, content, person, team, action string) domain.Features {
	a := domain.Article{ID: id, Competition: domain.Competition(comp), URL: "https://example.invalid/" + id, Title: title, Content: content}
	ev := domain.Event{
		Competition: domain.Competition(comp), ArticleCompetition: domain.Competition(comp),
		Action: action, Team: team, Status: domain.Asserted, Primary: true,
	}
	ev.Person = &domain.Person{Name: person, Key: "person:" + person}
	return domain.Features{Article: a, Events: []domain.Event{ev}}
}

func t33Article(id, comp, story string) evalcorpus.Article {
	return evalcorpus.Article{
		ID: id, Competition: comp, StoryID: story, Title: "t", Content: "c",
		Source:     evalcorpus.Source{Kind: "reconstructed", URL: "https://example.invalid/" + id, License: "l", Reconstructed: true},
		Annotation: evalcorpus.Annotation{Family: "transaction"},
	}
}

// identicalFeats: two articles describing the same event (the pipeline
// will decide them duplicate/same-story).
func identicalFeats() map[string]domain.Features {
	return map[string]domain.Features{
		"a1": t33Feature("a1", "NFL", "s1", "Dolphins sign John Smith", "The Dolphins signed receiver John Smith.", "John Smith", "nfl.miami_dolphins", "signed"),
		"a2": t33Feature("a2", "NFL", "s1", "Dolphins sign receiver John Smith", "Miami signed John Smith.", "John Smith", "nfl.miami_dolphins", "signed"),
	}
}

func t33Config(t *testing.T) domain.Config {
	t.Helper()
	cfg, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestPolicyAndWinner(t *testing.T) {
	// Positive gold pair: every point is accepted, all score identically,
	// the winner is the first grid point (deterministic tie-break).
	c := evalcorpus.Corpus{
		Version:  evalcorpus.CorpusVersion,
		Articles: []evalcorpus.Article{t33Article("a1", "NFL", "s1"), t33Article("a2", "NFL", "s1")},
		Pairs:    []evalcorpus.Pair{{A: "a1", B: "a2", Label: evalcorpus.LabelPositive, StoryID: "s1"}},
	}
	cfg := t33Config(t)
	feats := identicalFeats()
	rep, err := Sweep(cfg, c, feats, DefaultGrid(), "all", "test")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Winner != "default" {
		t.Fatalf("winner = %q, want default", rep.Winner)
	}
	for _, p := range rep.Points {
		if !p.Accepted {
			t.Fatalf("point %s wrongly rejected: %v", p.Label, p.Rejects)
		}
	}
	// Determinism: identical inputs, identical JSON.
	b1, _ := json.Marshal(rep)
	rep2, err := Sweep(cfg, c, feats, DefaultGrid(), "all", "test")
	if err != nil {
		t.Fatal(err)
	}
	b2, _ := json.Marshal(rep2)
	if string(b1) != string(b2) {
		t.Fatal("sweep is not deterministic")
	}
}

// A negative gold pair decided same-story rejects each point with an
// explicit reason and leaves the sweep without a winner.
func TestFalseMergePointRejected(t *testing.T) {
	c := evalcorpus.Corpus{
		Version:  evalcorpus.CorpusVersion,
		Articles: []evalcorpus.Article{t33Article("a1", "NFL", "s1"), t33Article("a2", "NFL", "s2")},
		Pairs:    []evalcorpus.Pair{{A: "a1", B: "a2", Label: evalcorpus.LabelNegative, StoryID: "s2"}},
	}
	cfg := t33Config(t)
	feats := identicalFeats()
	rep, err := Sweep(cfg, c, feats, DefaultGrid(), "all", "test")
	if err != nil {
		t.Fatal(err)
	}
	if rep.Winner != "" || rep.WinnerCfg != nil {
		t.Fatalf("no winner expected when every point false-merges: %q", rep.Winner)
	}
	for _, p := range rep.Points {
		if p.Accepted {
			t.Fatalf("point %s accepted despite a false merge", p.Label)
		}
		if len(p.Rejects) == 0 {
			t.Fatalf("point %s rejected without a reason", p.Label)
		}
	}
	// A grid restricted to a single accepted point selects it even when
	// another point would win overall: policy filters first, ranking after.
	single, err := Sweep(cfg, c, feats, []Point{{Label: "only", TextThreshold: 0.45}}, "all", "test")
	if err != nil {
		t.Fatal(err)
	}
	if single.Winner != "" {
		t.Fatalf("rejected-only grid must not select: %q", single.Winner)
	}
}

func TestBetterOrdering(t *testing.T) {
	one := 1.0
	zero := 0.0
	// Higher cluster F1 wins outright.
	if !better(cmpKey{clusterF1: &one}, cmpKey{clusterF1: &zero}) {
		t.Fatal("higher cluster F1 must win")
	}
	// Undefined F1 sorts below any defined F1.
	if better(cmpKey{clusterF1: nil}, cmpKey{clusterF1: &zero}) {
		t.Fatal("undefined F1 must not win")
	}
	// Equal F1s: smaller deviation wins.
	if !better(cmpKey{clusterF1: &one, pairF1: &one, dev: 0}, cmpKey{clusterF1: &one, pairF1: &one, dev: 0.1}) {
		t.Fatal("smaller deviation must win")
	}
	// Equal keys: lower grid order wins.
	if !better(cmpKey{order: 0}, cmpKey{order: 1}) {
		t.Fatal("grid order must break ties")
	}
}

func TestDeviationScale(t *testing.T) {
	base := t33Config(t)
	// Threshold deviations dominate window deviations (windows are scaled
	// by 1/1000), so a meaningful threshold change never loses to a window
	// change in the tie-break — windows are the riskier knob for recall
	// and get their own explicit grid labels instead.
	dT := deviation(base, Point{TextThreshold: base.TextThreshold + 0.05})
	dW := deviation(base, Point{WindowHours: base.WindowHours + 24})
	if dT <= dW {
		t.Fatalf("expected threshold deviation %v > window deviation %v", dT, dW)
	}
}
