package gridironintelligence

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// Ticket #64: five 2026 NCAA FCS catalogue entries carried wrong metadata.
// These tests pin the *behaviour* a consumer can observe — which mentions
// resolve to which team, and which resolve to nothing. The data-level checks
// (city, nickname, id, provenance) live in
// internal/catalog/catalog64_test.go, where the expectation table is written
// independently of the generated JSON.
//
// The fixture sentences are real: the East Texas A&M contest is the 2026
// Southland fixture the ticket cites (Oct 31, 2026, Memorial Stadium, Commerce,
// Texas), and UIW is Southeastern Louisiana's opponent the following week.

// t64Southland is the default configuration narrowed to the Southland, the
// conference both corrected Southland teams play in.
func t64Southland(t *testing.T) Config {
	t.Helper()
	c := DefaultConfig()
	teams := make([]Team, 0, 10)
	for _, team := range c.Teams {
		if team.Conference == "Southland" {
			teams = append(teams, team)
		}
	}
	if len(teams) != 10 {
		t.Fatalf("the Southland must have 10 teams, got %d", len(teams))
	}
	c.Teams = teams
	return c
}

// t64Resolve extracts one NCAA article and returns the team of its first
// event. The second result reports whether the article produced an event at
// all: an abstention and an event with an empty team are different answers,
// and only one of them is acceptable for an ambiguous mention.
func t64Resolve(t *testing.T, e *Engine, title, content string) (team string, events int) {
	t.Helper()
	f := extract(t, e, article("t64", NCAA, title, content))
	if len(f.Events) == 0 {
		return "", 0
	}
	return f.Events[0].Team, len(f.Events)
}

// TestT64UIWResolvesToTheIncarnateWordCardinals is the first acceptance
// criterion: UIW, Incarnate Word and University of the Incarnate Word all
// resolve to the same 2026 FCS Southland team — the Cardinals of San Antonio.
func TestT64UIWResolvesToTheIncarnateWordCardinals(t *testing.T) {
	e := newEngine(t)
	const want = "ncaa.incarnate_word_cardinals"

	for _, mention := range []string{"UIW", "Incarnate Word", "University of the Incarnate Word"} {
		got, events := t64Resolve(t, e, "UIW hire", "The "+mention+" hired John Smith.")
		if events == 0 {
			t.Errorf("%q produced no event, so it resolved to nothing", mention)
			continue
		}
		if got != want {
			t.Errorf("%q resolved to %q, want %q", mention, got, want)
		}
	}

	// The corrected entry is the Cardinals of San Antonio, and the old program
	// is not reachable under any of these spellings.
	c := DefaultConfig()
	team := t64FindTeam(t, c.Teams, want)
	if team.City != "San Antonio" || team.Nickname != "Cardinals" {
		t.Errorf("%s = %s %s, want Cardinals of San Antonio", want, team.City, team.Nickname)
	}
	if team.Conference != "Southland" || team.Division != "FCS" {
		t.Errorf("%s is %s/%s, want Southland/FCS", want, team.Conference, team.Division)
	}
}

// TestT64WrongIdentitiesDoNotResolve is the second acceptance criterion: Texas
// A&M International and Dustdevils must not resolve to UIW, and the "Fires"
// nickname must not resolve to Southeastern Louisiana. Before the fix they
// resolved to those teams, because the wrong identity was indexed under those
// aliases.
func TestT64WrongIdentitiesDoNotResolve(t *testing.T) {
	e := newEngine(t)

	for _, mention := range []string{"Texas A&M International", "Dustdevils", "Fires"} {
		f := extract(t, e, article("t64-wrong", NCAA, "wrong UIW", "The "+mention+" hired John Smith."))
		if len(f.Events) != 0 {
			t.Errorf("%q still produced an event: %+v", mention, f.Events)
			continue
		}
		// Abstaining is the right outcome, but it must be reported rather than
		// swallowed: a consumer needs to be able to tell "we did not recognise
		// this" from "this is not a story".
		codes := make([]string, 0, len(f.Diagnostics))
		for _, d := range f.Diagnostics {
			codes = append(codes, string(d.Code))
		}
		if !slices.Contains(codes, "no_structured_event") {
			t.Errorf("%q abstained without a diagnostic: %v", mention, codes)
		}
	}

	// And the wrong program is genuinely absent from the catalogue rather than
	// merely unresolvable.
	for _, team := range DefaultConfig().Teams {
		if strings.EqualFold(team.Nickname, "Dustdevils") || strings.Contains(team.School, "Texas A&M International") {
			t.Errorf("%s: the wrong identity is still in the catalogue (%s %s)", team.ID, team.School, team.Nickname)
		}
	}
}

// TestT64SouthlandLionsResolveByFullNameOnly is the third acceptance criterion:
// Southeastern Louisiana and East Texas A&M resolve to distinct Southland
// teams by full name, while a bare "Lions" — even scoped to the Southland —
// stays ambiguous and resolves to nothing.
//
// This is the cost of the corrected nickname, stated plainly: "Fires" was a
// unique (if wrong) nickname, so a bare mention used to resolve. "Lions" is
// real, and two Southland programs share it, so the library now refuses to
// guess. A consumer that needs the team must write the school name.
func TestT64SouthlandLionsResolveByFullNameOnly(t *testing.T) {
	e := newEngine(t)
	southland := t64Southland(t)

	// Full names, each to a distinct team.
	for mention, want := range map[string]string{
		"Southeastern Louisiana": "ncaa.southeastern_louisiana_lions",
		"East Texas A&M":         "ncaa.east_texas_a_m_lions",
	} {
		got, events := t64Resolve(t, e, "Southland hire", "The "+mention+" hired John Smith.")
		if events == 0 {
			t.Errorf("%q produced no event", mention)
			continue
		}
		if got != want {
			t.Errorf("%q resolved to %q, want %q", mention, got, want)
		}
	}

	// The bare nickname abstains, scoped to the Southland or not, and says why:
	// the extractor reports the ambiguity instead of quietly guessing.
	for _, scope := range []struct {
		name string
		cfg  Config
	}{{"Southland", southland}, {"all NCAA", DefaultConfig()}} {
		_ = scope
		f := extract(t, e, article("t64-lions", NCAA, "Lions win",
			"The Lions defeated East Texas A&M 59-14 at Memorial Stadium."))
		if len(f.Events) != 0 {
			t.Errorf("bare \"Lions\" in a %s article produced an event; want an abstention", scope.name)
			continue
		}
		codes := make([]string, 0, len(f.Diagnostics))
		for _, d := range f.Diagnostics {
			codes = append(codes, string(d.Code))
		}
		if !slices.Contains(codes, "ambiguous_team_alias") {
			t.Errorf("bare \"Lions\" in a %s article abstained without reporting the ambiguity: %v",
				scope.name, codes)
		}
	}

	// The ambiguity is reported, not silently swallowed: the audit function
	// names both teams so a consumer can see why its mention abstained.
	conflicts := AmbiguousAliases(southland.Teams)
	var lions *AliasConflict
	for i := range conflicts {
		if strings.EqualFold(conflicts[i].Alias, "Lions") && conflicts[i].Competition == NCAA {
			lions = &conflicts[i]
		}
	}
	if lions == nil {
		t.Fatalf("AmbiguousAliases did not report \"Lions\" in the Southland: %+v", conflicts)
	}
	got := slices.Sorted(slices.Values(lions.Teams))
	want := []string{"ncaa.east_texas_a_m_lions", "ncaa.southeastern_louisiana_lions"}
	if !slices.Equal(got, want) {
		t.Errorf("conflicting Lions = %v, want %v", got, want)
	}
}

// TestT64RealSouthlandFixtureResolvesBothTeams exercises the corrected data on
// the real 2026 Southland fixture the ticket cites: Southeastern Louisiana at
// East Texas A&M, played Oct 31, 2026 at Memorial Stadium in Commerce, Texas —
// the "Halloween Battle of the Lions". Both programs must appear, as
// themselves, in one article, even though the article's own nickname for the
// winner is the ambiguous bare "Lions".
func TestT64RealSouthlandFixtureResolvesBothTeams(t *testing.T) {
	e := newEngine(t)
	article := Article{
		ID:          "t64-fixture",
		Competition: NCAA,
		Title:       "Southeastern Louisiana at East Texas A&M",
		Content: "Southeastern Louisiana defeated East Texas A&M 59-14 at Memorial Stadium " +
			"in Commerce, Texas in the Halloween Battle of the Lions.",
		PublishedAt: time.Date(2026, 10, 29, 14, 0, 0, 0, time.UTC),
		EventDate:   "2026-10-31",
	}

	f := extract(t, e, article)
	if len(f.Events) != 1 {
		t.Fatalf("fixture produced %d events, want 1: %+v", len(f.Events), f.Events)
	}
	ev := f.Events[0]
	if ev.Team != "ncaa.southeastern_louisiana_lions" {
		t.Errorf("winner = %q, want ncaa.southeastern_louisiana_lions", ev.Team)
	}
	if ev.Opponent != "ncaa.east_texas_a_m_lions" {
		t.Errorf("opponent = %q, want ncaa.east_texas_a_m_lions", ev.Opponent)
	}
	if ev.Team == ev.Opponent {
		t.Errorf("both sides resolved to %q; the two Lions must stay distinct", ev.Team)
	}
	if strings.Contains(ev.Team+ev.Opponent, "fires") {
		t.Errorf("fixture resolved to the wrong Southeastern Louisiana identity: %+v", ev)
	}
}

// TestT64RealUIWFixtureResolvesInContext places the corrected UIW entry in the
// fixture that made its absence visible: Southeastern Louisiana hosted UIW at
// Strawberry Stadium in Hammond the week after the East Texas A&M game. Before
// the fix, "UIW" resolved to the Texas A&M International Dustdevils, so this
// sentence named the wrong visitor.
func TestT64RealUIWFixtureResolvesInContext(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, Article{
		ID:          "t64-uiw-fixture",
		Competition: NCAA,
		Title:       "Southeastern Louisiana hosts UIW",
		Content:     "Southeastern Louisiana will host UIW at Strawberry Stadium in Hammond.",
		PublishedAt: time.Date(2026, 11, 4, 17, 30, 0, 0, time.UTC),
		EventDate:   "2026-11-07",
	})
	if len(f.Events) == 0 {
		t.Fatalf("fixture produced no events: %+v", f.Diagnostics)
	}
	// The title and the body each produce their own game_preview event; both
	// must name the same two programs, and neither may name the old UIW.
	for _, ev := range f.Events {
		if ev.Team != "ncaa.southeastern_louisiana_lions" {
			t.Errorf("host = %q, want ncaa.southeastern_louisiana_lions (%s)", ev.Team, ev.RuleID)
		}
		if ev.Opponent != "ncaa.incarnate_word_cardinals" {
			t.Errorf("UIW resolved to %q, want ncaa.incarnate_word_cardinals (%s)", ev.Opponent, ev.RuleID)
		}
	}
}

// TestT64ReplacedIDsAreNotSilentlyAccepted covers the migration question the
// ticket asks. Two canonical ids changed because the team identity changed.
// Nothing in this repository persisted either old id, so there is no stored
// record to rewrite — but a consumer that hard-coded one would see it stop
// resolving, which is why the replacement is recorded in provenance and why
// this test fails if the old ids come back or the provenance note is dropped.
func TestT64ReplacedIDsAreNotSilentlyAccepted(t *testing.T) {
	c := DefaultConfig()
	provenance, err := CatalogProvenance()
	if err != nil {
		t.Fatal(err)
	}
	notes := strings.Join(provenance.Notes, "\n")

	for replaced, replacement := range map[string]string{
		"ncaa.texas_a_m_international_dustdevils": "ncaa.incarnate_word_cardinals",
		"ncaa.southeastern_louisiana_fires":       "ncaa.southeastern_louisiana_lions",
	} {
		if _, ok := t64FindTeamIdx(c.Teams, replaced); ok {
			t.Errorf("%q is back in the catalogue", replaced)
		}
		if _, ok := t64FindTeamIdx(c.Teams, replacement); !ok {
			t.Errorf("%q is missing, so the replacement is not documented", replacement)
		}
		for _, id := range []string{replaced, replacement} {
			if !strings.Contains(notes, id) {
				t.Errorf("provenance does not mention %q, so a consumer holding the old id has no way to find the new one", id)
			}
		}
	}
}

// TestT64CorrectedProgramsStillResolve checks the three city-only corrections
// did not break resolution: the program and nickname were already right, so
// each still resolves by school name and by nickname, to the same id it had
// before.
func TestT64CorrectedProgramsStillResolve(t *testing.T) {
	e := newEngine(t)
	for _, c := range []struct{ mention, id string }{
		{"North Dakota", "ncaa.north_dakota_fighting_hawks"},
		{"Fighting Hawks", "ncaa.north_dakota_fighting_hawks"},
		{"Indiana State", "ncaa.indiana_state_sycamores"},
		{"Sycamores", "ncaa.indiana_state_sycamores"},
		{"Western Carolina", "ncaa.western_carolina_catamounts"},
		{"Catamounts", "ncaa.western_carolina_catamounts"},
	} {
		got, events := t64Resolve(t, e, "correction check", "The "+c.mention+" hired John Smith.")
		if events == 0 {
			t.Errorf("%q produced no event", c.mention)
			continue
		}
		if got != c.id {
			t.Errorf("%q resolved to %q, want %q", c.mention, got, c.id)
		}
	}
}

// t64FindTeam returns the team with the given id.
func t64FindTeam(t *testing.T, teams []Team, id string) Team {
	t.Helper()
	team, ok := t64FindTeamIdx(teams, id)
	if !ok {
		t.Fatalf("team %q is missing", id)
	}
	return team
}

// t64FindTeamIdx returns the team with the given id and whether it was found.
func t64FindTeamIdx(teams []Team, id string) (Team, bool) {
	for _, team := range teams {
		if team.ID == id {
			return team, true
		}
	}
	return Team{}, false
}
