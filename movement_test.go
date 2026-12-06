package gridironintelligence

import (
	"reflect"
	"testing"
)

// movEvents extracts the event set of one synthetic article (ticket #19
// fixtures: coaching, contract, trade and cross-league movement events).
func movEvents(t *testing.T, e *Engine, comp Competition, title, content string) []Event {
	t.Helper()
	f := extract(t, e, article("mv", comp, title, content))
	return f.Events
}

// assertMovEvent checks one event against its expected structured shape and
// the shared ticket #19 invariants: asserted status, primary flag and
// per-event source evidence.
func assertMovEvent(t *testing.T, evs []Event, want struct {
	action, person, team, origin, role string
}) {
	t.Helper()
	if len(evs) != 1 {
		t.Fatalf("events = %d, want 1: %+v", len(evs), evs)
	}
	v := evs[0]
	if v.Action != want.action || v.Team != want.team || v.Origin != want.origin {
		t.Fatalf("event = action %q team %q origin %q, want %q %q %q: %+v", v.Action, v.Team, v.Origin, want.action, want.team, want.origin, v)
	}
	if v.Person == nil || v.Person.Name != want.person || v.Person.Role != want.role {
		t.Fatalf("event person = %+v, want %q (role %q)", v.Person, want.person, want.role)
	}
	if v.Status != Asserted || !v.Primary {
		t.Fatalf("event status/primary = %q/%v, want asserted/true", v.Status, v.Primary)
	}
	if len(v.Evidence) == 0 {
		t.Fatalf("event has no source evidence")
	}
}

// TestCoachingTransitions pins hiring, firing and promotion extraction with
// the person, role, team and event type of each movement.
func TestCoachingTransitions(t *testing.T) {
	e := newEngine(t)
	hired := movEvents(t, e, NFL, "Dolphins hiring",
		"The Miami Dolphins hired defensive coordinator John Smith.")
	assertMovEvent(t, hired, struct {
		action, person, team, origin, role string
	}{"hired", "John Smith", "nfl.miami_dolphins", "", "defensive coordinator"})

	fired := movEvents(t, e, NFL, "Dolphins transactions",
		"John Smith was fired by the Dolphins.")
	assertMovEvent(t, fired, struct {
		action, person, team, origin, role string
	}{"fired", "John Smith", "nfl.miami_dolphins", "", ""})

	promoted := movEvents(t, e, NFL, "Dolphins promotions",
		"The Miami Dolphins promoted special teams coordinator Robert Jones to offensive coordinator.")
	assertMovEvent(t, promoted, struct {
		action, person, team, origin, role string
	}{"promoted", "Robert Jones", "nfl.miami_dolphins", "", "special teams coordinator"})

	// Passive promotion keeps the participant role and resolves the team
	// from clause context.
	passive := movEvents(t, e, NFL, "Dolphins promotions", "Robert Jones was promoted.")
	assertMovEvent(t, passive, struct {
		action, person, team, origin, role string
	}{"promoted", "Robert Jones", "nfl.miami_dolphins", "", ""})
	if passive[0].Person.MentionRole != MentionParticipant {
		t.Fatalf("passive promotion mention role = %q, want participant", passive[0].Person.MentionRole)
	}
}

// TestInterviewIsNotHire pins the interview/transaction split: an interview
// is its own non-transaction event and must never yield a hire (ticket #19
// acceptance criterion: distinguish interviews from completed transactions).
func TestInterviewIsNotHire(t *testing.T) {
	e := newEngine(t)
	evs := movEvents(t, e, NFL, "Dolphins coaching search",
		"The Miami Dolphins are interviewing John Smith for the head coach job.")
	assertMovEvent(t, evs, struct {
		action, person, team, origin, role string
	}{"interview", "John Smith", "nfl.miami_dolphins", "", ""})

	// Passive and person-first interview forms resolve the same event.
	passive := movEvents(t, e, NFL, "Dolphins coaching search",
		"John Smith was interviewed by the Dolphins.")
	assertMovEvent(t, passive, struct {
		action, person, team, origin, role string
	}{"interview", "John Smith", "nfl.miami_dolphins", "", ""})
	active := movEvents(t, e, NFL, "Dolphins coaching search",
		"John Smith interviews with the Dolphins.")
	assertMovEvent(t, active, struct {
		action, person, team, origin, role string
	}{"interview", "John Smith", "nfl.miami_dolphins", "", ""})

	// Control: the same team's completed hire is a distinct event.
	hired := movEvents(t, e, NFL, "Dolphins hire",
		"The Miami Dolphins named John Smith head coach.")
	assertMovEvent(t, hired, struct {
		action, person, team, origin, role string
	}{"hired", "John Smith", "nfl.miami_dolphins", "", ""})
	if m := e.Match(extract(t, e, article("i", NFL, "Dolphins coaching search",
		"The Miami Dolphins are interviewing John Smith for the head coach job.")),
		extract(t, e, article("h", NFL, "Dolphins hire", "The Miami Dolphins named John Smith head coach."))); m.Decision != Separate {
		t.Fatalf("interview vs hire decision = %q, want separate: %+v", m.Decision, m)
	}
}

// TestNegotiationIsNotCompletedTransaction pins the negotiation/transaction
// split: negotiating text never yields a completed (asserted) transaction,
// and the existing status machinery keeps non-completed certainty distinct.
func TestNegotiationIsNotCompletedTransaction(t *testing.T) {
	e := newEngine(t)
	// Open negotiations: no transaction event is emitted at all.
	neg := movEvents(t, e, NFL, "Dolphins free agency",
		"The Miami Dolphins are negotiating with John Smith.")
	if len(neg) != 0 {
		t.Fatalf("negotiation events = %+v, want none", neg)
	}
	// Explicit non-completion: the signing event is emitted negated,
	// never asserted (the status machinery keeps non-completed certainty
	// distinct from completed transactions).
	not := movEvents(t, e, NFL, "Dolphins free agency",
		"The Miami Dolphins will not sign John Smith.")
	if len(not) != 1 || not[0].Action != "signed" || not[0].Status != Negated {
		t.Fatalf("negated signing = %+v, want one signed event with status negated", not)
	}
	// Conditional signing (ticket #22): the event is emitted planned,
	// never asserted.
	plan := movEvents(t, e, NFL, "Dolphins free agency",
		"The Miami Dolphins may sign John Smith.")
	if len(plan) != 1 || plan[0].Action != "signed" || plan[0].Status != Planned {
		t.Fatalf("planned signing = %+v, want one signed event with status planned", plan)
	}
	// Attributed signing: the event is emitted rumored, never asserted.
	rumor := movEvents(t, e, NFL, "Dolphins free agency",
		"Reportedly, the Miami Dolphins signed John Smith.")
	if len(rumor) != 1 || rumor[0].Action != "signed" || rumor[0].Status != Rumored {
		t.Fatalf("rumored signing = %+v, want one signed event with status rumored", rumor)
	}
}

// TestContractExtension pins contract extension extraction, including the
// specific-over-generic split with the plain signed byproduct (ticket #18
// suppression applied to ticket #19 contract vocabulary).
func TestContractExtension(t *testing.T) {
	e := newEngine(t)
	ext := movEvents(t, e, NFL, "Dolphins contract news",
		"The Miami Dolphins extended quarterback John Smith.")
	assertMovEvent(t, ext, struct {
		action, person, team, origin, role string
	}{"contract_extension", "John Smith", "nfl.miami_dolphins", "", "quarterback"})

	signed := movEvents(t, e, NFL, "Dolphins contract news",
		"John Smith signed a four-year contract extension with the Dolphins.")
	assertMovEvent(t, signed, struct {
		action, person, team, origin, role string
	}{"contract_extension", "John Smith", "nfl.miami_dolphins", "", ""})

	// The plain signed byproduct is suppressed: exactly one atomic event.
	both := movEvents(t, e, NFL, "Dolphins contract news",
		"The Miami Dolphins signed John Smith to a four-year extension.")
	assertMovEvent(t, both, struct {
		action, person, team, origin, role string
	}{"contract_extension", "John Smith", "nfl.miami_dolphins", "", ""})

	// A plain signing stays a signing: no contract vocabulary, no extension.
	plain := movEvents(t, e, NFL, "Dolphins sign", "The Miami Dolphins signed John Smith.")
	assertMovEvent(t, plain, struct {
		action, person, team, origin, role string
	}{"signed", "John Smith", "nfl.miami_dolphins", "", ""})
}

// TestContractRestructure pins contract restructure extraction from the
// team-first, possessive-passive and object-first perspectives.
func TestContractRestructure(t *testing.T) {
	e := newEngine(t)
	teamFirst := movEvents(t, e, NFL, "Dolphins deal news",
		"The Miami Dolphins restructured the contract for John Smith.")
	assertMovEvent(t, teamFirst, struct {
		action, person, team, origin, role string
	}{"contract_restructure", "John Smith", "nfl.miami_dolphins", "", ""})

	possessive := movEvents(t, e, NFL, "Dolphins deal news",
		"John Smith's contract was restructured.")
	assertMovEvent(t, possessive, struct {
		action, person, team, origin, role string
	}{"contract_restructure", "John Smith", "nfl.miami_dolphins", "", ""})

	objectFirst := movEvents(t, e, NFL, "Dolphins deal news",
		"The contract for John Smith was restructured by the Dolphins.")
	assertMovEvent(t, objectFirst, struct {
		action, person, team, origin, role string
	}{"contract_restructure", "John Smith", "nfl.miami_dolphins", "", ""})
}

// TestTradeReversedAndMissingEndpoints pins trade extraction from both
// reporting perspectives (source to destination, destination acquiring from
// source) as the same normalized event, and the missing-destination
// abstention: a trade without a stated destination yields no event.
func TestTradeReversedAndMissingEndpoints(t *testing.T) {
	e := newEngine(t)
	a := movEvents(t, e, NFL, "Dolphins trade",
		"The Miami Dolphins traded wide receiver John Smith to the Chiefs.")
	assertMovEvent(t, a, struct {
		action, person, team, origin, role string
	}{"traded", "John Smith", "nfl.kansas_city_chiefs", "nfl.miami_dolphins", "wide receiver"})

	// Reversed endpoints: the acquiring team leads, the origin follows.
	b := movEvents(t, e, NFL, "Chiefs acquire",
		"The Kansas City Chiefs acquired wide receiver John Smith from the Dolphins.")
	assertMovEvent(t, b, struct {
		action, person, team, origin, role string
	}{"traded", "John Smith", "nfl.kansas_city_chiefs", "nfl.miami_dolphins", "wide receiver"})

	// Both perspectives normalize to the same structured event and the two
	// articles match as the same story.
	if EventKey(a[0]) != EventKey(b[0]) {
		t.Fatalf("reversed trade event keys differ: %q vs %q", EventKey(a[0]), EventKey(b[0]))
	}
	ma := extract(t, e, article("a", NFL, "Dolphins trade", "The Miami Dolphins traded wide receiver John Smith to the Chiefs."))
	mb := extract(t, e, article("b", NFL, "Chiefs acquire", "The Kansas City Chiefs acquired wide receiver John Smith from the Dolphins."))
	if m := e.Match(ma, mb); m.Decision != SameStory {
		t.Fatalf("reversed trade perspectives decision = %q, want same story: %+v", m.Decision, m)
	}

	// Missing destination: no endpoint is inferred and no event is emitted.
	missing := movEvents(t, e, NFL, "Dolphins trade", "The Miami Dolphins traded John Smith.")
	if len(missing) != 0 {
		t.Fatalf("missing-destination trade events = %+v, want none", missing)
	}
}

// TestCrossLeagueMovementBothPerspectives pins cross-league signing and
// coaching transitions: the canonical event competition is retained
// separately from the article's source competition, and both reporting
// perspectives of the same move match.
func TestCrossLeagueMovementBothPerspectives(t *testing.T) {
	e := newEngine(t)
	// UFL-published report of a UFL player signing with an NFL team: the
	// full NFL team name resolves across leagues.
	ufl := movEvents(t, e, UFL, "UFL free agency", "The Miami Dolphins signed John Smith.")
	assertMovEvent(t, ufl, struct {
		action, person, team, origin, role string
	}{"signed", "John Smith", "nfl.miami_dolphins", "", ""})
	if ufl[0].Competition != NFL || ufl[0].ArticleCompetition != UFL || !ufl[0].CrossLeague {
		t.Fatalf("UFL-perspective event competitions = %q/%q cross=%v, want NFL/UFL true", ufl[0].Competition, ufl[0].ArticleCompetition, ufl[0].CrossLeague)
	}

	// NFL-published report of the same move.
	nfl := movEvents(t, e, NFL, "Dolphins sign", "The Miami Dolphins signed John Smith.")
	assertMovEvent(t, nfl, struct {
		action, person, team, origin, role string
	}{"signed", "John Smith", "nfl.miami_dolphins", "", ""})
	if nfl[0].Competition != NFL || nfl[0].ArticleCompetition != NFL {
		t.Fatalf("NFL-perspective event competitions = %q/%q, want NFL/NFL", nfl[0].Competition, nfl[0].ArticleCompetition)
	}

	au := extract(t, e, article("u", UFL, "UFL free agency", "The Miami Dolphins signed John Smith."))
	an := extract(t, e, article("n", NFL, "Dolphins sign", "The Miami Dolphins signed John Smith."))
	if m := e.Match(au, an); m.Decision != SameStory {
		t.Fatalf("cross-league signing perspectives decision = %q, want same story: %+v", m.Decision, m)
	}

	// Coaching transition: an NCAA university hires an NFL assistant. The
	// NCAA-published report is the in-league event; the NFL-published
	// report of the same move is the cross-league perspective, and the two
	// match with the canonical event competition NCAA retained in both.
	ncaa := movEvents(t, e, NCAA, "Michigan hire", "The Michigan Wolverines hired John Smith.")
	assertMovEvent(t, ncaa, struct {
		action, person, team, origin, role string
	}{"hired", "John Smith", "ncaa.michigan_wolverines", "", ""})
	if ncaa[0].Competition != NCAA {
		t.Fatalf("NCAA-perspective event competition = %q, want NCAA", ncaa[0].Competition)
	}
	nflSide := movEvents(t, e, NFL, "Michigan hire", "The Michigan Wolverines hired John Smith.")
	assertMovEvent(t, nflSide, struct {
		action, person, team, origin, role string
	}{"hired", "John Smith", "ncaa.michigan_wolverines", "", ""})
	if nflSide[0].Competition != NCAA || nflSide[0].ArticleCompetition != NFL || !nflSide[0].CrossLeague {
		t.Fatalf("NFL-perspective coaching event = %q/%q cross=%v, want NCAA/NFL true", nflSide[0].Competition, nflSide[0].ArticleCompetition, nflSide[0].CrossLeague)
	}
	cn := extract(t, e, article("cn", NCAA, "Michigan hire", "The Michigan Wolverines hired John Smith."))
	cf := extract(t, e, article("cf", NFL, "Michigan hire", "The Michigan Wolverines hired John Smith."))
	if m := e.Match(cn, cf); m.Decision != SameStory {
		t.Fatalf("cross-league coaching perspectives decision = %q, want same story: %+v", m.Decision, m)
	}
}

// TestMultiClauseMovementReport pins the headline acceptance case: a
// multi-clause report yields one atomic event per action with person,
// role, source and destination teams and event type. Content clauses
// after the third are supplementary by design (primary=false), and
// repeated runs are byte-identical (determinism).
func TestMultiClauseMovementReport(t *testing.T) {
	e := newEngine(t)
	a := article("mv", NFL, "Dolphins make major changes",
		"The Miami Dolphins fired head coach John Smith. The Dolphins traded wide receiver Malik Washington to the Chiefs. The Dolphins are interviewing Jane Doe for the job. The Dolphins promoted special teams coordinator Robert Jones to offensive coordinator. The Dolphins signed quarterback Aaron Blake.")
	first := extract(t, e, a)
	for i := 0; i < 3; i++ {
		if !reflect.DeepEqual(first, extract(t, e, a)) {
			t.Fatalf("extract run %d differs from the first run", i)
		}
	}
	evs := first.Events
	if len(evs) != 5 {
		t.Fatalf("events = %d, want 5: %+v", len(evs), evs)
	}
	got := map[string]Event{}
	for i := range evs {
		v := &evs[i]
		if v.Person == nil || v.Person.Key == "" {
			t.Fatalf("event without person: %+v", v)
		}
		if _, dup := got[v.Action+"|"+v.Person.Name]; dup {
			t.Fatalf("duplicate event for %s %s: %+v", v.Action, v.Person.Name, v)
		}
		got[v.Action+"|"+v.Person.Name] = *v
	}
	want := map[string]struct {
		team, origin, role string
		primary            bool
	}{
		"fired|John Smith":        {"nfl.miami_dolphins", "", "head coach", true},
		"traded|Malik Washington": {"nfl.kansas_city_chiefs", "nfl.miami_dolphins", "wide receiver", true},
		"interview|Jane Doe":      {"nfl.miami_dolphins", "", "", true},
		"promoted|Robert Jones":   {"nfl.miami_dolphins", "", "special teams coordinator", false},
		"signed|Aaron Blake":      {"nfl.miami_dolphins", "", "quarterback", false},
	}
	for k, w := range want {
		v, ok := got[k]
		if !ok {
			t.Fatalf("missing event %s: %+v", k, evs)
		}
		if v.Team != w.team || v.Origin != w.origin || v.Person.Role != w.role {
			t.Fatalf("event %s = team %q origin %q role %q, want %q %q %q", k, v.Team, v.Origin, v.Person.Role, w.team, w.origin, w.role)
		}
		if v.Status != Asserted || v.Primary != w.primary {
			t.Fatalf("event %s status/primary = %q/%v, want asserted/%v", k, v.Status, v.Primary, w.primary)
		}
	}
}
