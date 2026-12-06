package gridironintelligence

import (
	"reflect"
	"testing"
)

// recEvents extracts the event set of one synthetic NCAA article (ticket
// #20 fixtures: commitments, decommitments, offers, portal entry/withdrawal
// and destination commitments).
func recEvents(t *testing.T, e *Engine, title, content string) []Event {
	t.Helper()
	f := extract(t, e, article("rc", NCAA, title, content))
	return f.Events
}

// assertRecEvent checks one event against its expected structured shape and
// the shared ticket #20 invariants: the event competition, asserted status,
// primary flag and per-event source evidence.
func assertRecEvent(t *testing.T, evs []Event, want struct {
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
	if v.Competition != NCAA || v.Status != Asserted || !v.Primary {
		t.Fatalf("event competition/status/primary = %q/%q/%v, want NCAA/asserted/true", v.Competition, v.Status, v.Primary)
	}
	if len(v.Evidence) == 0 {
		t.Fatalf("event has no source evidence")
	}
}

// TestCommitment pins commitment extraction: the plain form, the FCS
// destination, and the destination commitment with origin preserved
// ("Michigan QB John Smith committed to Ohio State" keeps Michigan as the
// origin program and Ohio State as the destination, with exactly one
// atomic event).
func TestCommitment(t *testing.T) {
	e := newEngine(t)
	plain := recEvents(t, e, "Smith commits", "John Smith committed to Ohio State.")
	assertRecEvent(t, plain, struct {
		action, person, team, origin, role string
	}{"committed", "John Smith", "ncaa.ohio_state_buckeyes", "", ""})

	fcs := recEvents(t, e, "Smith commits", "John Smith committed to Furman.")
	assertRecEvent(t, fcs, struct {
		action, person, team, origin, role string
	}{"committed", "John Smith", "ncaa.furman_paladins", "", ""})

	origin := recEvents(t, e, "Smith commits", "Michigan QB John Smith committed to Ohio State.")
	assertRecEvent(t, origin, struct {
		action, person, team, origin, role string
	}{"committed", "John Smith", "ncaa.ohio_state_buckeyes", "ncaa.michigan_wolverines", "QB"})

	// Missing destination: no endpoint is inferred and no event is emitted.
	missing := recEvents(t, e, "Smith commits", "John Smith committed.")
	if len(missing) != 0 {
		t.Fatalf("missing-destination commitment events = %+v, want none", missing)
	}
}

// TestCommitmentIntentVsCompleted pins the status split (ticket #20
// acceptance criterion): announced intentions are planned, completed
// commitments are asserted, and the two never match as the same story.
func TestCommitmentIntentVsCompleted(t *testing.T) {
	e := newEngine(t)
	plans := recEvents(t, e, "Smith plans", "John Smith plans to commit to Ohio State.")
	if len(plans) != 1 || plans[0].Action != "committed" || plans[0].Status != Planned {
		t.Fatalf("planned commitment = %+v, want one committed event with status planned", plans)
	}
	will := recEvents(t, e, "Smith will commit", "John Smith will commit to Ohio State.")
	if len(will) != 1 || will[0].Status != Planned {
		t.Fatalf("will-commit = %+v, want one committed event with status planned", will)
	}
	did := recEvents(t, e, "Smith commits", "John Smith committed to Ohio State.")
	if len(did) != 1 || did[0].Status != Asserted {
		t.Fatalf("completed commitment = %+v, want one committed event with status asserted", did)
	}
	mp := extract(t, e, article("p", NCAA, "Smith plans", "John Smith plans to commit to Ohio State."))
	md := extract(t, e, article("d", NCAA, "Smith commits", "John Smith committed to Ohio State."))
	if m := e.Match(mp, md); m.Decision != Separate {
		t.Fatalf("planned vs completed commitment decision = %q, want separate: %+v", m.Decision, m)
	}
}

// TestDecommitment pins decommitment extraction from the committing
// program: the program left is preserved as the origin, ambiguous school
// nicknames abstain, and announced intentions are planned.
func TestDecommitment(t *testing.T) {
	e := newEngine(t)
	evs := recEvents(t, e, "Smith decommits", "John Smith decommitted from Michigan.")
	assertRecEvent(t, evs, struct {
		action, person, team, origin, role string
	}{"decommitted", "John Smith", "ncaa.michigan_wolverines", "ncaa.michigan_wolverines", ""})

	plans := recEvents(t, e, "Smith decommits", "John Smith plans to decommit from Michigan.")
	if len(plans) != 1 || plans[0].Action != "decommitted" || plans[0].Status != Planned {
		t.Fatalf("planned decommitment = %+v, want one decommitted event with status planned", plans)
	}
	// Ambiguous nickname: "Tigers" maps to many NCAA programs, so no team
	// is resolved and no event is emitted (never an ID by guesswork).
	ambiguous := recEvents(t, e, "Smith decommits", "John Smith decommitted from the Tigers.")
	if len(ambiguous) != 0 {
		t.Fatalf("ambiguous decommitment events = %+v, want none", ambiguous)
	}
}

// TestScholarshipOffer pins offer extraction from the offering program and
// the prospect's perspective, with the person resolved to the recipient
// (never the offering staff) and different prospects kept distinct.
func TestScholarshipOffer(t *testing.T) {
	e := newEngine(t)
	offered := recEvents(t, e, "Ohio State offer", "Ohio State offered John Smith a scholarship.")
	assertRecEvent(t, offered, struct {
		action, person, team, origin, role string
	}{"scholarship_offered", "John Smith", "ncaa.ohio_state_buckeyes", "", ""})

	extended := recEvents(t, e, "Ohio State offer", "Ohio State extended an offer to John Smith.")
	assertRecEvent(t, extended, struct {
		action, person, team, origin, role string
	}{"scholarship_offered", "John Smith", "ncaa.ohio_state_buckeyes", "", ""})

	received := recEvents(t, e, "Smith offer", "John Smith received an offer from Ohio State.")
	assertRecEvent(t, received, struct {
		action, person, team, origin, role string
	}{"scholarship_offered", "John Smith", "ncaa.ohio_state_buckeyes", "", ""})

	passive := recEvents(t, e, "Smith offer", "John Smith was offered a scholarship by Ohio State.")
	assertRecEvent(t, passive, struct {
		action, person, team, origin, role string
	}{"scholarship_offered", "John Smith", "ncaa.ohio_state_buckeyes", "", ""})
	if passive[0].Person.MentionRole != MentionParticipant {
		t.Fatalf("passive offer mention role = %q, want participant", passive[0].Person.MentionRole)
	}

	// Different prospects: each offer stays bound to its own person and
	// program; no cross-assignment between the two events.
	both := recEvents(t, e, "Offers",
		"Ohio State offered John Smith a scholarship. Michigan offered Jane Doe a scholarship.")
	if len(both) != 2 {
		t.Fatalf("two-prospect offers = %+v, want two events", both)
	}
	byPerson := map[string]Event{}
	for _, v := range both {
		if v.Person == nil {
			t.Fatalf("offer event without person: %+v", v)
		}
		byPerson[v.Person.Name] = v
	}
	if v, ok := byPerson["John Smith"]; !ok || v.Team != "ncaa.ohio_state_buckeyes" {
		t.Fatalf("John Smith offer = %+v, want team ncaa.ohio_state_buckeyes", v)
	}
	if v, ok := byPerson["Jane Doe"]; !ok || v.Team != "ncaa.michigan_wolverines" {
		t.Fatalf("Jane Doe offer = %+v, want team ncaa.michigan_wolverines", v)
	}
}

// TestTransferPortalEntryAndExit pins portal entry and withdrawal as
// distinct actions: entry at the current program, withdrawal as its own
// event, announced intentions as planned, and no inference of a completed
// transfer from a portal action.
func TestTransferPortalEntryAndExit(t *testing.T) {
	e := newEngine(t)
	entered := recEvents(t, e, "Michigan portal news", "Michigan QB John Smith entered the transfer portal.")
	assertRecEvent(t, entered, struct {
		action, person, team, origin, role string
	}{"transfer_portal_entered", "John Smith", "ncaa.michigan_wolverines", "", "QB"})
	for _, v := range entered {
		if v.Action == "traded" || v.Action == "committed" || v.Action == "signed" {
			t.Fatalf("portal entry inferred a completed move: %+v", v)
		}
	}

	// Announced intention versus completed entry (ticket #20 acceptance
	// criterion): plans to enter are planned, entered is asserted.
	plans := recEvents(t, e, "Michigan portal news", "Michigan QB John Smith plans to enter the transfer portal.")
	if len(plans) != 1 || plans[0].Action != "transfer_portal_entered" || plans[0].Status != Planned {
		t.Fatalf("planned portal entry = %+v, want one transfer_portal_entered event with status planned", plans)
	}

	withdrew := recEvents(t, e, "Michigan portal news", "Michigan QB John Smith withdrew from the transfer portal.")
	assertRecEvent(t, withdrew, struct {
		action, person, team, origin, role string
	}{"transfer_portal_exited", "John Smith", "ncaa.michigan_wolverines", "", "QB"})
	for _, v := range withdrew {
		if v.Action == "traded" || v.Action == "committed" {
			t.Fatalf("portal withdrawal inferred a completed transfer: %+v", v)
		}
	}
}

// TestPortalEntryThenDestinationCommitment pins the headline case: a
// prospect enters the portal at one program and later commits to another;
// both actions are extracted, portal entry at the origin program and the
// commitment at the destination program, as two distinct events.
func TestPortalEntryThenDestinationCommitment(t *testing.T) {
	e := newEngine(t)
	evs := recEvents(t, e, "Smith moves on",
		"Michigan QB John Smith entered the transfer portal. John Smith committed to Ohio State.")
	if len(evs) != 2 {
		t.Fatalf("portal-plus-commitment events = %+v, want two", evs)
	}
	got := map[string]Event{}
	for _, v := range evs {
		if v.Person == nil {
			t.Fatalf("event without person: %+v", v)
		}
		got[v.Action] = v
	}
	portal, ok := got["transfer_portal_entered"]
	if !ok || portal.Team != "ncaa.michigan_wolverines" {
		t.Fatalf("portal entry = %+v, want team ncaa.michigan_wolverines", portal)
	}
	commit, ok := got["committed"]
	if !ok || commit.Team != "ncaa.ohio_state_buckeyes" {
		t.Fatalf("commitment = %+v, want team ncaa.ohio_state_buckeyes", commit)
	}
	if portal.Person.Name != "John Smith" || commit.Person.Name != "John Smith" {
		t.Fatalf("portal/commitment persons = %q/%q, want John Smith on both", portal.Person.Name, commit.Person.Name)
	}
}

// TestRepeatedAndMultiProspectCommitments pins the negative cases: a
// repeated commitment yields exactly one atomic event (merged evidence,
// not a duplicate), and two prospects committing to the same school yield
// two events bound to their own persons.
func TestRepeatedAndMultiProspectCommitments(t *testing.T) {
	e := newEngine(t)
	repeated := recEvents(t, e, "Smith commits",
		"John Smith committed to Ohio State. John Smith committed to Ohio State.")
	if len(repeated) != 1 {
		t.Fatalf("repeated commitment events = %+v, want one", repeated)
	}
	if len(repeated[0].Evidence) != 2 {
		t.Fatalf("repeated commitment evidence = %+v, want two merged", repeated[0].Evidence)
	}

	both := recEvents(t, e, "Smith and Doe commit",
		"John Smith and Jane Doe committed to Ohio State.")
	if len(both) != 2 {
		t.Fatalf("two-prospect commitment events = %+v, want two", both)
	}
	for _, v := range both {
		if v.Action != "committed" || v.Team != "ncaa.ohio_state_buckeyes" || v.Person == nil {
			t.Fatalf("two-prospect event = %+v, want committed at ncaa.ohio_state_buckeyes with a person", v)
		}
	}
	if both[0].Person.Name == both[1].Person.Name {
		t.Fatalf("both events bound to the same person: %+v", both)
	}
}

// TestAmbiguousSchoolAliases pins the ambiguous-alias negative case for
// commitments: a nickname that maps to several NCAA programs resolves to
// nothing and yields no event, while the fully qualified name resolves.
func TestAmbiguousSchoolAliases(t *testing.T) {
	e := newEngine(t)
	ambiguous := recEvents(t, e, "Smith commits", "John Smith committed to the Tigers.")
	if len(ambiguous) != 0 {
		t.Fatalf("ambiguous commitment events = %+v, want none", ambiguous)
	}
	qualified := recEvents(t, e, "Smith commits", "John Smith committed to the LSU Tigers.")
	assertRecEvent(t, qualified, struct {
		action, person, team, origin, role string
	}{"committed", "John Smith", "ncaa.lsu_tigers", "", ""})
}

// TestRecruitingReport pins the multi-clause recruiting report: one atomic
// event per action with person, program, origin and status, byte-identical
// repeated runs (determinism), and no inferred player roster (every person
// is a discovered mention with source evidence only).
func TestRecruitingReport(t *testing.T) {
	e := newEngine(t)
	a := article("rc", NCAA, "Recruiting and portal news",
		"Ohio State offered John Smith a scholarship. John Smith committed to Ohio State. Michigan RB Robert Jones entered the transfer portal. Robert Jones committed to Furman.")
	first := extract(t, e, a)
	for i := 0; i < 3; i++ {
		if !reflect.DeepEqual(first, extract(t, e, a)) {
			t.Fatalf("extract run %d differs from the first run", i)
		}
	}
	evs := first.Events
	if len(evs) != 4 {
		t.Fatalf("events = %d, want 4: %+v", len(evs), evs)
	}
	want := map[string]struct {
		person, team, origin string
		primary              bool
	}{
		"scholarship_offered":     {"John Smith", "ncaa.ohio_state_buckeyes", "", true},
		"committed|ohio_state":    {"John Smith", "ncaa.ohio_state_buckeyes", "", true},
		"transfer_portal_entered": {"Robert Jones", "ncaa.michigan_wolverines", "", true},
		"committed|furman":        {"Robert Jones", "ncaa.furman_paladins", "", false}, // fourth content clause is supplementary
	}
	for _, v := range evs {
		if v.Person == nil || v.Person.Key == "" {
			t.Fatalf("event without discovered person: %+v", v)
		}
		if len(v.Evidence) == 0 {
			t.Fatalf("event without source evidence: %+v", v)
		}
		key := v.Action
		if v.Action == "committed" {
			if v.Team == "ncaa.furman_paladins" {
				key = "committed|furman"
			} else {
				key = "committed|ohio_state"
			}
		}
		w, ok := want[key]
		if !ok {
			t.Fatalf("unexpected event: %+v", v)
		}
		delete(want, key)
		if v.Person.Name != w.person || v.Team != w.team || v.Origin != w.origin {
			t.Fatalf("event %s = person %q team %q origin %q, want %q %q %q", key, v.Person.Name, v.Team, v.Origin, w.person, w.team, w.origin)
		}
		if v.Status != Asserted || v.Primary != w.primary {
			t.Fatalf("event %s status/primary = %q/%v, want asserted/%v", key, v.Status, v.Primary, w.primary)
		}
	}
	if len(want) != 0 {
		t.Fatalf("missing events: %+v (got %+v)", want, evs)
	}
}
