package gridironintelligence

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
)

// TestAmbiguityFixtures pins the competition-aware team resolution contract
// (ticket #9) against the testdata/ambiguity.json fixture:
//
//   - full names and league-local aliases resolve only to teams of the
//     article's declared competition (Lions, Tigers, Eagles, Miami,
//     Washington across NFL/CFL/NCAA);
//   - an alias that is ambiguous within the article's competition stays
//     unassigned (no event, no team id) — the engine never guesses;
//   - a player surname that spells a team name (Malik Washington) is a
//     person, never a team mention;
//   - an explicit fully-qualified cross-league reference resolves to that
//     team while the event preserves the article's declared competition.
func TestAmbiguityFixtures(t *testing.T) {
	e := newEngine(t)
	b, err := os.ReadFile("testdata/ambiguity.json")
	if err != nil {
		t.Fatal(err)
	}
	var arts []Article
	if err := json.Unmarshal(b, &arts); err != nil {
		t.Fatal(err)
	}

	byID := map[string]Features{}
	for _, a := range arts {
		byID[a.ID] = extract(t, e, a)
	}

	type want struct {
		teams            []string
		events           int
		eventTeam        string
		eventCompetition Competition
	}
	cases := map[string]want{
		// Lions: NFL and CFL disambiguate the bare alias by competition;
		// inside NCAA the bare alias is ambiguous and stays unassigned.
		"lions-nfl":            {teams: []string{"nfl.detroit_lions"}, events: 1, eventTeam: "nfl.detroit_lions", eventCompetition: NFL},
		"lions-cfl":            {teams: []string{"cfl.bc_lions"}, events: 1, eventTeam: "cfl.bc_lions", eventCompetition: CFL},
		"lions-cfl-bare":       {teams: []string{"cfl.bc_lions"}, events: 1, eventTeam: "cfl.bc_lions", eventCompetition: CFL},
		"lions-ncaa-ambiguous": {teams: nil, events: 0},
		// Tigers: ambiguous inside NCAA; the qualified name resolves.
		"tigers-ncaa-ambiguous": {teams: nil, events: 0},
		"tigers-ncaa-qualified": {teams: []string{"ncaa.lsu_tigers"}, events: 1, eventTeam: "ncaa.lsu_tigers", eventCompetition: NCAA},
		// Eagles: NFL-only alias disambiguates; ambiguous inside NCAA.
		"eagles-nfl":            {teams: []string{"nfl.philadelphia_eagles"}, events: 1, eventTeam: "nfl.philadelphia_eagles", eventCompetition: NFL},
		"eagles-ncaa-ambiguous": {teams: nil, events: 0},
		// Miami: one alias per competition (Dolphins in NFL, Hurricanes in
		// NCAA) — Miami (OH) is not reached by the bare alias.
		"miami-nfl":  {teams: []string{"nfl.miami_dolphins"}, events: 1, eventTeam: "nfl.miami_dolphins", eventCompetition: NFL},
		"miami-ncaa": {teams: []string{"ncaa.miami_hurricanes"}, events: 1, eventTeam: "ncaa.miami_hurricanes", eventCompetition: NCAA},
		// Washington: Commanders in NFL, Huskies in NCAA.
		"washington-nfl":  {teams: []string{"nfl.washington_commanders"}, events: 1, eventTeam: "nfl.washington_commanders", eventCompetition: NFL},
		"washington-ncaa": {teams: []string{"ncaa.washington_huskies"}, events: 1, eventTeam: "ncaa.washington_huskies", eventCompetition: NCAA},
		// Malik Washington is a person: the Commanders IR placement resolves
		// the team from "Commanders"/local context, never from the surname.
		"washington-player-nfl": {teams: []string{"nfl.washington_commanders"}, events: 1, eventTeam: "nfl.washington_commanders", eventCompetition: NFL},
		// Explicit fully-qualified cross-league reference inside an NCAA
		// article: the event carries the team's competition (NFL) while the
		// article competition (NCAA) is preserved.
		"cross-league-explicit-ncaa": {teams: []string{"nfl.miami_dolphins"}, events: 1, eventTeam: "nfl.miami_dolphins", eventCompetition: NFL},
	}
	for id, w := range cases {
		t.Run(id, func(t *testing.T) {
			f, ok := byID[id]
			if !ok {
				t.Fatalf("fixture article %s missing", id)
			}
			gotTeams := f.Teams
			if w.teams == nil {
				if len(gotTeams) != 0 {
					t.Fatalf("expected no team resolution, got %v (events: %+v)", gotTeams, f.Events)
				}
			} else if !reflect.DeepEqual(gotTeams, w.teams) {
				t.Fatalf("teams = %v, want %v (events: %+v)", gotTeams, w.teams, f.Events)
			}
			if len(f.Events) != w.events {
				t.Fatalf("events = %d, want %d: %+v", len(f.Events), w.events, f.Events)
			}
			if w.events == 0 {
				if len(f.Warnings) == 0 || f.Warnings[0] != "no structured event extracted" {
					t.Fatalf("expected the no-event warning, got %v", f.Warnings)
				}
				return
			}
			ev := f.Events[0]
			if ev.Team != w.eventTeam {
				t.Fatalf("event team = %q, want %q: %+v", ev.Team, w.eventTeam, ev)
			}
			if ev.Competition != w.eventCompetition {
				t.Fatalf("event competition = %s, want %s: %+v", ev.Competition, w.eventCompetition, ev)
			}
		})
	}

	// The Malik Washington event must carry the player as its person and
	// must not resolve any team from the surname.
	ev := byID["washington-player-nfl"].Events[0]
	if ev.Person == nil || ev.Person.Name != "Malik Washington" || ev.Person.Key == "" {
		t.Fatalf("Malik Washington must be a person on the event: %+v", ev)
	}
	// The cross-league event preserves the article competition.
	cross := byID["cross-league-explicit-ncaa"].Events[0]
	if cross.ArticleCompetition != NCAA || !cross.CrossLeague {
		t.Fatalf("cross-league event must preserve the NCAA article competition: %+v", cross)
	}
	if byID["cross-league-explicit-ncaa"].Article.Competition != NCAA {
		t.Fatal("fixture article competition must stay NCAA")
	}
}
