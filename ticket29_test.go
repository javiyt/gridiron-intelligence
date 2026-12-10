package gridironintelligence

import (
	"encoding/json"
	"sort"
	"strings"
	"testing"
	"time"
)

// TestTicket29... pins conservative story grouping and partial-event
// relationships (issue #29): the five decisions stay distinct, complete-link
// never merges through shared subsets or transitive bridges, partial
// relationships are recorded (never fused), and batch output carries stable
// cluster ids with deterministic reasons reproducible under every input
// permutation. Every test is offline, deterministic and wall-clock free.

// t29Event builds a primary asserted person event (no dates: the
// publication window carries the temporal evidence).
func t29Event(person, action string, published time.Time) Event {
	return Event{
		Competition:        NFL,
		ArticleCompetition: NFL,
		Action:             action,
		Team:               "nfl.miami_dolphins",
		Status:             Asserted,
		Kind:               "person",
		Primary:            true,
		PublishedAt:        published,
		Person:             &Person{Name: person, Key: "person:" + person},
	}
}

func t29Features(id string, published time.Time, evs ...Event) Features {
	return Features{
		Article: Article{
			ID:          id,
			Competition: NFL,
			Title:       "ticket 29 synthetic article " + id,
			Content:     "synthetic content for article " + id,
			PublishedAt: published,
		},
		Events: evs,
	}
}

var t29Base = time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC)

// membersOf returns the member ids of the cluster containing article id.
func t29Members(g StoryGroup, id string) []string {
	for _, c := range g.Clusters {
		for _, m := range c.Members {
			if m.ArticleID == id {
				out := make([]string, 0, len(c.Members))
				for _, mm := range c.Members {
					out = append(out, mm.ArticleID)
				}
				sort.Strings(out)
				return out
			}
		}
	}
	return nil
}

// AC-1/AC-2: the bridge case. A covers X, B covers X and Y, C covers Y.
// Complete-link keeps all three separate — a/b are only related (B carries
// an extra event) and b/c only related — so A and C never merge through B,
// and the partial relationships are recorded, not fused.
func TestT29BridgeDoesNotMerge(t *testing.T) {
	e := newEngine(t)
	x := t29Event("John Smith", "signed", t29Base)
	y := t29Event("Robert Jones", "waived", t29Base)
	a := t29Features("a", t29Base, x)
	b := t29Features("b", t29Base.Add(time.Hour), x, y)
	c := t29Features("c", t29Base.Add(2*time.Hour), y)
	g := e.Group([]Features{a, b, c})
	for _, id := range []string{"a", "b", "c"} {
		if got := t29Members(g, id); len(got) != 1 || got[0] != id {
			t.Fatalf("%s must stay separate under complete-link: %+v", id, got)
		}
	}
	if m := e.Match(a, c); m.Decision != Separate {
		t.Fatalf("a and c must be separate: %+v", m)
	}
	if m := e.Match(a, b); m.Decision != Related {
		t.Fatalf("a and b share a subset only: %+v", m)
	}
	// Partial relationships a<->b and b<->c are recorded (shared event
	// subsets); no partial is recorded between a and c (disjoint events).
	seen := map[string]bool{}
	for _, p := range g.Partials {
		key := p.A + "/" + p.B
		seen[key] = true
		if p.Decision != Related || !strings.Contains(p.Reason, "shared event") {
			t.Fatalf("unexpected partial %+v", p)
		}
	}
	for _, key := range []string{"c:a/c:b", "c:b/c:c"} {
		if !seen[key] {
			t.Fatalf("missing recorded partial %s: %+v", key, g.Partials)
		}
	}
	if seen["c:a/c:c"] || seen["c:c/c:a"] {
		t.Fatalf("disjoint a/c must record no partial: %+v", g.Partials)
	}
}

// AC-1: X and Y in opposite slice order match (extraction sorts events by
// key; pairing is order-independent), and the pair clusters together.
func TestT29ReverseOrderMatches(t *testing.T) {
	e := newEngine(t)
	x := t29Event("John Smith", "signed", t29Base)
	y := t29Event("Robert Jones", "waived", t29Base)
	forward := t29Features("f", t29Base, x, y)
	reverse := t29Features("r", t29Base.Add(time.Hour), y, x)
	if m := e.Match(forward, reverse); m.Decision != SameStory {
		t.Fatalf("opposite event order must match: %+v", m)
	}
	g := e.Group([]Features{forward, reverse})
	if len(g.Clusters) != 1 || len(g.Clusters[0].Members) != 2 {
		t.Fatalf("opposite-order pair must cluster: %+v", g.Clusters)
	}
}

// AC-1/AC-3: all five decisions stay distinct under grouping: duplicate
// merges with same_story; candidate-only pairs stay singletons with a
// recorded candidate partial; separate merges nothing.
func TestT29DistinctDecisionsPreserved(t *testing.T) {
	e := newEngine(t)
	dupURL := Features{Article: Article{ID: "dup2", Competition: NFL, URL: "https://example.com/story?utm_source=x#frag", Title: "totally different words here", PublishedAt: t29Base}, Events: []Event{t29Event("John Smith", "signed", t29Base)}}
	dup1 := t29Features("dup1", t29Base, t29Event("John Smith", "signed", t29Base))
	dup1.Article.URL = "https://example.com/story"
	g := e.Group([]Features{dup1, dupURL})
	if len(g.Clusters) != 1 {
		t.Fatalf("same canonical URL must be one cluster: %+v", g.Clusters)
	}
	// Candidate pair: same vocabulary, no structured events, text above
	// threshold within the window -> both stay singletons, candidate
	// recorded as a partial.
	ca := t29Features("ca", t29Base)
	ca.Article.Title = "Dolphins finalize roster moves ahead of Monday"
	ca.Article.Content = "The Miami Dolphins finalized their roster moves on Monday."
	cb := t29Features("cb", t29Base.Add(time.Hour))
	cb.Article.Title = "Dolphins finalize roster moves ahead of Monday's game"
	cb.Article.Content = "The Miami Dolphins finalized their roster moves on Monday."
	g = e.Group([]Features{ca, cb})
	if m := e.Match(ca, cb); m.Decision != Candidate {
		t.Fatalf("fixture must be a candidate pair: %+v", m)
	}
	if len(g.Clusters) != 2 {
		t.Fatalf("candidate must not merge: %+v", g.Clusters)
	}
	var cand *StoryPartial
	for i := range g.Partials {
		if g.Partials[i].Decision == Candidate {
			cand = &g.Partials[i]
		}
	}
	if cand == nil {
		t.Fatalf("candidate partial missing: %+v", g.Partials)
	}
	// Reasons: singletons explain their separation; the merged pair
	// explains complete-link agreement.
	g2 := e.Group([]Features{t29Features("z1", t29Base, t29Event("Solo Player", "retired", t29Base)), t29Features("z2", t29Base.Add(time.Hour), t29Event("Solo Player", "retired", t29Base.Add(time.Hour)), t29Event("Other Person", "waived", t29Base.Add(time.Hour)))})
	for _, c := range g2.Clusters {
		for _, mm := range c.Members {
			if mm.Reason == "" {
				t.Fatalf("member reason missing: %+v", c)
			}
		}
	}
}

// AC-3: stable ids and reproducible batch output under every permutation
// of a fixed batch: identical JSON for all 4! input orders, stable cluster
// ids ("c:" + lowest member id) and identical member reasons.
func TestT29AllPermutationsStable(t *testing.T) {
	e := newEngine(t)
	x := t29Event("John Smith", "signed", t29Base)
	y := t29Event("Robert Jones", "waived", t29Base)
	batch := []Features{
		t29Features("a", t29Base, x),
		t29Features("b", t29Base.Add(time.Hour), x, y),
		t29Features("c", t29Base.Add(2*time.Hour), y),
		t29Features("d", t29Base.Add(72*time.Hour), t29Event("Solo Player", "retired", t29Base.Add(72*time.Hour))),
	}
	encode := func(g StoryGroup) string {
		b, err := json.Marshal(g)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	base := encode(e.Group(batch))
	// Every cluster id is "c:" + lowest member id, members sorted.
	g0 := e.Group(batch)
	for _, c := range g0.Clusters {
		ids := make([]string, 0, len(c.Members))
		for _, m := range c.Members {
			ids = append(ids, m.ArticleID)
		}
		if !sort.StringsAreSorted(ids) {
			t.Fatalf("members not sorted: %v", ids)
		}
		if want := "c:" + ids[0]; c.ID != want {
			t.Fatalf("cluster id got %q want %q", c.ID, want)
		}
	}
	var perms func([]Features, []Features)
	perms = func(rest, acc []Features) {
		if len(rest) == 0 {
			if got := encode(e.Group(acc)); got != base {
				t.Fatalf("permutation changed output:\n%s\nvs\n%s", got, base)
			}
			return
		}
		for i := range rest {
			next := append(append([]Features{}, rest[:i]...), rest[i+1:]...)
			perms(next, append(acc, rest[i]))
		}
	}
	perms(append([]Features(nil), batch...), nil)
}
