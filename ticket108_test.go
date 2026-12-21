package gridironintelligence

import (
	"reflect"
	"testing"
)

// TestTicket108... pins the attribution-marker word boundary (issue #108):
// attributionRE is applied to the clause text before a person span and was
// anchored only at its end, so it matched the literal "per" inside the role
// "long snapper" and classified the player after it as an attributed source,
// dropping the person and emitting missing_person. The marker now requires a
// word boundary, so only a real attribution ("per X", "via X", "according to
// X") still excludes the span, and every role prefix extracts like any other.

// The reachable case the issue documents: the role "long snapper" is in the
// catalogue, and "long snapper " ends in "per". The person after the role is
// the affected player, not a source.
func TestT108LongSnapperIsAPerson(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, article("t108-snapper", NFL,
		"The Tennessee Titans activated long snapper Rosal I. Tuttlewell from injured reserve.", ""))
	if len(f.Events) != 1 {
		t.Fatalf("want one event, got %d: %+v", len(f.Events), f.Events)
	}
	ev := f.Events[0]
	if ev.Action != "activated_from_ir" {
		t.Errorf("action = %q, want activated_from_ir", ev.Action)
	}
	if ev.Person == nil || ev.Person.Name != "Rosal I. Tuttlewell" {
		t.Fatalf("person = %+v, want Rosal I. Tuttlewell (the role must not end the person)", ev.Person)
	}
	if ev.Person.MentionRole != MentionParticipant {
		t.Errorf("mention role = %v, want participant", ev.Person.MentionRole)
	}
	if ev.Team != "nfl.tennessee_titans" {
		t.Errorf("team = %q, want nfl.tennessee_titans", ev.Team)
	}
}

// A role whose text ends in a marker-like substring keeps working across the
// vocabulary: every multi-word catalogue role that ends in "per", "via" or a
// marker fragment extracts its person.
func TestT108RolesEndingInMarkerSubstrings(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name string
		role string
	}{
		{"role ending in per", "long snapper"},
		{"role not marker-like (control)", "designated player"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := extract(t, e, article("t108-role", NFL,
				"The Tennessee Titans activated "+c.role+" Rosal I. Tuttlewell from injured reserve.", ""))
			if len(f.Events) != 1 || f.Events[0].Person == nil || f.Events[0].Person.Name != "Rosal I. Tuttlewell" {
				t.Fatalf("role %q: events %+v, want one event for Rosal I. Tuttlewell", c.role, f.Events)
			}
		})
	}
}

// Genuine attribution markers still exclude the span they precede: the person
// after "per", "via" or "according to" is a source, not a participant, and
// produces no event of its own.
func TestT108RealAttributionStillExcludes(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name  string
		title string
	}{
		{"per marker", "Dolphins sign John Smith per Adam Schefter"},
		{"via marker", "Dolphins sign John Smith via Adam Schefter"},
		{"according to marker", "Dolphins sign John Smith, according to Adam Schefter"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := extract(t, e, article("t108-attr", NFL, c.title, ""))
			if got := allPersonNames(f); !reflect.DeepEqual(got, []string{"John Smith"}) {
				t.Fatalf("person names %v, want exactly [John Smith]; events %+v", got, f.Events)
			}
			if ev := f.Events[0]; ev.Person.MentionRole != MentionParticipant {
				t.Fatalf("event %+v, want John Smith as participant", ev)
			}
		})
	}
}
