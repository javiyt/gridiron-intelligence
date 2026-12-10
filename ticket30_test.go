package gridironintelligence

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestTicket30... pins the caller-owned incremental story state and
// deterministic reconciliation (issue #30): pure add/correct/remove
// operations with idempotent replay, preserved article/event links,
// non-destructive merge/split/related-story deltas, and reproducibility
// for the same ordered state. Every test is offline and deterministic;
// the core holds no persistence (no Turso, no stores).

func t30Event(person, action string, published time.Time) Event {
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

func t30Article(id string, published time.Time, evs ...Event) Features {
	return Features{
		Article: Article{
			ID:          id,
			Competition: NFL,
			Title:       "ticket 30 synthetic article " + id,
			Content:     "synthetic content for article " + id,
			PublishedAt: published,
		},
		Events: evs,
	}
}

var t30Base = time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC)

func t30MustAdd(t *testing.T, s StoryState, fs ...Features) StoryState {
	t.Helper()
	out, err := StoryAdd(s, fs...)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// encode pins a state or delta byte-wise for reproducibility comparisons.
func t30Encode(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// AC-1/late arrival: a story forms from two articles; a late report of
// the same story joins the cluster (growth, not a merge), links survive,
// and the prior state is untouched. Two previously separate clusters fuse
// into one only through a correction that makes them one story, and that
// fusion is the reported merge.
func TestT30LateArrivalAndMerge(t *testing.T) {
	cfg := DefaultConfig()
	x := t30Event("John Smith", "signed", t30Base)
	a := t30Article("a", t30Base, x)
	b := t30Article("b", t30Base.Add(time.Hour), x)
	s1 := t30MustAdd(t, StoryState{}, a)
	g1 := StoryClusters(cfg, s1)
	s2 := t30MustAdd(t, s1, b)
	if got := StoryClusters(cfg, s2); len(got.Clusters) != 1 || len(got.Clusters[0].Members) != 2 {
		t.Fatalf("a and b must cluster: %+v", got.Clusters)
	}
	// Late report of the same signing joins the existing cluster.
	late := t30Article("late", t30Base.Add(47*time.Hour), x)
	s3 := t30MustAdd(t, s2, late)
	g3 := StoryClusters(cfg, s3)
	if len(g3.Clusters) != 1 || len(g3.Clusters[0].Members) != 3 {
		t.Fatalf("late article must join the story: %+v", g3.Clusters)
	}
	has := map[string]bool{}
	for _, m := range g3.Clusters[0].Members {
		has[m.ArticleID] = true
	}
	for _, id := range []string{"a", "b", "late"} {
		if !has[id] {
			t.Fatalf("article %s lost from story: %+v", id, g3.Clusters)
		}
	}
	// Non-destructive: the prior state still derives its prior grouping.
	if got := StoryClusters(cfg, s1); t30Encode(t, got) != t30Encode(t, g1) {
		t.Fatal("prior state changed after later adds")
	}
	// Merge: two singleton stories that record different signings fuse
	// when a correction reveals they describe the same signing.
	y := t30Event("Robert Jones", "waived", t30Base)
	p1 := t30Article("p1", t30Base, x)
	q := t30Article("q", t30Base.Add(30*time.Minute), y)
	s4 := t30MustAdd(t, StoryState{}, p1, q)
	g4 := StoryClusters(cfg, s4)
	if len(g4.Clusters) != 2 {
		t.Fatalf("different stories must start as two clusters: %+v", g4.Clusters)
	}
	correctedQ := t30Article("q", t30Base.Add(30*time.Minute), x)
	s5, err := StoryCorrect(s4, correctedQ)
	if err != nil {
		t.Fatal(err)
	}
	d := StoryReconcile(cfg, s4, s5)
	if len(d.Merges) != 1 || len(d.Merges[0].From) != 2 {
		t.Fatalf("fusion must report one merge of both clusters: %+v", d.Merges)
	}
	if len(d.Splits) != 0 {
		t.Fatalf("no split expected: %+v", d.Splits)
	}
	if got := StoryClusters(cfg, s5); len(got.Clusters) != 1 || len(got.Clusters[0].Members) != 2 {
		t.Fatalf("corrected pair must form one cluster: %+v", got.Clusters)
	}
}

// AC-1: a late arrival that reveals a missing event extends a story; a
// correction that changes the person splits it, and the delta reports the
// split deterministically.
func TestT30CorrectionSplit(t *testing.T) {
	cfg := DefaultConfig()
	x := t30Event("John Smith", "signed", t30Base)
	y := t30Event("Robert Jones", "waived", t30Base)
	a := t30Article("a", t30Base, x, y)
	b := t30Article("b", t30Base.Add(time.Hour), x, y)
	s := t30MustAdd(t, StoryState{}, a, b)
	g := StoryClusters(cfg, s)
	if len(g.Clusters) != 1 {
		t.Fatalf("baseline must be one cluster: %+v", g.Clusters)
	}
	// Correction: article b's signing was actually a different player.
	corrected := t30Article("b", t30Base.Add(time.Hour), t30Event("Robertsmith Smith", "signed", t30Base.Add(time.Hour)), y)
	s2, err := StoryCorrect(s, corrected)
	if err != nil {
		t.Fatal(err)
	}
	d := StoryReconcile(cfg, s, s2)
	if len(d.Splits) != 1 {
		t.Fatalf("person correction must split the story: %+v", d)
	}
	if d.Splits[0].From != g.Clusters[0].ID || len(d.Splits[0].Into) != 2 {
		t.Fatalf("unexpected split shape: %+v", d.Splits[0])
	}
	// Both resulting stories keep their articles (links preserved).
	g2 := StoryClusters(cfg, s2)
	if len(g2.Clusters) != 2 {
		t.Fatalf("want two clusters after split: %+v", g2.Clusters)
	}
	// Conflicting corrections resolve last-operation-wins, deterministically.
	conflict := t30Article("b", t30Base.Add(time.Hour), x, y)
	s3, err := StoryCorrect(s2, conflict)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s3.Articles, s.Articles) || s3.Version != s.Version+2 {
		t.Fatalf("conflicting corrections must resolve to the last write: %+v", s3)
	}
	if d2 := StoryReconcile(cfg, s, s3); !d2.Empty() {
		t.Fatalf("restored state must reconcile empty: %+v", d2)
	}
}

// AC-1/idempotency: reprocessing the same article, replaying the same
// operation sequence, and removing an absent id are all no-ops; identical
// ordered states are byte-identical.
func TestT30IdempotentReplay(t *testing.T) {
	cfg := DefaultConfig()
	x := t30Event("John Smith", "signed", t30Base)
	a := t30Article("a", t30Base, x)
	s1 := t30MustAdd(t, StoryState{}, a)
	// Same article reprocessed with identical features: no change.
	s2 := t30MustAdd(t, s1, a)
	if !reflect.DeepEqual(s1, s2) {
		t.Fatalf("reprocessing must be a no-op: %+v vs %+v", s1, s2)
	}
	// Replaying the same operation sequence (with redundant no-op
	// re-adds) reproduces the state byte for byte, Version included.
	replay := StoryState{}
	replay = t30MustAdd(t, replay, a)
	replay = t30MustAdd(t, replay, a)
	replay = t30MustAdd(t, replay, t30Article("b", t30Base.Add(time.Hour), x))
	replay = t30MustAdd(t, replay, t30Article("b", t30Base.Add(time.Hour), x))
	fresh := t30MustAdd(t, StoryState{}, a)
	fresh = t30MustAdd(t, fresh, t30Article("b", t30Base.Add(time.Hour), x))
	if t30Encode(t, replay) != t30Encode(t, fresh) {
		t.Fatalf("replay diverged:\n%s\n%s", t30Encode(t, replay), t30Encode(t, fresh))
	}
	if d := StoryReconcile(cfg, fresh, replay); !d.Empty() {
		t.Fatalf("replay must reconcile empty: %+v", d)
	}
	// Removing an absent id is an idempotent no-op.
	s3, err := StoryRemove(fresh, "nope")
	if err != nil || !reflect.DeepEqual(s3, fresh) {
		t.Fatalf("absent removal must be a no-op: %v %+v", err, s3)
	}
	// Removing a present story member is a state change with a reported
	// membership delta (the article leaves the story).
	s4, err := StoryRemove(fresh, "b")
	if err != nil {
		t.Fatal(err)
	}
	d := StoryReconcile(cfg, fresh, s4)
	if d.Empty() {
		t.Fatal("removal of a story member must change the story structure")
	}
	found := false
	for _, m := range d.Memberships {
		if m.ArticleID == "b" && m.Before != "" && m.After == "" {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected b's departure in the membership delta: %+v", d.Memberships)
	}
	// Error paths: empty id rejected; correcting an absent article errors.
	if _, err := StoryAdd(StoryState{}, Features{Article: Article{ID: ""}}); !errors.Is(err, ErrEmptyArticleID) {
		t.Fatalf("empty id: %v", err)
	}
	if _, err := StoryCorrect(fresh, t30Article("ghost", t30Base, x)); !errors.Is(err, ErrUnknownArticle) {
		t.Fatalf("unknown article: %v", err)
	}
}

// AC-3/reproducibility: states built from the same article set in
// different insertion orders are equal values, and the derived groupings
// and deltas are identical. Late-arrival related stories are recorded as
// relation changes, never merged.
func TestT30OrderIndependentReproducibility(t *testing.T) {
	cfg := DefaultConfig()
	x := t30Event("John Smith", "signed", t30Base)
	y := t30Event("Robert Jones", "waived", t30Base)
	a := t30Article("a", t30Base, x)
	b := t30Article("b", t30Base.Add(time.Hour), x, y)
	c := t30Article("c", t30Base.Add(2*time.Hour), y)
	one := t30MustAdd(t, StoryState{}, a, b, c)
	two := t30MustAdd(t, StoryState{}, c, b, a)
	if t30Encode(t, one) != t30Encode(t, two) {
		t.Fatalf("insertion order changed the state:\n%s\n%s", t30Encode(t, one), t30Encode(t, two))
	}
	g := StoryClusters(cfg, one)
	if t30Encode(t, g) != t30Encode(t, StoryClusters(cfg, two)) {
		t.Fatal("grouping depends on insertion order")
	}
	// Batch equivalence: incremental derivation equals batch Group.
	if t30Encode(t, g) != t30Encode(t, newEngine(t).Group([]Features{a, b, c})) {
		t.Fatal("incremental grouping must equal batch grouping")
	}
	// Related stories (bridge case) stay separate with recorded relation
	// changes when a new article extends the shared subset.
	d := StoryReconcile(cfg, one, t30MustAdd(t, one, t30Article("d", t30Base.Add(3*time.Hour), x, y)))
	for _, rc := range d.RelationChanges {
		if rc.After == "" && rc.Before == "" {
			t.Fatalf("empty relation change recorded: %+v", rc)
		}
		if len(rc.A) == 0 || len(rc.B) == 0 {
			t.Fatalf("relation change must name both stories: %+v", rc)
		}
	}
	// The bridge stays unmerged no matter the arrival order.
	gd := StoryClusters(cfg, t30MustAdd(t, one, t30Article("d", t30Base.Add(3*time.Hour), x, y)))
	for _, cl := range gd.Clusters {
		has := map[string]bool{}
		for _, m := range cl.Members {
			has[m.ArticleID] = true
		}
		if has["a"] && has["c"] {
			t.Fatalf("bridge merged: %+v", cl)
		}
	}
	if !strings.Contains(t30Encode(t, d), "relation_changes") && len(d.RelationChanges) == 0 {
		t.Fatal("expected relation changes to be recorded")
	}
}
