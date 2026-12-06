package gridironintelligence

import (
	"reflect"
	"strings"
	"testing"
)

// txEvents extracts the event set of one synthetic article (ticket #18
// fixtures: atomic roster and injury transactions).
func txEvents(t *testing.T, e *Engine, comp Competition, title, content string) []Event {
	t.Helper()
	f := extract(t, e, article("tx", comp, title, content))
	return f.Events
}

// assertTx checks each event against its expected (action, person, team)
// triple and the shared ticket #18 invariants: participant role, asserted
// status, primary flag and per-event source evidence.
func assertTx(t *testing.T, evs []Event, want []struct {
	action, person, team string
}) {
	t.Helper()
	if len(evs) != len(want) {
		t.Fatalf("events = %d, want %d: %+v", len(evs), len(want), evs)
	}
	for i, w := range want {
		v := evs[i]
		if v.Action != w.action || v.Team != w.team {
			t.Fatalf("event %d = action %q team %q, want %q %q: %+v", i, v.Action, v.Team, w.action, w.team, v)
		}
		if v.Person == nil || v.Person.Name != w.person {
			t.Fatalf("event %d person = %+v, want %q", i, v.Person, w.person)
		}
		if v.Person.MentionRole != MentionParticipant {
			t.Fatalf("event %d mention_role = %q, want participant", i, v.Person.MentionRole)
		}
		if v.Status != Asserted || !v.Primary {
			t.Fatalf("event %d status/primary = %q/%v, want asserted/true", i, v.Status, v.Primary)
		}
		if len(v.Evidence) == 0 {
			t.Fatalf("event %d has no source evidence", i)
		}
		found := false
		for _, ev := range v.Evidence {
			if ev.Rule == w.action && strings.Contains(ev.Text, w.person) {
				found = true
			}
		}
		if !found {
			t.Fatalf("event %d evidence does not reference person: %+v", i, v.Evidence)
		}
	}
}

// TestCoordinatedParticipants pins the ticket #18 headline case: one clause
// with two affected participants yields exactly two atomic events.
func TestCoordinatedParticipants(t *testing.T) {
	e := newEngine(t)
	evs := txEvents(t, e, NFL, "Dolphins make roster moves",
		"The Miami Dolphins placed wide receiver Malik Washington and safety Ronnie Harrison Jr. on injured reserve.")
	assertTx(t, evs, []struct {
		action, person, team string
	}{
		{"placed_on_ir", "Malik Washington", "nfl.miami_dolphins"},
		{"placed_on_ir", "Ronnie Harrison Jr.", "nfl.miami_dolphins"},
	})
}

// TestMultiActionSentence: two coordinated actions in one sentence yield
// exactly two events, one per action, with the team resolved from the
// coordinated context.
func TestMultiActionSentence(t *testing.T) {
	e := newEngine(t)
	evs := txEvents(t, e, NFL, "Dolphins make roster moves",
		"The Miami Dolphins signed quarterback John Smith and waived running back Jane Doe.")
	assertTx(t, evs, []struct {
		action, person, team string
	}{
		{"signed", "John Smith", "nfl.miami_dolphins"},
		{"waived", "Jane Doe", "nfl.miami_dolphins"},
	})
}

// TestThreeWayCoordination: three actions in one sentence, the later two
// without any team mention.
func TestThreeWayCoordination(t *testing.T) {
	e := newEngine(t)
	evs := txEvents(t, e, NFL, "Dolphins make roster moves",
		"The Miami Dolphins signed John Smith, waived Jane Doe and released Robert Lee.")
	assertTx(t, evs, []struct {
		action, person, team string
	}{
		{"released", "Robert Lee", "nfl.miami_dolphins"},
		{"signed", "John Smith", "nfl.miami_dolphins"},
		{"waived", "Jane Doe", "nfl.miami_dolphins"},
	})
}

// TestCoordinationWithStatus: each coordinated segment keeps its own
// certainty status (asserted vs rumored).
func TestCoordinationWithStatus(t *testing.T) {
	e := newEngine(t)
	evs := txEvents(t, e, NFL, "Dolphins make roster moves",
		"The Miami Dolphins signed John Smith and reportedly signed Robert Jones.")
	if len(evs) != 2 {
		t.Fatalf("events = %d, want 2: %+v", len(evs), evs)
	}
	byName := map[string]Event{}
	for _, v := range evs {
		if v.Person == nil {
			t.Fatalf("event without person: %+v", v)
		}
		if v.Action != "signed" || v.Team != "nfl.miami_dolphins" {
			t.Fatalf("event = action %q team %q, want signed/dolphins: %+v", v.Action, v.Team, v)
		}
		byName[v.Person.Name] = v
	}
	asserted, ok := byName["John Smith"]
	if !ok || asserted.Status != Asserted {
		t.Fatalf("John Smith status = %+v, want asserted", asserted)
	}
	rumored, ok := byName["Robert Jones"]
	if !ok || rumored.Status != Rumored {
		t.Fatalf("Robert Jones status = %+v, want rumored", rumored)
	}
}

// TestActivatedVersusPlaced: IR activation and IR placement are distinct
// atomic actions and must never match the same text.
func TestActivatedVersusPlaced(t *testing.T) {
	e := newEngine(t)
	got := txEvents(t, e, NFL, "Dolphins injury update",
		"The Miami Dolphins activated wide receiver John Smith from injured reserve.")
	assertTx(t, got, []struct {
		action, person, team string
	}{
		{"activated_from_ir", "John Smith", "nfl.miami_dolphins"},
	})
	placed := txEvents(t, e, NFL, "Dolphins injury update",
		"The Miami Dolphins placed wide receiver John Smith on injured reserve.")
	assertTx(t, placed, []struct {
		action, person, team string
	}{
		{"placed_on_ir", "John Smith", "nfl.miami_dolphins"},
	})
	// Different actions are separate stories, not compatible events.
	x, y := extract(t, e, article("x", NFL, "Dolphins injury update",
		"The Miami Dolphins activated wide receiver John Smith from injured reserve.")),
		extract(t, e, article("y", NFL, "Dolphins injury update",
			"The Miami Dolphins placed wide receiver John Smith on injured reserve."))
	if m := e.Match(x, y); m.Decision != Separate {
		t.Fatalf("activated vs placed decision = %q, want separate: %+v", m.Decision, m)
	}
}

// TestPUPActivation: PUP activation is its own action and NFL-only.
func TestPUPActivation(t *testing.T) {
	e := newEngine(t)
	evs := txEvents(t, e, NFL, "Lions injury update",
		"The Detroit Lions activated John Smith from the PUP list.")
	assertTx(t, evs, []struct {
		action, person, team string
	}{
		{"activated_from_pup", "John Smith", "nfl.detroit_lions"},
	})
	// PUP is an NFL designation: the same text in a CFL article yields
	// no event.
	cfl := txEvents(t, e, CFL, "Lions injury update",
		"The BC Lions activated John Smith from the PUP list.")
	if len(cfl) != 0 {
		t.Fatalf("CFL PUP events = %+v, want none", cfl)
	}
}

// TestPracticeSquadMoves: practice-squad signing, elevation and return are
// distinct atomic actions.
func TestPracticeSquadMoves(t *testing.T) {
	e := newEngine(t)
	evs := txEvents(t, e, NFL, "Dolphins practice squad moves",
		"The Miami Dolphins signed wide receiver John Smith to the practice squad.")
	// The plain signed byproduct is suppressed: exactly one atomic event.
	assertTx(t, evs, []struct {
		action, person, team string
	}{
		{"placed_on_practice_squad", "John Smith", "nfl.miami_dolphins"},
	})

	elev := txEvents(t, e, NFL, "Dolphins practice squad moves",
		"The Miami Dolphins elevated running back Robert Jones from the practice squad.")
	assertTx(t, elev, []struct {
		action, person, team string
	}{
		{"elevated", "Robert Jones", "nfl.miami_dolphins"},
	})

	ret := txEvents(t, e, NFL, "Dolphins practice squad moves",
		"The Miami Dolphins sent running back Robert Jones back to the practice squad.")
	assertTx(t, ret, []struct {
		action, person, team string
	}{
		{"returned_to_practice_squad", "Robert Jones", "nfl.miami_dolphins"},
	})

	// The same vocabulary works in the UFL via "reserves".
	ufl := txEvents(t, e, UFL, "Stallions practice squad moves",
		"The Birmingham Stallions moved John Smith to the reserves.")
	assertTx(t, ufl, []struct {
		action, person, team string
	}{
		{"placed_on_practice_squad", "John Smith", "ufl.birmingham_stallions"},
	})
}

// TestPassiveTransactions: passive forms resolve participant, team and
// status the same way the active forms do.
func TestPassiveTransactions(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		title, content, action, person, team string
	}{
		{"Jets transactions", "John Smith was claimed by the Jets.", "claimed", "John Smith", "nfl.new_york_jets"},
		{"Dolphins transactions", "Jane Doe was waived by the Dolphins.", "waived", "Jane Doe", "nfl.miami_dolphins"},
		{"Colts transactions", "Robert Jones was released by the Colts.", "released", "Robert Jones", "nfl.indianapolis_colts"},
		{"Colts transactions", "Robert Jones was released.", "released", "Robert Jones", "nfl.indianapolis_colts"},
		{"Giants transactions", "Aisha Carter was claimed off the practice squad.", "claimed", "Aisha Carter", "nfl.new_york_giants"},
		{"Seahawks transactions", "John Smith was placed on injured reserve.", "placed_on_ir", "John Smith", "nfl.seattle_seahawks"},
		{"Cardinals transactions", "John Smith was placed on the PUP list.", "placed_on_pup", "John Smith", "nfl.arizona_cardinals"},
	}
	for _, c := range cases {
		evs := txEvents(t, e, NFL, c.title, c.content)
		assertTx(t, evs, []struct {
			action, person, team string
		}{
			{c.action, c.person, c.team},
		})
	}
}

// TestGenericHeadline: a generic roster-move headline contributes no event
// of its own; only the specific actions in the body do.
func TestGenericHeadline(t *testing.T) {
	e := newEngine(t)
	evs := txEvents(t, e, NFL, "Dolphins make roster moves",
		"The Miami Dolphins waived Jane Doe and signed Robert Jones.")
	assertTx(t, evs, []struct {
		action, person, team string
	}{
		{"signed", "Robert Jones", "nfl.miami_dolphins"},
		{"waived", "Jane Doe", "nfl.miami_dolphins"},
	})
}

// TestHistoricalExclusion: history-marked coordinated segments stay
// contextual and never primary.
func TestHistoricalExclusion(t *testing.T) {
	e := newEngine(t)
	evs := txEvents(t, e, NFL, "Dolphins transactions",
		"The Miami Dolphins signed John Smith last season and waived Jane Doe.")
	if len(evs) != 2 {
		t.Fatalf("events = %d, want 2: %+v", len(evs), evs)
	}
	byName := map[string]Event{}
	for _, v := range evs {
		if v.Person == nil {
			t.Fatalf("event without person: %+v", v)
		}
		byName[v.Person.Name] = v
	}
	hist, ok := byName["John Smith"]
	if !ok || hist.Primary || hist.Person.MentionRole != MentionContextual || hist.EventDate != "" {
		t.Fatalf("historical event = %+v, want non-primary contextual with no event date", hist)
	}
	current, ok := byName["Jane Doe"]
	if !ok || !current.Primary {
		t.Fatalf("current event = %+v, want primary", current)
	}
}

// TestExtractionDeterminism: the expanded extraction is byte-stable across
// repeated runs on the multi-action fixture.
func TestExtractionDeterminism(t *testing.T) {
	e := newEngine(t)
	a := article("det", NFL, "Dolphins make roster moves",
		"The Miami Dolphins signed quarterback John Smith, waived running back Jane Doe and placed wide receiver Robert Jones on injured reserve.")
	first := extract(t, e, a)
	for i := 0; i < 3; i++ {
		again := extract(t, e, a)
		if !reflect.DeepEqual(first, again) {
			t.Fatalf("extract run %d differs from the first run", i)
		}
	}
	evs := first.Events
	if len(evs) != 3 {
		t.Fatalf("determinism fixture events = %d, want 3: %+v", len(evs), evs)
	}
	for _, v := range evs {
		if v.Team != "nfl.miami_dolphins" {
			t.Fatalf("determinism fixture team = %q, want dolphins: %+v", v.Team, v)
		}
	}
}

// TestShortReferenceInCoordination: a coordinated segment may carry a
// document-local short reference resolved against the first full mention.
func TestShortReferenceInCoordination(t *testing.T) {
	e := newEngine(t)
	evs := txEvents(t, e, NFL, "Dolphins sign John Smith and Jane Doe",
		"The Miami Dolphins signed John Smith and Jane Doe, and waived Smith.")
	// Signed pair plus one waived event for the short reference Smith.
	if len(evs) != 3 {
		t.Fatalf("events = %d, want 3: %+v", len(evs), evs)
	}
	var waived *Event
	for i := range evs {
		if evs[i].Action == "waived" {
			waived = &evs[i]
		}
	}
	if waived == nil || waived.Person == nil || waived.Person.Name != "Smith" {
		t.Fatalf("waived event = %+v, want short reference Smith", waived)
	}
	res := waived.Person.Resolution
	if res == nil || !res.Resolved || res.Name != "John Smith" || res.Key != "john smith" {
		t.Fatalf("waived resolution = %+v, want resolved to John Smith", res)
	}
	if waived.Team != "nfl.miami_dolphins" {
		t.Fatalf("waived team = %q, want dolphins", waived.Team)
	}
}
