package gridironintelligence

import (
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestTicket26... pins the one-to-one event matching and conflict-detection
// contract (issue #26): deterministic maximum-cardinality pairing (each
// event counted at most once), explicit hard-conflict rules for identity
// attributes, action, participants, teams, dates and statuses, and
// matched/unmatched reporting with Jaccard, overlap and decision reasons.
// Every test is offline and deterministic: no live network, no wall clock,
// structured events are constructed directly (matching never consults
// catalogues, player/coach records or learned models).

const t26Base = "2026-12-01"

// t26Time is the fixed publication instant shared by all synthetic events.
func t26Time(d time.Duration) time.Time {
	return time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC).Add(d)
}

// t26Event builds a primary asserted person event on the Miami Dolphins.
// Zero-valued optional fields stay absent: matching never fabricates
// identity.
func t26Event(person, action, origin, eventDate string) Event {
	ev := Event{
		Competition:        NFL,
		ArticleCompetition: NFL,
		Action:             action,
		Team:               "nfl.miami_dolphins",
		Status:             Asserted,
		Kind:               "person",
		Primary:            true,
		EventDate:          eventDate,
		PublishedAt:        t26Time(0),
	}
	if person != "" {
		ev.Person = &Person{Name: person, Key: strings.ToLower(person)}
	}
	if origin != "" {
		ev.Origin = origin
	}
	return ev
}

// t26Features wraps events into an article feature set with a distinct
// title per article, so no synthetic pair accidentally trips the
// duplicate-detection shortcuts.
func t26Features(id string, evs ...Event) Features {
	return Features{
		Article: Article{
			ID:          id,
			Competition: NFL,
			Title:       "ticket 26 synthetic article " + id,
			Content:     "synthetic content for article " + id,
			PublishedAt: t26Time(0),
		},
		Events: evs,
	}
}

// pairSet renders pairs as "a:b" strings for order-insensitive comparison.
func pairSet(m Match) []string {
	var out []string
	for _, p := range m.Pairs {
		out = append(out, strconv.Itoa(p.A)+":"+strconv.Itoa(p.B))
	}
	return out
}

// AC-1: one B event can never satisfy two A events. Article a carries two
// distinct IR events; article b carries one. Exactly one pair is reported
// and the unmatched A event names its conflict tag.
func TestT26OneToOneRepeatedEvent(t *testing.T) {
	e := newEngine(t)
	x := t26Features("x",
		t26Event("John Smith", "placed_on_ir", "", "2026-11-30"),
		t26Event("Robert Jones", "placed_on_ir", "", "2026-11-30"),
	)
	y := t26Features("y", t26Event("John Smith", "placed_on_ir", "", "2026-11-30"))
	m := e.Match(x, y)
	if m.Decision != Related {
		t.Fatalf("decision got %q want related: %+v", m.Decision, m)
	}
	if len(m.Pairs) != 1 || m.Pairs[0].A != 0 || m.Pairs[0].B != 0 {
		t.Fatalf("pairs got %+v want [(0,0)]", m.Pairs)
	}
	if len(m.Unmatched) != 1 || m.Unmatched[0].Article != "a" || m.Unmatched[0].Index != 1 {
		t.Fatalf("unmatched got %+v want [a:1]", m.Unmatched)
	}
	if !reflect.DeepEqual(m.Unmatched[0].Reasons, []string{"person"}) {
		t.Fatalf("unmatched reasons got %v want [person]", m.Unmatched[0].Reasons)
	}
	// Scores: n=1 pair, |A|=2, |B|=1: overlap 1/1, Jaccard 1/2.
	if m.Overlap != 1 || m.Jaccard != 0.5 {
		t.Fatalf("scores got overlap %v jaccard %v want 1 / 0.5", m.Overlap, m.Jaccard)
	}
}

// AC-1: maximum cardinality, not first-fit. Greedy first compatible-wins
// pairing matches only A1-B1 and leaves A2 unmatched; the maximum-cardinality
// pairing finds both pairs by reassignment (A1 to B2). The documented
// tie-break (lowest event indices first, reassignment allowed) makes the
// result deterministic.
func TestT26MaximumCardinalityBeatsGreedy(t *testing.T) {
	e := newEngine(t)
	x := t26Features("x",
		t26Event("John Smith", "signed", "", ""),        // A1: no origin
		t26Event("John Smith", "signed", "ny jets", ""), // A2: origin "ny jets"
	)
	y := t26Features("y",
		t26Event("John Smith", "signed", "", ""),            // B1: no origin
		t26Event("John Smith", "signed", "la chargers", ""), // B2: origin "la chargers"
	)
	// Compatible edges: A1-B1, A1-B2, A2-B1 (one-sided origin never
	// conflicts). Only A2-B2 is a hard origin conflict.
	m := e.Match(x, y)
	if len(m.Pairs) != 2 {
		t.Fatalf("pairs got %+v want 2 pairs (maximum cardinality)", m.Pairs)
	}
	if !reflect.DeepEqual(pairSet(m), []string{"0:1", "1:0"}) {
		t.Fatalf("pairs got %v want [0:1 1:0] (documented tie-break order)", pairSet(m))
	}
	if m.Decision != SameStory {
		t.Fatalf("decision got %q want same_story", m.Decision)
	}
	if m.Jaccard != 1 || m.Overlap != 1 || len(m.Unmatched) != 0 {
		t.Fatalf("full overlap expected: %+v", m)
	}
}

// AC-2: explicit conflict rules separate same-name events with different
// actions, dates, statuses or teams, and each unmatched event reports its
// conflict tag(s).
func TestT26ExplicitConflictRules(t *testing.T) {
	e := newEngine(t)
	base := t26Event("John Smith", "signed", "", "2026-11-30")
	cases := []struct {
		name  string
		other Event
		tag   string
	}{
		{"different action", func() Event { v := base; v.Action = "waived"; return v }(), "action"},
		{"different date", func() Event { v := base; v.EventDate = "2026-12-01"; return v }(), "event_date"},
		{"different team", func() Event { v := base; v.Team = "nfl.denver_broncos"; return v }(), "team"},
		{"rumored status", func() Event { v := base; v.Status = Rumored; return v }(), "status"},
		{"different competition", func() Event { v := base; v.Competition = CFL; return v }(), "competition"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := e.Match(t26Features("x", base), t26Features("y", c.other))
			if m.Decision != Separate {
				t.Fatalf("decision got %q want separate: %+v", m.Decision, m)
			}
			if len(m.Pairs) != 0 {
				t.Fatalf("conflicting events must not pair: %+v", m.Pairs)
			}
			for _, u := range m.Unmatched {
				found := false
				for _, r := range u.Reasons {
					if r == c.tag {
						found = true
					}
				}
				if !found {
					t.Fatalf("unmatched %s:%d reasons %v missing tag %q", u.Article, u.Index, u.Reasons, c.tag)
				}
			}
			if len(m.Unmatched) != 2 {
				t.Fatalf("both events must be reported unmatched: %+v", m.Unmatched)
			}
		})
	}
	// One-sided date: a dated event never auto-matches an undated one.
	m := e.Match(
		t26Features("x", t26Event("John Smith", "signed", "", "2026-11-30")),
		t26Features("y", t26Event("John Smith", "signed", "", "")),
	)
	if m.Decision != Separate || len(m.Unmatched) != 2 ||
		!reflect.DeepEqual(m.Unmatched[0].Reasons, []string{"event_date_missing"}) {
		t.Fatalf("one-sided date must not auto-match: %+v", m)
	}
	// Same names, same everything: pair.
	if m := e.Match(t26Features("x", base), t26Features("y", base)); m.Decision != SameStory {
		t.Fatalf("identical events must pair: %+v", m)
	}
}

// AC-2: family-specific identity attributes (ticket #21 fields) are hard
// conflicts when both sides carry the attribute and disagree; a missing
// attribute never fabricates a conflict (both-present rule).
func TestT26IdentityAttributeConflicts(t *testing.T) {
	e := newEngine(t)
	draft := func(year string, pick int) Event {
		v := t26Event("John Smith", "draft_declared", "", "")
		v.DraftYear = year
		v.DraftPick = pick
		return v
	}
	// Different draft years are different events.
	m := e.Match(t26Features("x", draft("2027", 10)), t26Features("y", draft("2026", 10)))
	if m.Decision != Separate || len(m.Pairs) != 0 {
		t.Fatalf("different draft years must not pair: %+v", m)
	}
	if len(m.Unmatched) != 2 || !reflect.DeepEqual(m.Unmatched[0].Reasons, []string{"identity"}) {
		t.Fatalf("identity conflict tag expected: %+v", m.Unmatched)
	}
	// Same draft year, different pick: distinct events.
	if m := e.Match(t26Features("x", draft("2026", 10)), t26Features("y", draft("2026", 20))); m.Decision != Separate {
		t.Fatalf("different draft picks must not pair: %+v", m)
	}
	// One side without the identity attribute: no fabricated conflict.
	x := t26Event("John Smith", "signed", "", "2026-11-30")
	y := t26Event("John Smith", "signed", "", "2026-11-30")
	y.Season = "2026"
	if m := e.Match(t26Features("x", x), t26Features("y", y)); m.Decision != SameStory {
		t.Fatalf("one-sided season must not conflict: %+v", m)
	}
	// Both sides with the same season: pair.
	y.Season = "2026"
	x.Season = "2026"
	if m := e.Match(t26Features("x", x), t26Features("y", y)); m.Decision != SameStory {
		t.Fatalf("equal seasons must pair: %+v", m)
	}
}

// AC-3 (additional): scores are bounded to [0,1], symmetric, and the
// zero-set behavior is explicit: no pairs means overlap and Jaccard are
// exactly 0.
func TestT26ScoresBoundedSymmetricZeroSet(t *testing.T) {
	e := newEngine(t)
	x := t26Features("x",
		t26Event("John Smith", "signed", "", "2026-11-30"),
		t26Event("Robert Jones", "waived", "", "2026-11-30"),
	)
	y := t26Features("y",
		t26Event("John Smith", "signed", "", "2026-11-30"),
		t26Event("Robert Jones", "waived", "", "2026-12-02"),
	)
	fwd, rev := e.Match(x, y), e.Match(y, x)
	if fwd.Decision != rev.Decision {
		t.Fatalf("decision asymmetric: %q vs %q", fwd.Decision, rev.Decision)
	}
	if fwd.Jaccard != rev.Jaccard || fwd.Overlap != rev.Overlap {
		t.Fatalf("scores asymmetric: %+v vs %+v", fwd, rev)
	}
	for name, m := range map[string]Match{"forward": fwd, "reverse": rev} {
		if m.Jaccard < 0 || m.Jaccard > 1 || m.Overlap < 0 || m.Overlap > 1 {
			t.Fatalf("%s scores out of bounds: %+v", name, m)
		}
	}
	// n=1, |A|=2, |B|=2: overlap 1/2, Jaccard 1/3.
	if fwd.Overlap != 0.5 || fwd.Jaccard != 1.0/3.0 {
		t.Fatalf("scores got overlap %v jaccard %v want 0.5 / 1/3", fwd.Overlap, fwd.Jaccard)
	}
	// Zero-set: disjoint events, no pairs, scores exactly 0.
	if fwd.Jaccard != 1.0/3.0 || fwd.Decision != Related {
		t.Fatalf("partial overlap expected: %+v", fwd)
	}
	z := e.Match(
		t26Features("p", t26Event("John Smith", "signed", "", "2026-11-30")),
		t26Features("q", t26Event("Robert Jones", "signed", "", "2026-11-30")),
	)
	if z.Decision != Separate || z.Overlap != 0 || z.Jaccard != 0 {
		t.Fatalf("zero-set scores must be exactly 0: %+v", z)
	}
	if len(z.Unmatched) != 2 {
		t.Fatalf("zero-set unmatched reporting expected: %+v", z.Unmatched)
	}
	// Empty candidate side: explicit no_candidate_events tag.
	empty := e.Match(t26Features("p", t26Event("John Smith", "signed", "", "")), t26Features("q"))
	if empty.Decision != Candidate {
		t.Fatalf("eventless article stays a review candidate: %+v", empty)
	}
	if len(empty.Unmatched) != 1 || !reflect.DeepEqual(empty.Unmatched[0].Reasons, []string{"no_candidate_events"}) {
		t.Fatalf("no-candidate tag expected: %+v", empty.Unmatched)
	}
}

// AC-3 (additional): textual similarity can never override a structured
// conflict. Near-identical text with one conflicting participant stays
// separate.
func TestT26TextCannotOverrideConflict(t *testing.T) {
	e := newEngine(t)
	content := "The Miami Dolphins finalized their roster decision on Monday evening after the league office review."
	x := Features{Article: Article{ID: "x", Competition: NFL, Title: "Dolphins finalize roster decision", Content: content, PublishedAt: t26Time(0)},
		Events: []Event{t26Event("John Smith", "signed", "", "2026-11-30")}}
	y := Features{Article: Article{ID: "y", Competition: NFL, Title: "Dolphins finalize roster move", Content: content, PublishedAt: t26Time(0)},
		Events: []Event{t26Event("Robert Jones", "signed", "", "2026-11-30")}}
	m := e.Match(x, y)
	if m.TextSimilarity <= 0 {
		t.Fatalf("expected high textual similarity, got %v", m.TextSimilarity)
	}
	if m.Decision != Separate || len(m.Pairs) != 0 {
		t.Fatalf("text must not override the person conflict: %+v", m)
	}
	if len(m.Unmatched) != 2 {
		t.Fatalf("unmatched reporting expected: %+v", m.Unmatched)
	}
}

// AC-3 (additional): fixed inputs give fixed outputs. Reordering the event
// slices mirrors the pair indices but never changes the decision, and
// repeated runs are identical.
func TestT26DeterministicUnderReordering(t *testing.T) {
	e := newEngine(t)
	e1 := t26Event("John Smith", "signed", "", "2026-11-30")
	e2 := t26Event("John Smith", "placed_on_ir", "", "2026-11-30")
	x := t26Features("x", e1, e2)
	y := t26Features("y", e1, e2)
	m := e.Match(x, y)
	if m.Decision != SameStory || len(m.Pairs) != 2 {
		t.Fatalf("baseline mismatch: %+v", m)
	}
	if again := e.Match(x, y); !reflect.DeepEqual(m, again) {
		t.Fatal("repeated runs differ")
	}
	// Reversed event slices mirror every pair index pair-for-pair.
	xr := t26Features("x", e2, e1)
	yr := t26Features("y", e2, e1)
	mr := e.Match(xr, yr)
	if mr.Decision != m.Decision {
		t.Fatalf("reordering changed decision: %+v vs %+v", mr, m)
	}
	var mirrored []string
	for _, p := range m.Pairs {
		mirrored = append(mirrored, strconv.Itoa(1-p.A)+":"+strconv.Itoa(1-p.B))
	}
	got := pairSet(mr)
	sort.Strings(got)
	sort.Strings(mirrored)
	if !reflect.DeepEqual(got, mirrored) {
		t.Fatalf("reordered pairs %v do not mirror %v", got, mirrored)
	}
}

// AC-3 (additional): ambiguous ties. Two identical A events against two
// identical B events admit two perfect matchings; the documented tie-break
// (lowest indices first with reassignment) deterministically yields
// (0,1),(1,0), and the result is stable across runs.
func TestT26AmbiguousTieDeterministic(t *testing.T) {
	e := newEngine(t)
	ev := t26Event("John Smith", "placed_on_ir", "", "2026-11-30")
	x := t26Features("x", ev, ev)
	y := t26Features("y", ev, ev)
	m := e.Match(x, y)
	if len(m.Pairs) != 2 {
		t.Fatalf("ambiguous tie must produce a perfect matching: %+v", m.Pairs)
	}
	if !reflect.DeepEqual(pairSet(m), []string{"0:1", "1:0"}) {
		t.Fatalf("pairs got %v want [0:1 1:0]", pairSet(m))
	}
	// Every event on both sides is used exactly once.
	usedA, usedB := map[int]bool{}, map[int]bool{}
	for _, p := range m.Pairs {
		if usedA[p.A] || usedB[p.B] {
			t.Fatalf("event counted twice: %+v", m.Pairs)
		}
		usedA[p.A], usedB[p.B] = true, true
	}
	if again := e.Match(x, y); !reflect.DeepEqual(m, again) {
		t.Fatal("tie result not deterministic")
	}
}
