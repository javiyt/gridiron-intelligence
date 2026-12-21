package gridironintelligence

import (
	"strings"
	"testing"
	"time"
)

// TestTicket103... pins the fine-tuning of the library against the scaled
// corpus (issue #103): descriptor runs between a transaction verb and the
// person ("signed American offensive lineman X"), the bare "added" roster
// wording, the team-first "agreed to a contract extension with" shape, the
// teamless "hiring X" and "takes full part in <team> practice" shapes, the
// "will come back to <team>" portal exit, the portal-acquisition mapping
// ("added ... through the transfer portal" is transfer_portal_entered, not
// signed), league acronyms never validating as a person, and the asymmetric
// status conflict rule: two events that grade the event the same way agree,
// only one-sided assertion conflicts. Every test is offline and
// deterministic.

// t103Event builds a primary person event with an explicit status, the
// ticket #26 shape plus the status the case under test needs.
func t103Event(person, action, team string, status Status) Event {
	ev := Event{
		Competition:        NFL,
		ArticleCompetition: NFL,
		Action:             action,
		Team:               team,
		Status:             status,
		Kind:               "person",
		Primary:            true,
		PublishedAt:        time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC),
	}
	if person != "" {
		ev.Person = &Person{Name: person, Key: strings.ToLower(person)}
	}
	return ev
}

// t103Features wraps events with a distinct title per article, so no
// synthetic pair trips the duplicate-detection shortcuts (ticket #26 shape).
func t103Features(id string, evs ...Event) Features {
	return Features{
		Article: Article{
			ID:          id,
			Competition: NFL,
			Title:       "ticket 103 synthetic article " + id,
			Content:     "synthetic content for article " + id,
			PublishedAt: time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC),
		},
		Events: evs,
	}
}

// t103WantEvent asserts the single extracted event's identity.
func t103WantEvent(t *testing.T, f Features, action, person, team string) {
	t.Helper()
	if len(f.Events) != 1 {
		t.Fatalf("want exactly one event, got %d: %+v", len(f.Events), f.Events)
	}
	ev := f.Events[0]
	if ev.Action != action {
		t.Errorf("action = %q, want %q", ev.Action, action)
	}
	if ev.Person == nil || ev.Person.Name != person {
		t.Errorf("person = %+v, want %q", ev.Person, person)
	}
	if ev.Team != team {
		t.Errorf("team = %q, want %q", ev.Team, team)
	}
}

// A descriptor run sits between the verb and the person: "Calgary has
// signed American offensive lineman Marjys Y. Jarnagland" yields the
// offensive lineman, not an "American" capture, and the role chain stays
// with the person macro.
func TestT103DescriptorSigned(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, article("t103-desc", CFL,
		"Calgary has signed American offensive lineman Marjys Y. Jarnagland", ""))
	t103WantEvent(t, f, "signed", "Marjys Y. Jarnagland", "cfl.calgary_stampeders")
	if f.Events[0].Person != nil && f.Events[0].Person.Role != "offensive lineman" {
		t.Errorf("role = %q, want %q (the descriptor must not eat the role chain)",
			f.Events[0].Person.Role, "offensive lineman")
	}
}

// The bare roster wording "added" extracts a signing, with the descriptor
// run intact, and the title and content renderings of one fact deduplicate
// to a single event.
func TestT103AddedRosterWording(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, article("t103-added", UFL,
		"Kings add former NFL starter Eliice R. Hearthridge",
		"Louisville has added former NFL starting quarterback Eliice R. Hearthridge to its roster."))
	t103WantEvent(t, f, "signed", "Eliice R. Hearthridge", "ufl.louisville_kings")
}

// A teamless "added" clause falls back to the article's single team: the
// scaled corpus renders BC Lions as "B.C." in the body and "Lions" in the
// title, and both receivers are extracted with the title team.
func TestT103AddedTeamlessTitleFallback(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, article("t103-bc", CFL,
		"Lions sign a pair of American receivers",
		"B.C. have added receivers Kannace F. Crumpby and Tieice F. Foggham."))
	if len(f.Events) != 2 {
		t.Fatalf("want two events, got %d: %+v", len(f.Events), f.Events)
	}
	got := map[string]bool{}
	for _, ev := range f.Events {
		if ev.Action != "signed" || ev.Team != "cfl.bc_lions" || ev.Person == nil {
			t.Fatalf("unexpected event %+v", ev)
		}
		got[ev.Person.Name] = true
	}
	if !got["Kannace F. Crumpby"] || !got["Tieice F. Foggham"] {
		t.Errorf("people = %v, want Kannace F. Crumpby and Tieice F. Foggham", got)
	}
}

// The team-first agreement shape: "Toronto has agreed to a contract
// extension with Canadian linebacker Xanette L. Dobbton" is a
// contract_extension for the linebacker.
func TestT103AgreedExtensionWith(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, article("t103-ext", CFL,
		"Argonauts keep Canadian linebacker Xanette L. Dobbton",
		"Toronto has agreed to a contract extension with Canadian linebacker Xanette L. Dobbton."))
	t103WantEvent(t, f, "contract_extension", "Xanette L. Dobbton", "cfl.toronto_argonauts")
}

// The teamless hiring gerund: "hiring X to run football operations" fires
// without a team in the clause and resolves through the title's team.
func TestT103HiringGerund(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, article("t103-hire", NCAA,
		"Baylor to hire Violorie K. Rethridge as general manager",
		"Baylor head coach Makence V. Pettmont has made his first staff addition since arriving in Waco, hiring Violorie K. Rethridge to run football operations as general manager."))
	t103WantEvent(t, f, "hired", "Violorie K. Rethridge", "ncaa.baylor_bears")
}

// The practice-return headline shape: "X takes full part in <team> practice".
func TestT103TakesFullPart(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, article("t103-practice", NFL,
		"Tieence D. Thistlworth takes full part in Jets practice", ""))
	t103WantEvent(t, f, "practice_return", "Tieence D. Thistlworth", "nfl.new_york_jets")
}

// The portal-exit return shape: "X announced he will come back to <team>"
// is a transfer_portal_exited for the team.
func TestT103ComeBackToTeam(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, article("t103-portal", NCAA,
		"Chaunette U. Rosenbwell to return to Oregon",
		"Quarterback Chaunette U. Rosenbwell announced he will come back to Oregon for the 2027 season."))
	t103WantEvent(t, f, "transfer_portal_exited", "Chaunette U. Rosenbwell", "ncaa.oregon_ducks")
}

// A portal acquisition is not a signing: "Michigan adds safety Jordan
// Ellsworth through the transfer portal" yields transfer_portal_entered and
// the plain signed byproduct is suppressed.
func TestT103PortalAdditionIsNotSigning(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, article("t103-portal-add", NCAA,
		"Michigan adds safety Jordan Ellsworth in the transfer portal",
		"Michigan added safety Jordan Ellsworth through the transfer portal."))
	t103WantEvent(t, f, "transfer_portal_entered", "Jordan Ellsworth", "ncaa.michigan_wolverines")
}

// League acronyms never validate as a person: the one-word shortRef
// alternative must not capture "NFL" out of "add former NFL starter X".
func TestT103LeagueAcronymIsNotAPerson(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, article("t103-acronym", UFL,
		"Kings add former NFL starter Eliice R. Hearthridge", ""))
	t103WantEvent(t, f, "signed", "Eliice R. Hearthridge", "ufl.louisville_kings")
	for _, ev := range f.Events {
		if ev.Person != nil && ev.Person.Name == "NFL" {
			t.Fatalf("a league acronym validated as a person: %+v", ev)
		}
	}
}

// The status conflict rule is asymmetric confirmation only: two reports
// that grade the event the same way (both planned) agree, while one-sided
// assertion (asserted vs rumored) still conflicts.
func TestT103StatusConflictIsAsymmetric(t *testing.T) {
	e := newEngine(t)
	plannedA := t103Features("a", t103Event("John Smith", "signed", "nfl.miami_dolphins", Planned))
	plannedB := t103Features("b", t103Event("John Smith", "signed", "nfl.miami_dolphins", Planned))
	if m := e.Match(plannedA, plannedB); m.Decision != SameStory {
		t.Errorf("planned vs planned decision = %q, want same_story (same grading agrees)", m.Decision)
	}
	asserted := t103Features("c", t103Event("John Smith", "signed", "nfl.miami_dolphins", Asserted))
	rumored := t103Features("d", t103Event("John Smith", "signed", "nfl.miami_dolphins", Rumored))
	if m := e.Match(asserted, rumored); m.Decision == SameStory || m.Decision == Duplicate {
		t.Errorf("asserted vs rumored decision = %q, want a conflict (one-sided assertion)", m.Decision)
	}
}
