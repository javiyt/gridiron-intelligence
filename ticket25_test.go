package gridironintelligence

import (
	"crypto/sha256"
	"encoding/hex"
	"reflect"
	"strings"
	"testing"
	"time"
)

// TestTicket25... pins the versioned event fingerprint contract (issue
// #25): the canonical 16-slot event key serialization, the versioned
// SHA-256 preimage "gpfp:<version>|<key>" (ARCHITECTURE.md B5,
// "Fingerprint migration policy"), the strict-fingerprint guards, the
// golden fingerprint fixture (testdata/ticket25.json ->
// testdata/golden/ticket25-fingerprints.json) and the behavioral cases the
// issue requires: repeated transactions, opposite actions, date conflicts,
// distinct games and cross-league perspectives. Every test is offline and
// deterministic: the engine runs on DefaultConfig() (embedded catalogues,
// no player/coach catalogues and no learned models, ARCHITECTURE.md
// A2/A3), with no live network and no wall clock.

// t25Address is the golden-map address of one extracted event: article id +
// action, plus the person key when the event carries a person.
func t25Address(a Article, ev Event) string {
	s := a.ID + "|" + ev.Action
	if ev.Person != nil {
		s += "|" + ev.Person.Key
	}
	return s
}

// t25Article builds an NFL article with a consumer event_date, published on
// Tuesday 2026-12-01 21:00 UTC (the ticket-#23 reference instant).
func t25Article(id, title, content, eventDate string) Article {
	return Article{
		ID:          id,
		Competition: NFL,
		Title:       title,
		Content:     content,
		PublishedAt: time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC),
		EventDate:   eventDate,
	}
}

// t25Fixture extracts every ticket25 fixture article and returns the
// features indexed by article id plus the fingerprint map over every
// extractable event: address -> hex digest, or nil when the event does not
// fingerprint.
func t25Fixture(t *testing.T) (map[string]Features, map[string]*string) {
	t.Helper()
	e := newEngine(t)
	var arts []Article
	readJSONFile(t, "testdata/ticket25.json", &arts)
	byID := make(map[string]Features, len(arts))
	fps := map[string]*string{}
	for _, a := range arts {
		f := extract(t, e, a)
		byID[a.ID] = f
		for _, ev := range f.Events {
			addr := t25Address(a, ev)
			if fp, ok := Fingerprint(ev); ok {
				v := fp
				fps[addr] = &v
			} else {
				fps[addr] = nil
			}
		}
	}
	return byID, fps
}

// AC-1: required identity fields, canonical serialization, versioned
// SHA-256. The test independently re-joins the 16 identity components in
// the documented order and re-derives the versioned digest, so any
// reordering, separator or version change breaks the pin.
func TestTicket25VersionedKeyAndFingerprint(t *testing.T) {
	if v := FingerprintVersion(); v != "1" {
		t.Fatalf("fingerprint version got %q, want \"1\"", v)
	}
	ev := Event{
		Competition: NFL,
		Action:      "draft_selected",
		Team:        "nfl.miami_dolphins",
		Opponent:    "nfl.denver_broncos",
		Origin:      "nfl.jaguars",
		Person:      &Person{Name: "John Smith", Key: "john smith"},
		Status:      Asserted,
		EventDate:   "2026-11-28",
		Season:      "2026",
		GameID:      "g-1",
		DraftYear:   "2026",
		DraftRound:  2,
		DraftPick:   10,
		Award:       "AP MVP",
		Sanction:    "personal conduct policy",
		RuleID:      "Rule 12.3.1",
		Kind:        "person",
		Primary:     true,
		Date:        &EventDateInfo{Date: "2026-11-28", Precision: DatePrecisionDay, Uncertainty: DateUncertaintyVerified, Provenance: DateProvenanceArticleEventDate},
		PublishedAt: time.Date(2026, 12, 2, 0, 0, 0, 0, time.UTC),
		Evidence:    []Evidence{},
	}
	wantKey := strings.Join([]string{
		"NFL", "draft_selected", "nfl.miami_dolphins", "nfl.denver_broncos", "nfl.jaguars",
		"john smith", "asserted", "2026-11-28", "2026", "g-1", "2026", "2", "10",
		"AP MVP", "personal conduct policy", "Rule 12.3.1",
	}, "|")
	if got := EventKey(ev); got != wantKey {
		t.Fatalf("canonical event key serialization:\ngot  %s\nwant %s", got, wantKey)
	}
	sum := sha256.Sum256([]byte("gpfp:" + FingerprintVersion() + "|" + wantKey))
	wantFP := hex.EncodeToString(sum[:])
	if got, ok := Fingerprint(ev); !ok || got != wantFP {
		t.Fatalf("versioned fingerprint got (%q, %v), want (%q, true)", got, ok, wantFP)
	}
}

// AC-1/AC-4: the golden fingerprint file pins version, serialization and
// stable identity end to end. Every extractable fixture event must match
// its committed digest; every golden null pins an abstention (no
// extractable event may carry that address with a fingerprint); no
// extracted event may go unpinned.
func TestTicket25GoldenFingerprints(t *testing.T) {
	e := newEngine(t)
	var arts []Article
	readJSONFile(t, "testdata/ticket25.json", &arts)
	want := map[string]*string{}
	readJSONFile(t, "testdata/golden/ticket25-fingerprints.json", &want)
	got := map[string]*string{}
	saw := map[string]bool{}
	for _, a := range arts {
		f := extract(t, e, a)
		for _, ev := range f.Events {
			addr := t25Address(a, ev)
			saw[addr] = true
			if fp, ok := Fingerprint(ev); ok {
				v := fp
				got[addr] = &v
			} else {
				got[addr] = nil
			}
		}
	}
	for addr, w := range want {
		if w == nil {
			if saw[addr] {
				t.Fatalf("abstention address %s has an extracted fingerprintable event", addr)
			}
			got[addr] = nil
		}
	}
	for addr := range saw {
		if _, ok := want[addr]; !ok {
			t.Fatalf("extracted event address %s is not pinned by the golden", addr)
		}
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("fingerprints differ from golden:\ngot:\n%s", diffJSON(t, got, want))
	}
}

// AC-2: missing or ambiguous identity is excluded from exact-match
// fingerprints. Realistic date-model shapes from ticket #23 (week, season,
// unverified day) plus status, primary, person and team guards.
func TestTicket25AmbiguousIdentityNoFingerprint(t *testing.T) {
	base := func() Event {
		return Event{
			Competition: NFL, Action: "signed", Team: "nfl.miami_dolphins",
			Person: &Person{Name: "John Smith", Key: "john smith"},
			Status: Asserted, EventDate: "2026-11-30",
			Kind: "person", Primary: true,
			Date: &EventDateInfo{Date: "2026-11-30", Precision: DatePrecisionDay,
				Uncertainty: DateUncertaintyVerified, Provenance: DateProvenanceArticleEventDate},
		}
	}
	cases := []struct {
		name   string
		ev     Event
		finger bool
	}{
		{"verified day fingerprints", base(), true},
		{"week scope does not", func() Event {
			v := base()
			v.EventDate = ""
			v.Date = &EventDateInfo{Date: "2026-W48", Precision: DatePrecisionWeek, Uncertainty: DateUncertaintyMedium}
			return v
		}(), false},
		{"season scope does not", func() Event {
			v := base()
			v.EventDate = ""
			v.Date = &EventDateInfo{Precision: DatePrecisionSeason, Uncertainty: DateUncertaintyLow, Retrospective: true}
			return v
		}(), false},
		{"month precision does not", func() Event {
			v := base()
			v.EventDate = ""
			v.Date = &EventDateInfo{Precision: DatePrecisionMonth, Uncertainty: DateUncertaintyMedium}
			return v
		}(), false},
		{"unverified day does not", func() Event { v := base(); v.Date.Uncertainty = DateUncertaintyMedium; return v }(), false},
		{"low-uncertainty in-text day does not", func() Event { v := base(); v.Date.Uncertainty = DateUncertaintyLow; return v }(), false},
		{"retrospective verified day does not", func() Event { v := base(); v.Date.Retrospective = true; return v }(), false},
		{"no resolved date does not", func() Event { v := base(); v.EventDate = ""; v.Date = nil; return v }(), false},
		{"planned status does not", func() Event { v := base(); v.Status = Planned; return v }(), false},
		{"rumored status does not", func() Event { v := base(); v.Status = Rumored; return v }(), false},
		{"denied status does not", func() Event { v := base(); v.Status = Denied; return v }(), false},
		{"non-primary event does not", func() Event { v := base(); v.Primary = false; return v }(), false},
		{"person kind without person does not", func() Event { v := base(); v.Person = nil; return v }(), false},
		{"teamless person event does not", func() Event { v := base(); v.Team = ""; return v }(), false},
		{"league kind without team fingerprints", func() Event {
			v := base()
			v.Kind = "league"
			v.Action = "rule_change"
			v.Person = nil
			v.Team = ""
			v.RuleID = "no-huddle rule"
			return v
		}(), true},
		{"draft declaration without team fingerprints", func() Event { v := base(); v.Action = "draft_declared"; v.Team = ""; v.DraftYear = "2026"; return v }(), true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, ok := Fingerprint(c.ev); ok != c.finger {
				t.Fatalf("want fingerprint=%v, got %+v", c.finger, c.ev)
			}
		})
	}
}

// AC-2: temporal matching stays separate from identity. Identical identity
// on different verified dates fingerprints both events as distinct and
// matches separate; a dateless side never matches a dated one (the
// publication window does not stand in for a missing date, ticket #23).
func TestTicket25TemporalMatchingSeparateFromIdentity(t *testing.T) {
	e := newEngine(t)
	a := datedArticle("t25-dated-a", NFL, "Dolphins sign John Smith", "", "2026-12-01")
	b := datedArticle("t25-dated-b", NFL, "Dolphins sign John Smith", "", "2026-12-02")
	c := article("t25-undated", NFL, "Dolphins sign John Smith", "")
	x, y, z := extract(t, e, a), extract(t, e, b), extract(t, e, c)
	ea, eb := findAction(x, "signed"), findAction(y, "signed")
	ec := findAction(z, "signed")
	if len(ea) != 1 || len(eb) != 1 || len(ec) != 1 {
		t.Fatalf("want one signed event each, got %+v %+v %+v", x.Events, y.Events, z.Events)
	}
	pa, oka := Fingerprint(ea[0])
	pb, okb := Fingerprint(eb[0])
	if !oka || !okb {
		t.Fatalf("verified dated events must fingerprint: %+v %+v", ea[0], eb[0])
	}
	if pa == pb {
		t.Fatal("identical identity on different dates must produce different fingerprints")
	}
	if _, ok := Fingerprint(ec[0]); ok {
		t.Fatal("undated event must not fingerprint")
	}
	if m := e.Match(x, y); m.Decision != Separate {
		t.Fatalf("different verified dates must stay separate: %+v", m)
	}
	if m := e.Match(x, z); m.Decision != Separate {
		t.Fatalf("one-sided date must stay separate: %+v", m)
	}
}

// AC-3: repeated transactions, opposite actions, date conflicts and
// distinct games between the same teams.
func TestTicket25RepeatedOppositeDateConflictsDistinctGames(t *testing.T) {
	e := newEngine(t)
	byID, _ := t25Fixture(t)

	// (a) Repeated transaction, same verified date: rephrased articles
	// produce equal fingerprints and one story.
	ir1, ir2 := byID["ir-1"], byID["ir-2"]
	if len(ir1.Events) != 1 || len(ir2.Events) != 1 {
		t.Fatalf("want one IR event each, got %+v %+v", ir1.Events, ir2.Events)
	}
	p1, ok1 := Fingerprint(ir1.Events[0])
	p2, ok2 := Fingerprint(ir2.Events[0])
	if !ok1 || !ok2 || p1 != p2 {
		t.Fatalf("repeated transaction must fingerprint identically: (%q,%v) vs (%q,%v)", p1, ok1, p2, ok2)
	}
	if m := e.Match(ir1, ir2); m.Decision != SameStory {
		t.Fatalf("repeated transaction must be one story: %+v", m)
	}

	// (b) Opposite action, same date: distinct fingerprints, separate.
	act := byID["act"]
	if len(act.Events) != 1 || act.Events[0].Action != "activated_from_ir" {
		t.Fatalf("want the activation event, got %+v", act.Events)
	}
	pa, oka := Fingerprint(act.Events[0])
	if !oka || p1 == pa {
		t.Fatalf("opposite action must fingerprint differently: (%q,%v) vs (%q,%v)", pa, oka, p1, ok1)
	}
	if m := e.Match(ir1, act); m.Decision != Separate {
		t.Fatalf("opposite actions must stay separate: %+v", m)
	}

	// (c) Date conflict: the consumer event_date wins over the conflicting
	// in-text day but is downgraded to medium uncertainty, a warning is
	// recorded and the event never fingerprints (it is not verified).
	fc := extract(t, e, t25Article("t25-conflict", "Dolphins roster move",
		"The Miami Dolphins signed John Smith on November 30, 2026.", "2026-12-01"))
	evs := findAction(fc, "signed")
	if len(evs) != 1 {
		t.Fatalf("want one signed event, got %+v", fc.Events)
	}
	d := evs[0].Date
	if d == nil || d.Date != "2026-12-01" || d.Uncertainty != DateUncertaintyMedium || d.Retrospective {
		t.Fatalf("conflict must keep the article date at medium uncertainty: %+v", d)
	}
	found := false
	for _, w := range fc.Warnings {
		if strings.Contains(w, "conflicting dates") {
			found = true
		}
	}
	if !found {
		t.Fatalf("want conflicting-dates warning, got %v", fc.Warnings)
	}
	if _, ok := Fingerprint(evs[0]); ok {
		t.Fatal("conflicting-date event must not fingerprint (not verified)")
	}

	// (d) Distinct games, same teams, different verified dates: different
	// fingerprints, separate; the undated game abstains entirely.
	ga, gb, gc := byID["game-a"], byID["game-b"], byID["game-c"]
	if len(ga.Events) != 1 || len(gb.Events) != 1 {
		t.Fatalf("want one game event each, got %+v %+v", ga.Events, gb.Events)
	}
	ga1, oka := Fingerprint(ga.Events[0])
	ga2, okb := Fingerprint(gb.Events[0])
	if !oka || !okb || ga1 == ga2 {
		t.Fatalf("distinct games must fingerprint differently: (%q,%v) vs (%q,%v)", ga1, oka, ga2, okb)
	}
	if m := e.Match(ga, gb); m.Decision != Separate {
		t.Fatalf("distinct games must stay separate: %+v", m)
	}
	if len(gc.Events) != 0 {
		t.Fatalf("undated game result must abstain, got %+v", gc.Events)
	}
	if len(gc.Warnings) == 0 {
		t.Fatal("undated game abstention must record a warning")
	}
}

// AC-4: cross-league perspectives. The canonical action competition (the
// resolved team's league) is the keyed identity, not the article
// competition: two articles from different leagues describing the same
// cross-league selection fingerprint identically and match as one story,
// while same-text signings with different canonical team ids must not
// collide.
func TestTicket25CrossLeagueFingerprintCollision(t *testing.T) {
	e := newEngine(t)
	byID, _ := t25Fixture(t)

	x1, x2 := byID["cross-1"], byID["cross-2"]
	if len(x1.Events) != 1 || len(x2.Events) != 1 {
		t.Fatalf("want one draft event each, got %+v %+v", x1.Events, x2.Events)
	}
	e1, e2 := x1.Events[0], x2.Events[0]
	if e1.ArticleCompetition != NCAA || e2.ArticleCompetition != NFL {
		t.Fatalf("fixture articles must be cross-league: %q vs %q", e1.ArticleCompetition, e2.ArticleCompetition)
	}
	if !e1.CrossLeague || !e2.CrossLeague {
		t.Fatalf("both selection events must be cross-league: %+v %+v", e1, e2)
	}
	if e1.Competition != e2.Competition {
		t.Fatalf("canonical action competition must agree across article leagues: %q vs %q", e1.Competition, e2.Competition)
	}
	p1, ok1 := Fingerprint(e1)
	p2, ok2 := Fingerprint(e2)
	if !ok1 || !ok2 || p1 != p2 {
		t.Fatalf("same cross-league selection must fingerprint identically: (%q,%v) vs (%q,%v)", p1, ok1, p2, ok2)
	}
	if m := e.Match(x1, x2); m.Decision != SameStory {
		t.Fatalf("cross-league perspectives of one selection must be one story: %+v", m)
	}

	y1, y2 := byID["cross-3"], byID["cross-4"]
	if len(y1.Events) != 1 || len(y2.Events) != 1 {
		t.Fatalf("want one signed event each, got %+v %+v", y1.Events, y2.Events)
	}
	f1, okf1 := Fingerprint(y1.Events[0])
	f2, okf2 := Fingerprint(y2.Events[0])
	if !okf1 || !okf2 {
		t.Fatalf("dated signings must fingerprint: %+v %+v", y1.Events[0], y2.Events[0])
	}
	if f1 == f2 {
		t.Fatalf("NFL and CFL team ids must not collide: %s", f1)
	}
	if m := e.Match(y1, y2); m.Decision != Separate {
		t.Fatalf("different canonical teams must stay separate: %+v", m)
	}
}

// AC-4: negative fixtures. The fixed 16-slot layout makes omitted fields
// unambiguous: empty vs populated slots always produce different keys.
// The separator limitation is pinned, not fixed: the "|" join has no
// per-component escaping, so a value containing the separator can collide
// with a different field split. Today's identity fields are controlled
// tokens (team ids, dates, person keys) that never carry "|"; a future
// free-text identity field must ship an unambiguous encoding in a new
// fingerprint version (ARCHITECTURE.md B5).
func TestTicket25KeySeparatorAndOmissionCollisions(t *testing.T) {
	// Separator limitation: action "x" + team "a|b" and action "x|a" +
	// team "b" serialize to the same naive join. This documents the
	// boundary the migration policy guards; changing it would require a
	// new fingerprint version, not a silent key change.
	sep1 := Event{Competition: NFL, Action: "x", Team: "a|b", Status: Asserted, Kind: "person"}
	sep2 := Event{Competition: NFL, Action: "x|a", Team: "b", Status: Asserted, Kind: "person"}
	if EventKey(sep1) != EventKey(sep2) {
		t.Fatalf("unescaped separator collision behavior changed without a new fingerprint version:\n%s\n%s", EventKey(sep1), EventKey(sep2))
	}

	base := Event{Competition: NFL, Action: "signed", Team: "nfl.miami_dolphins", Status: Asserted, Kind: "person", Person: &Person{Name: "John Smith", Key: "john smith"}}
	noTeam := base
	noTeam.Team = ""
	if EventKey(base) == EventKey(noTeam) {
		t.Fatal("empty vs populated team slot must produce different keys")
	}
	noPerson := base
	noPerson.Person = nil
	if EventKey(base) == EventKey(noPerson) {
		t.Fatal("present vs absent person must produce different keys")
	}
	draftBare := Event{Competition: NFL, Action: "draft_selected", Team: "nfl.miami_dolphins", Status: Asserted, Kind: "person", Person: &Person{Name: "John Smith", Key: "john smith"}}
	draftFull := draftBare
	draftFull.DraftRound = 2
	if EventKey(draftBare) == EventKey(draftFull) {
		t.Fatal("draft round 0 vs 2 must produce different keys")
	}
}

// AC-5: deterministic fingerprints for fixed input. Every fixture article
// extracts identically on repeated runs, every fingerprint is
// byte-identical across runs and matches the committed golden.
func TestTicket25FingerprintDeterminism(t *testing.T) {
	e := newEngine(t)
	var arts []Article
	readJSONFile(t, "testdata/ticket25.json", &arts)
	var golden map[string]*string
	readJSONFile(t, "testdata/golden/ticket25-fingerprints.json", &golden)
	for _, a := range arts {
		first := extract(t, e, a)
		again := extract(t, e, a)
		if !reflect.DeepEqual(first, again) {
			t.Fatalf("article %s extraction not stable:\ngot:\n%s", a.ID, diffJSON(t, first, again))
		}
		for i, ev := range first.Events {
			addr := t25Address(a, ev)
			f1, ok1 := Fingerprint(ev)
			f2, ok2 := Fingerprint(again.Events[i])
			if ok1 != ok2 || f1 != f2 {
				t.Fatalf("article %s fingerprint not stable: (%q,%v) vs (%q,%v)", a.ID, f1, ok1, f2, ok2)
			}
			want, pinned := golden[addr]
			if !pinned {
				t.Fatalf("article %s event %s is not pinned by the golden", a.ID, addr)
			}
			if want == nil {
				if ok1 {
					t.Fatalf("golden abstention %s fingerprinted %q", addr, f1)
				}
				continue
			}
			if !ok1 || f1 != *want {
				t.Fatalf("golden mismatch %s: got (%q,%v) want %q", addr, f1, ok1, *want)
			}
		}
	}
}

// AC-8 (coverage gate): every Fingerprint guard branch is exercised on its
// own so the guard set cannot drift silently. Each single-mutation case
// must fail to fingerprint; the all-pass case must produce the
// independently re-derived versioned digest; the league and
// draft_declared team exceptions must fingerprint.
func TestTicket25GuardCoverage(t *testing.T) {
	base := func() Event {
		return Event{
			Competition: NFL, Action: "signed", Team: "nfl.miami_dolphins",
			Person: &Person{Name: "John Smith", Key: "john smith"},
			Status: Asserted, EventDate: "2026-11-30",
			Kind: "person", Primary: true,
			Date: &EventDateInfo{Date: "2026-11-30", Precision: DatePrecisionDay,
				Uncertainty: DateUncertaintyVerified, Provenance: DateProvenanceArticleEventDate},
		}
	}
	branches := []struct {
		name   string
		mutate func(*Event)
	}{
		{"nil date", func(v *Event) { v.Date = nil }},
		{"non-day precision", func(v *Event) { v.Date.Precision = DatePrecisionMonth }},
		{"week precision", func(v *Event) { v.Date.Precision = DatePrecisionWeek }},
		{"season precision", func(v *Event) { v.Date.Precision = DatePrecisionSeason }},
		{"unverified uncertainty", func(v *Event) { v.Date.Uncertainty = DateUncertaintyLow }},
		{"medium uncertainty", func(v *Event) { v.Date.Uncertainty = DateUncertaintyMedium }},
		{"retrospective date", func(v *Event) { v.Date.Retrospective = true }},
		{"empty event date", func(v *Event) { v.EventDate = "" }},
		{"planned status", func(v *Event) { v.Status = Planned }},
		{"rumored status", func(v *Event) { v.Status = Rumored }},
		{"denied status", func(v *Event) { v.Status = Denied }},
		{"non-primary event", func(v *Event) { v.Primary = false }},
		{"person kind without person", func(v *Event) { v.Person = nil }},
		{"teamless event", func(v *Event) { v.Team = "" }},
	}
	for _, b := range branches {
		t.Run(b.name, func(t *testing.T) {
			v := base()
			b.mutate(&v)
			if _, ok := Fingerprint(v); ok {
				t.Fatalf("guard branch %q must not fingerprint: %+v", b.name, v)
			}
		})
	}
	t.Run("all guards pass", func(t *testing.T) {
		v := base()
		sum := sha256.Sum256([]byte("gpfp:" + FingerprintVersion() + "|" + EventKey(v)))
		want := hex.EncodeToString(sum[:])
		if got, ok := Fingerprint(v); !ok || got != want {
			t.Fatalf("got (%q,%v), want (%q,true)", got, ok, want)
		}
	})
	t.Run("league kind without team", func(t *testing.T) {
		v := base()
		v.Kind = "league"
		v.Team = ""
		v.Person = nil
		if _, ok := Fingerprint(v); !ok {
			t.Fatalf("league-kind event without team must fingerprint: %+v", v)
		}
	})
	t.Run("draft declaration without team", func(t *testing.T) {
		v := base()
		v.Action = "draft_declared"
		v.Team = ""
		if _, ok := Fingerprint(v); !ok {
			t.Fatalf("draft declaration without team must fingerprint: %+v", v)
		}
	})
}
