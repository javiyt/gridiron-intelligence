package gridironintelligence

import (
	"reflect"
	"sort"
	"testing"
)

// participantNames returns the sorted names of every event person whose
// mention role marks it as an event participant (participant or actor) —
// the set that carries primary event identity (ticket #16).
func participantNames(f Features) []string {
	out := []string{}
	for _, ev := range f.Events {
		if ev.Person == nil {
			continue
		}
		if ev.Person.MentionRole == MentionParticipant || ev.Person.MentionRole == MentionActor {
			out = append(out, ev.Person.Name)
		}
	}
	sort.Strings(out)
	return out
}

func allPersonNames(f Features) []string {
	out := []string{}
	for _, ev := range f.Events {
		if ev.Person != nil {
			out = append(out, ev.Person.Name)
		}
	}
	sort.Strings(out)
	return out
}

// TestMentionRoleAttribution pins the ticket #16 acceptance criterion that
// attributed sources are recognized separately from affected players: a
// reporter named inside or beside a person list is a source, not a
// participant, and produces no event and no false event fingerprint.
func TestMentionRoleAttribution(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name  string
		title string
	}{
		{"reporter after person list", "Dolphins sign John Smith, Adam Schefter reports"},
		{"journalist title lead-in", "Dolphins sign Reporter Adam Schefter and John Smith"},
		{"journalist title in list tail", "Dolphins sign John Smith, Journalist Jane Doe reported"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := extract(t, e, article(c.name, NFL, c.title, ""))
			if got := allPersonNames(f); !reflect.DeepEqual(got, []string{"John Smith"}) {
				t.Fatalf("person names %v, want exactly [John Smith]; events %+v", got, f.Events)
			}
			if got := participantNames(f); !reflect.DeepEqual(got, []string{"John Smith"}) {
				t.Fatalf("participant set %v, want [John Smith]", got)
			}
			ev := f.Events[0]
			if ev.Action != "signed" || ev.Person.MentionRole != MentionParticipant {
				t.Fatalf("event %+v, want signed with participant John Smith", ev)
			}
			if len(ev.Evidence) == 0 {
				t.Fatal("event carries no evidence")
			}
		})
	}
}

// TestMentionRoleSpeaker pins that quoted speakers in person lists are not
// affected players: "Dolphins waive John Smith, Jane Doe said" extracts the
// waiver for John Smith only.
func TestMentionRoleSpeaker(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name  string
		title string
	}{
		{"speaker in coordinated list", "Dolphins waive John Smith, Jane Doe said"},
		{"speaker at list end", "Dolphins waive John Smith and Jane Doe noted"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := extract(t, e, article(c.name, NFL, c.title, ""))
			if got := allPersonNames(f); !reflect.DeepEqual(got, []string{"John Smith"}) {
				t.Fatalf("person names %v, want exactly [John Smith]; events %+v", got, f.Events)
			}
			if ev := f.Events[0]; ev.Action != "waived" || ev.Person.MentionRole != MentionParticipant {
				t.Fatalf("event %+v, want waived with participant John Smith", ev)
			}
		})
	}
}

// TestMentionRoleByline pins that bylines never create event participants
// or false event fingerprints (ticket #16).
func TestMentionRoleByline(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, article("byline", NFL, "Dolphins sign John Smith",
		"By Adam Schefter\nThe Miami Dolphins signed John Smith."))
	if got := allPersonNames(f); !reflect.DeepEqual(got, []string{"John Smith"}) {
		t.Fatalf("person names %v, want exactly [John Smith]; events %+v", got, f.Events)
	}
	if f.Events[0].Action != "signed" || f.Events[0].Person.MentionRole != MentionParticipant {
		t.Fatalf("event %+v, want signed with participant John Smith", f.Events[0])
	}
}

// TestMentionRoleContextual pins that historical references keep their
// evidence (the non-primary event is still emitted) but are excluded from
// primary event identity: the contextual person is never a primary
// participant and carries the contextual mention role.
func TestMentionRoleContextual(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, article("hist", NFL, "Dolphins place John Smith on injured reserve",
		"The Miami Dolphins placed John Smith on injured reserve. Previously the Miami Dolphins placed Jane Doe on injured reserve."))
	if len(f.Events) != 2 {
		t.Fatalf("want 2 events (current + contextual), got %+v", f.Events)
	}
	var primary, contextual []string
	for _, ev := range f.Events {
		p := ev.Person
		if p == nil {
			t.Fatalf("event without person: %+v", ev)
		}
		if len(ev.Evidence) == 0 || ev.Evidence[0].Text == "" {
			t.Fatalf("event lost its evidence: %+v", ev)
		}
		if ev.Primary {
			if p.MentionRole != MentionParticipant && p.MentionRole != MentionActor {
				t.Fatalf("primary event person %q has role %q", p.Name, p.MentionRole)
			}
			primary = append(primary, p.Name)
		} else {
			if p.MentionRole != MentionContextual {
				t.Fatalf("non-primary historical person %q has role %q, want contextual", p.Name, p.MentionRole)
			}
			if ev.EventDate != "" {
				t.Fatalf("historical event carries an event date: %+v", ev)
			}
			contextual = append(contextual, p.Name)
		}
	}
	if !reflect.DeepEqual(primary, []string{"John Smith"}) {
		t.Fatalf("primary participants %v, want [John Smith]", primary)
	}
	if !reflect.DeepEqual(contextual, []string{"Jane Doe"}) {
		t.Fatalf("contextual mentions %v, want [Jane Doe] (evidence kept, identity excluded)", contextual)
	}
}

// TestMentionRoleActor pins the actor/participant split: a person-first
// span opening an active clause is the actor of the action; passive and
// team-first spans are affected participants.
func TestMentionRoleActor(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name   string
		title  string
		action string
		role   MentionRole
		person string
	}{
		{"active person-first retirement", "Ronnie Harrison Jr. Retired From Miami", "retired", MentionActor, "Ronnie Harrison Jr."},
		{"active draft declaration", "John Smith declares for the NFL draft", "draft_declared", MentionActor, "John Smith"},
		{"passive waiver", "Jane Doe was waived by Miami", "waived", MentionParticipant, "Jane Doe"},
		{"team-first signing", "Dolphins sign John Smith", "signed", MentionParticipant, "John Smith"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := extract(t, e, article(c.name, NFL, c.title, ""))
			if len(f.Events) != 1 || f.Events[0].Person == nil {
				t.Fatalf("want one person event, got %+v", f.Events)
			}
			ev := f.Events[0]
			if ev.Action != c.action || ev.Person.Name != c.person || ev.Person.MentionRole != c.role {
				t.Fatalf("event action %q person %q role %q, want %q %q %q", ev.Action, ev.Person.Name, ev.Person.MentionRole, c.action, c.person, c.role)
			}
		})
	}
}

// TestMentionRoleRepeatedNames pins that repeated mentions of the same
// person across clauses link to the single extracted action (one
// deduplicated event), and that a later quoted mention of the same person
// does not add a second participant or a false fingerprint.
func TestMentionRoleRepeatedNames(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, article("repeat", NFL, "Dolphins sign John Smith",
		"John Smith signed with Miami. John Smith said he is thrilled to join the team."))
	if len(f.Events) != 1 {
		t.Fatalf("want one deduplicated event, got %+v", f.Events)
	}
	ev := f.Events[0]
	if ev.Action != "signed" || ev.Person.MentionRole != MentionParticipant || ev.Person.Name != "John Smith" {
		t.Fatalf("event %+v, want signed participant John Smith", ev)
	}
	if len(ev.Evidence) != 2 {
		t.Fatalf("want evidence from both clauses, got %+v", ev.Evidence)
	}
}
