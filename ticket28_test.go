package gridironintelligence

import (
	"testing"
	"time"
)

// TestTicket28... pins the strengthened temporal and cross-competition
// matching policies (issue #28): per-event-family configurable time
// windows with inclusive boundaries, known event dates taking precedence
// over publication time, conflicting known dates overriding proximity,
// same-competition-by-default with cross-league matching only for
// explicitly supported events carrying consistent origin/destination
// evidence, and the pinned examples: NFL/UFL and NCAA/NFL coverage,
// same-name teams (Detroit Lions vs BC Lions) and repeated same-player
// transactions near the window boundary. Every test is offline and
// deterministic: fixed instants, no wall clock, no network.

// t28Engine builds an engine with a modified configuration on top of the
// catalogue defaults (deep-copied by the engine, so the caller's map can
// never leak into the live engine).
func t28Engine(t *testing.T, mutate func(*Config)) *Engine {
	t.Helper()
	cfg := DefaultConfig()
	if mutate != nil {
		mutate(&cfg)
	}
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// t28Event builds a primary asserted person event with an explicit
// publication instant; zero-valued optional fields stay absent.
func t28Event(person, action, team, competition string, published time.Time, eventDate, origin string) Event {
	ev := Event{
		Competition:        Competition(competition),
		ArticleCompetition: Competition(competition),
		Action:             action,
		Team:               team,
		Status:             Asserted,
		Kind:               "person",
		Primary:            true,
		PublishedAt:        published,
		EventDate:          eventDate,
	}
	if person != "" {
		ev.Person = &Person{Name: person, Key: "person:" + person}
	}
	if origin != "" {
		ev.Origin = origin
	}
	return ev
}

func t28Features(id, competition string, published time.Time, evs ...Event) Features {
	for i := range evs {
		evs[i].ArticleCompetition = Competition(competition)
	}
	return Features{
		Article: Article{
			ID:          id,
			Competition: Competition(competition),
			Title:       "ticket 28 synthetic article " + id,
			Content:     "synthetic content for article " + id,
			PublishedAt: published,
		},
		Events: evs,
	}
}

var t28Base = time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC)

// AC-1: the window boundary is inclusive and measured on publication time:
// exactly window_hours apart matches, one second beyond does not (and
// reports the time_window conflict tag).
func TestT28ExactWindowBoundary(t *testing.T) {
	e := newEngine(t) // window_hours = 48
	within := t28Event("John Smith", "signed", "nfl.miami_dolphins", "NFL", t28Base.Add(48*time.Hour), "", "")
	edge := t28Features("edge", "NFL", t28Base.Add(48*time.Hour), within)
	base := t28Features("base", "NFL", t28Base, t28Event("John Smith", "signed", "nfl.miami_dolphins", "NFL", t28Base, "", ""))
	if m := e.Match(base, edge); m.Decision != SameStory {
		t.Fatalf("exactly 48h apart must match: %+v", m)
	}
	over := t28Event("John Smith", "signed", "nfl.miami_dolphins", "NFL", t28Base.Add(48*time.Hour+time.Second), "", "")
	overF := t28Features("over", "NFL", t28Base.Add(48*time.Hour+time.Second), over)
	m := e.Match(base, overF)
	if m.Decision != Separate {
		t.Fatalf("48h+1s apart must be separate: %+v", m)
	}
	if !hasReason(m.Unmatched, "time_window") {
		t.Fatalf("expected time_window tag: %+v", m.Unmatched)
	}
}

func hasReason(us []UnmatchedEvent, tag string) bool {
	for _, u := range us {
		for _, r := range u.Reasons {
			if r == tag {
				return true
			}
		}
	}
	return false
}

// AC-1: per-family windows override the global default. person events get
// a 24h window while the global stays 48h; the same instants that matched
// under the global window are now separate, and a game-family event still
// uses the global window (no override configured).
func TestT28PerFamilyWindow(t *testing.T) {
	e := t28Engine(t, func(c *Config) {
		c.WindowHoursByKind = map[string]int{"person": 24}
	})
	base := t28Features("base", "NFL", t28Base, t28Event("John Smith", "signed", "nfl.miami_dolphins", "NFL", t28Base, "", ""))
	at30 := t28Base.Add(30 * time.Hour)
	narrow := t28Features("narrow", "NFL", at30, t28Event("John Smith", "signed", "nfl.miami_dolphins", "NFL", at30, "", ""))
	if m := e.Match(base, narrow); m.Decision != Separate || !hasReason(m.Unmatched, "time_window") {
		t.Fatalf("person window 24h must reject 30h: %+v", m)
	}
	// Fallback: team_pair has no override, so it keeps the global 48h.
	pairBase := Event{Competition: NFL, ArticleCompetition: NFL, Action: "game_win", Team: "nfl.miami_dolphins", Opponent: "nfl.buffalo_bills", Status: Asserted, Kind: "team_pair", Primary: true, EventDate: "2026-11-30", PublishedAt: t28Base}
	pair30 := Event{Competition: NFL, ArticleCompetition: NFL, Action: "game_win", Team: "nfl.miami_dolphins", Opponent: "nfl.buffalo_bills", Status: Asserted, Kind: "team_pair", Primary: true, EventDate: "2026-11-30", PublishedAt: at30}
	if m := e.Match(t28Features("pb", "NFL", t28Base, pairBase), t28Features("p30", "NFL", at30, pair30)); m.Decision != SameStory {
		t.Fatalf("team_pair must fall back to the global 48h window: %+v", m)
	}
	// Negative per-family values are rejected at configuration time.
	if _, err := New(Config{WindowHours: 48, WindowHoursByKind: map[string]int{"person": -1}}); err == nil {
		t.Fatal("negative window_hours_by_kind must be rejected")
	}
}

// AC-1: a known event date takes precedence over publication time: equal
// verified dates match regardless of publication distance.
func TestT28EventDatePreferredOverPublication(t *testing.T) {
	e := newEngine(t)
	a := t28Features("a", "NFL", t28Base, t28Event("John Smith", "signed", "nfl.miami_dolphins", "NFL", t28Base, "2026-11-20", ""))
	b := t28Features("b", "NFL", t28Base.Add(2000*time.Hour), t28Event("John Smith", "signed", "nfl.miami_dolphins", "NFL", t28Base.Add(2000*time.Hour), "2026-11-20", ""))
	if m := e.Match(a, b); m.Decision != SameStory {
		t.Fatalf("equal known event dates must match across distant publications: %+v", m)
	}
}

// AC-1: a known conflicting date overrides proximity: published an hour
// apart but different verified dates are separate (event_date conflict).
func TestT28ConflictingDatesOverrideProximity(t *testing.T) {
	e := newEngine(t)
	a := t28Features("a", "NFL", t28Base, t28Event("John Smith", "signed", "nfl.miami_dolphins", "NFL", t28Base, "2026-11-20", ""))
	b := t28Features("b", "NFL", t28Base.Add(time.Hour), t28Event("John Smith", "signed", "nfl.miami_dolphins", "NFL", t28Base.Add(time.Hour), "2026-11-21", ""))
	m := e.Match(a, b)
	if m.Decision != Separate {
		t.Fatalf("conflicting known dates must override proximity: %+v", m)
	}
	if !hasReason(m.Unmatched, "event_date") {
		t.Fatalf("expected event_date tag: %+v", m.Unmatched)
	}
}

// AC-1/missing endpoints: a one-sided verified date never auto-matches;
// the publication window must not stand in for a missing event date.
func TestT28MissingDateEndpoint(t *testing.T) {
	e := newEngine(t)
	a := t28Features("a", "NFL", t28Base, t28Event("John Smith", "signed", "nfl.miami_dolphins", "NFL", t28Base, "", ""))
	b := t28Features("b", "NFL", t28Base.Add(time.Hour), t28Event("John Smith", "signed", "nfl.miami_dolphins", "NFL", t28Base.Add(time.Hour), "2026-11-20", ""))
	m := e.Match(a, b)
	if m.Decision != Separate || !hasReason(m.Unmatched, "event_date_missing") {
		t.Fatalf("one-sided date must not auto-match: %+v %+v", m, m.Unmatched)
	}
}

// AC-2: cross-league. NCAA/NFL draft selection (explicitly supported
// rule) matches when both perspectives carry consistent origin evidence
// or both leave the optional endpoint empty; a non-supported rule
// (placed_on_ir) reported across competitions never matches.
func TestT28CrossLeagueAllowDeny(t *testing.T) {
	e := newEngine(t)
	draft := func(ac, origin string, published time.Time) Event {
		return Event{Competition: NFL, ArticleCompetition: Competition(ac), Action: "draft_selected", Team: "nfl.miami_dolphins", Status: Asserted, Kind: "person", Primary: true, PublishedAt: published, CrossLeague: true, Origin: origin, Person: &Person{Name: "John Smith", Key: "person:john smith"}}
	}
	ncaa := t28Features("ncaa", "NCAA", t28Base, draft("NCAA", "", t28Base))
	nfl := t28Features("nfl", "NFL", t28Base.Add(2*time.Hour), draft("NFL", "", t28Base.Add(2*time.Hour)))
	if m := e.Match(ncaa, nfl); m.Decision != SameStory {
		t.Fatalf("supported cross-league draft selection must match: %+v", m)
	}
	// Consistent explicit origin evidence also matches.
	ncaa2 := t28Features("ncaa2", "NCAA", t28Base, draft("NCAA", "ncaa", t28Base))
	nfl2 := t28Features("nfl2", "NFL", t28Base.Add(2*time.Hour), draft("NFL", "ncaa", t28Base.Add(2*time.Hour)))
	if m := e.Match(ncaa2, nfl2); m.Decision != SameStory {
		t.Fatalf("consistent origin evidence must match: %+v", m)
	}
	// One-sided origin: missing endpoint evidence -> conflict.
	nfl3 := t28Features("nfl3", "NFL", t28Base.Add(2*time.Hour), draft("NFL", "ncaa", t28Base.Add(2*time.Hour)))
	m := e.Match(ncaa, nfl3)
	if m.Decision != Separate || !hasReason(m.Unmatched, "origin_missing") {
		t.Fatalf("one-sided origin must conflict cross-league: %+v %+v", m, m.Unmatched)
	}
	// Disagreeing origins conflict too.
	nfl4 := t28Features("nfl4", "NFL", t28Base.Add(2*time.Hour), draft("NFL", "ufl", t28Base.Add(2*time.Hour)))
	if m := e.Match(ncaa2, nfl4); m.Decision != Separate || !hasReason(m.Unmatched, "origin") {
		t.Fatalf("disagreeing origin must conflict: %+v %+v", m, m.Unmatched)
	}
	// Non-supported rule across competitions: article_competition conflict.
	ir := func(ac string) Event {
		return Event{Competition: NFL, ArticleCompetition: Competition(ac), Action: "placed_on_ir", Team: "nfl.miami_dolphins", Status: Asserted, Kind: "person", Primary: true, PublishedAt: t28Base, Person: &Person{Name: "John Smith", Key: "person:john smith"}}
	}
	m = e.Match(t28Features("ira", "NFL", t28Base, ir("NFL")), t28Features("irb", "NCAA", t28Base, ir("NCAA")))
	if m.Decision != Separate || !hasReason(m.Unmatched, "article_competition") {
		t.Fatalf("unsupported cross-league rule must be denied: %+v %+v", m, m.Unmatched)
	}
}

// AC-2/AC-3: NFL/UFL coverage. The same player signing with an NFL team
// and with a UFL team are distinct events (team catalogue competition),
// even with identical wording published on different days.
func TestT28NFLUFLSigningAreDistinct(t *testing.T) {
	e := newEngine(t)
	nflF := t28Features("nfLA", "NFL", t28Base, t28Event("John Smith", "signed", "nfl.miami_dolphins", "NFL", t28Base, "", ""))
	uflF := t28Features("uflA", "UFL", t28Base.Add(24*time.Hour), t28Event("John Smith", "signed", "ufl.example_team", "UFL", t28Base.Add(24*time.Hour), "", ""))
	m := e.Match(nflF, uflF)
	if m.Decision != Separate {
		t.Fatalf("NFL and UFL signings must be distinct events: %+v", m)
	}
	if !hasReason(m.Unmatched, "team") && !hasReason(m.Unmatched, "competition") {
		t.Fatalf("expected team/competition conflict: %+v", m.Unmatched)
	}
}

// AC-3: same-name teams across leagues never merge: Detroit Lions (NFL)
// vs BC Lions (CFL), both game_win headlines with shared vocabulary.
func TestT28SameNameTeamsDifferentLeagues(t *testing.T) {
	e := newEngine(t)
	lions := func(comp, team string, published time.Time) Features {
		ev := Event{Competition: Competition(comp), ArticleCompetition: Competition(comp), Action: "game_win", Team: team, Opponent: "other.team", Status: Asserted, Kind: "team_pair", Primary: true, EventDate: "2026-11-29", PublishedAt: published}
		return t28Features(comp+"-game", comp, published, ev)
	}
	nflGame := lions("NFL", "nfl.detroit_lions", t28Base)
	cflGame := lions("CFL", "cfl.bc_lions", t28Base.Add(30*time.Hour))
	m := e.Match(nflGame, cflGame)
	if m.Decision != Separate {
		t.Fatalf("Detroit Lions (NFL) and BC Lions (CFL) must never merge: %+v", m)
	}
	// End-to-end: extraction resolves the same names to league-scoped team
	// identities, so the same headline wording stays separate.
	a := extract(t, e, article("t28-nfl", NFL, "Detroit Lions win", ""))
	b := extract(t, e, article("t28-cfl", CFL, "BC Lions win", ""))
	m = e.Match(a, b)
	if m.Decision == SameStory || m.Decision == Related {
		t.Fatalf("same-name teams must not merge end-to-end: %+v", m)
	}
}

// AC-3: repeated same-player transaction near the window boundary. Two
// reports of one signing inside the window merge; a repeat past the
// boundary (or with a different known date) stays separate.
func TestT28RepeatedTransactionNearBoundary(t *testing.T) {
	e := newEngine(t)
	first := t28Event("John Smith", "signed", "nfl.miami_dolphins", "NFL", t28Base, "", "")
	inside := t28Event("John Smith", "signed", "nfl.miami_dolphins", "NFL", t28Base.Add(47*time.Hour), "", "")
	outside := t28Event("John Smith", "signed", "nfl.miami_dolphins", "NFL", t28Base.Add(49*time.Hour), "", "")
	base := t28Features("base", "NFL", t28Base, first)
	if m := e.Match(base, t28Features("in", "NFL", t28Base.Add(47*time.Hour), inside)); m.Decision != SameStory {
		t.Fatalf("repeat inside the window must merge: %+v", m)
	}
	m := e.Match(base, t28Features("out", "NFL", t28Base.Add(49*time.Hour), outside))
	if m.Decision != Separate || !hasReason(m.Unmatched, "time_window") {
		t.Fatalf("repeat past the window must stay separate: %+v %+v", m, m.Unmatched)
	}
	// Deterministic: identical inputs produce identical decisions.
	for i := 0; i < 3; i++ {
		if m2 := e.Match(base, t28Features("out", "NFL", t28Base.Add(49*time.Hour), outside)); m2.Decision != m.Decision {
			t.Fatal("decision not deterministic")
		}
	}
}
