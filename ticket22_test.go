package gridironintelligence

import (
	"testing"
)

// TestTicket22... pins the clause-scoped linguistic status detection of
// ticket #22: asserted, planned, rumored, negated, denied, canceled and
// corrected statuses within their clause scope; attribution, conditionals
// and conjunctions without leaking status between clauses; and the rule
// that non-asserted or conflicting claims never merge or fingerprint as
// completed events. Every test has explicit expected outputs; all are
// deterministic and offline.

// statusByAction returns the extracted events of f whose action equals a
// and (when person is non-empty) whose person name equals person.
func statusByAction(t *testing.T, f Features, a, person string) []Event {
	t.Helper()
	out := []Event{}
	for _, ev := range f.Events {
		if ev.Action != a {
			continue
		}
		if person != "" {
			if ev.Person == nil || ev.Person.Name != person {
				continue
			}
		}
		out = append(out, ev)
	}
	return out
}

func assertStatus(t *testing.T, evs []Event, status Status) {
	t.Helper()
	if len(evs) != 1 {
		t.Fatalf("want 1 event, got %+v", evs)
	}
	if evs[0].Status != status {
		t.Fatalf("event status = %q, want %q: %+v", evs[0].Status, status, evs[0])
	}
}

func TestTicket22DeniedVsNegated(t *testing.T) {
	e := newEngine(t)

	t.Run("denied claim", func(t *testing.T) {
		f := extract(t, e, article("s-denied", NFL, "Dolphins update",
			"The Dolphins denied reports it signed John Smith."))
		assertStatus(t, statusByAction(t, f, "signed", "John Smith"), Denied)
	})

	t.Run("negated action", func(t *testing.T) {
		f := extract(t, e, article("s-negated", NFL, "Dolphins update",
			"John Smith was not waived by the Dolphins."))
		assertStatus(t, statusByAction(t, f, "waived", "John Smith"), Negated)
	})

	t.Run("negated team action", func(t *testing.T) {
		f := extract(t, e, article("s-negated-team", NFL, "Dolphins update",
			"The Dolphins did not waive John Smith."))
		assertStatus(t, statusByAction(t, f, "waived", "John Smith"), Negated)
	})
}

func TestTicket22CanceledAndCorrected(t *testing.T) {
	e := newEngine(t)

	t.Run("canceled signing", func(t *testing.T) {
		f := extract(t, e, article("s-canceled", NFL, "Dolphins update",
			"The Dolphins canceled the signing of John Smith."))
		assertStatus(t, statusByAction(t, f, "signed", "John Smith"), Canceled)
	})

	t.Run("corrected report", func(t *testing.T) {
		f := extract(t, e, article("s-corrected", NFL, "Dolphins update",
			"The earlier report that the Dolphins signed John Smith was corrected."))
		assertStatus(t, statusByAction(t, f, "signed", "John Smith"), Corrected)
	})

	t.Run("retracted report", func(t *testing.T) {
		f := extract(t, e, article("s-retracted", NFL, "Dolphins update",
			"The Dolphins retracted its report that it signed John Smith."))
		assertStatus(t, statusByAction(t, f, "signed", "John Smith"), Corrected)
	})

	t.Run("negation outranks cancellation", func(t *testing.T) {
		// A negated action in one clause stays negated even when another
		// clause in the same paragraph talks about cancellation.
		f := extract(t, e, article("s-not-canceled", NFL, "Dolphins update",
			"The Dolphins did not waive John Smith. The signing of Jane Doe was not canceled."))
		assertStatus(t, statusByAction(t, f, "waived", "John Smith"), Negated)
		// "was not canceled" (even-parity negation of cancellation) is not
		// a matchable canceled-signing form, so it must not surface as a
		// canceled event either way.
		for _, ev := range statusByAction(t, f, "signed", "Jane Doe") {
			if ev.Status == Canceled {
				t.Fatalf("negated cancellation must not be canceled: %+v", ev)
			}
		}
	})
}

func TestTicket22PlannedAndQuotations(t *testing.T) {
	e := newEngine(t)

	t.Run("conditional signing is planned", func(t *testing.T) {
		f := extract(t, e, article("s-plan", NFL, "Dolphins update",
			"The Dolphins will sign John Smith."))
		assertStatus(t, statusByAction(t, f, "signed", "John Smith"), Planned)
	})

	t.Run("coach quotation with conditional", func(t *testing.T) {
		// The quoted conditional inside a speaker attribution is planned,
		// never asserted; the speaker is not an event participant.
		f := extract(t, e, article("s-quote", NFL, "Dolphins injury update",
			`Head Coach Mike Taylor said, "John Smith may return to practice this week."`))
		assertStatus(t, statusByAction(t, f, "practice_return", "John Smith"), Planned)
		for _, ev := range f.Events {
			if ev.Person == nil {
				continue
			}
			if ev.Person.Name == "Mike Taylor" {
				t.Fatalf("speaker must not be an event participant: %+v", ev)
			}
		}
	})
}

func TestTicket22MixedStatusParagraph(t *testing.T) {
	e := newEngine(t)
	// One paragraph, four clauses, four different statuses: the statuses
	// must stay per clause, with no leakage between them.
	f := extract(t, e, article("s-mixed", NFL, "Dolphins update",
		"The Miami Dolphins signed John Smith. "+
			"The Dolphins denied reports it waived Jane Doe. "+
			"John Doe was not waived. "+
			"The Dolphins may sign Jane Doe."))
	assertStatus(t, statusByAction(t, f, "signed", "John Smith"), Asserted)
	assertStatus(t, statusByAction(t, f, "waived", "Jane Doe"), Denied)
	assertStatus(t, statusByAction(t, f, "waived", "John Doe"), Negated)
	assertStatus(t, statusByAction(t, f, "signed", "Jane Doe"), Planned)
}

func TestTicket22AdversativeSplit(t *testing.T) {
	e := newEngine(t)
	// Ticket #22 edge case: "team denies report it signed X but confirms
	// signing Y" — the denial must not leak into the confirmed clause.
	f := extract(t, e, article("s-adversative", NFL, "Dolphins update",
		"The Dolphins denied reports it signed John Smith, but confirmed the signing of Jane Doe."))
	assertStatus(t, statusByAction(t, f, "signed", "John Smith"), Denied)
	assertStatus(t, statusByAction(t, f, "signed", "Jane Doe"), Asserted)
}

func TestTicket22NoStatusLeakBetweenSegments(t *testing.T) {
	e := newEngine(t)
	// "reportedly" applies only to its own coordinated segment; the
	// second segment keeps its own conditional status.
	f := extract(t, e, article("s-noleak", NFL, "Dolphins update",
		"Reportedly, the Dolphins signed John Smith and will sign Jane Doe."))
	assertStatus(t, statusByAction(t, f, "signed", "John Smith"), Rumored)
	assertStatus(t, statusByAction(t, f, "signed", "Jane Doe"), Planned)
}

func TestTicket22DoubleNegative(t *testing.T) {
	e := newEngine(t)

	t.Run("did not deny", func(t *testing.T) {
		f := extract(t, e, article("s-dn-1", NFL, "Dolphins update",
			"The Dolphins did not deny reports it signed John Smith."))
		assertStatus(t, statusByAction(t, f, "signed", "John Smith"), Asserted)
	})

	t.Run("not false", func(t *testing.T) {
		f := extract(t, e, article("s-dn-2", NFL, "Dolphins update",
			"It was not false that the Dolphins signed John Smith."))
		assertStatus(t, statusByAction(t, f, "signed", "John Smith"), Asserted)
	})
}

func TestTicket22Attribution(t *testing.T) {
	e := newEngine(t)

	t.Run("media assertion is asserted, not verified", func(t *testing.T) {
		// A media assertion is a reported claim (asserted) and never
		// independent verification; the attributed reporter is not a
		// participant.
		f := extract(t, e, article("s-media", NFL, "Dolphins update",
			"According to Adam Schefter, the Dolphins signed John Smith."))
		assertStatus(t, statusByAction(t, f, "signed", "John Smith"), Asserted)
		for _, ev := range f.Events {
			if ev.Person != nil && ev.Person.Name == "Adam Schefter" {
				t.Fatalf("attributed source must not be an event participant: %+v", ev)
			}
		}
	})

	t.Run("sources say is rumored", func(t *testing.T) {
		f := extract(t, e, article("s-sources", NFL, "Dolphins update",
			"Sources say the Dolphins signed John Smith."))
		assertStatus(t, statusByAction(t, f, "signed", "John Smith"), Rumored)
	})

	t.Run("attributed conditional is rumored", func(t *testing.T) {
		// Attribution outranks conditionality: an attributed rumor is
		// never a completed event.
		f := extract(t, e, article("s-attr-conditional", NFL, "Dolphins update",
			"Sources say the Dolphins may sign John Smith."))
		assertStatus(t, statusByAction(t, f, "signed", "John Smith"), Rumored)
	})
}

func TestTicket22ContradictoryReports(t *testing.T) {
	e := newEngine(t)

	t.Run("both claims kept with per-event status", func(t *testing.T) {
		f := extract(t, e, article("s-contradict", NFL, "Dolphins update",
			"The Dolphins signed John Smith. The Dolphins denied reports it signed John Smith."))
		evs := statusByAction(t, f, "signed", "John Smith")
		if len(evs) != 2 {
			t.Fatalf("want 2 events (asserted + denied), got %+v", evs)
		}
		statuses := map[Status]bool{}
		for _, ev := range evs {
			statuses[ev.Status] = true
		}
		if !statuses[Asserted] || !statuses[Denied] {
			t.Fatalf("want one asserted and one denied event, got %+v", evs)
		}
	})

	t.Run("denied claim never matches or fingerprints as completed", func(t *testing.T) {
		a := extract(t, e, datedArticle("s-c-a", NFL, "Dolphins sign Smith",
			"The Miami Dolphins signed John Smith.", "2026-11-20"))
		b := extract(t, e, datedArticle("s-c-b", NFL, "Dolphins deny signing",
			"The Miami Dolphins denied reports it signed John Smith.", "2026-11-20"))
		asserted := statusByAction(t, a, "signed", "John Smith")
		denied := statusByAction(t, b, "signed", "John Smith")
		assertStatus(t, asserted, Asserted)
		assertStatus(t, denied, Denied)
		// Strict fingerprint requires an asserted event.
		if _, ok := Fingerprint(asserted[0]); !ok {
			t.Fatalf("asserted dated event must fingerprint: %+v", asserted[0])
		}
		if _, ok := Fingerprint(denied[0]); ok {
			t.Fatalf("denied event must not fingerprint: %+v", denied[0])
		}
		// Story matching requires both sides asserted: contradictory
		// reports can never merge as one completed event.
		m := e.Match(a, b)
		if m.Decision == SameStory || m.Decision == Duplicate {
			t.Fatalf("contradictory reports must not merge: %+v", m)
		}
	})
}

func TestTicket22StatusDeterminism(t *testing.T) {
	e := newEngine(t)
	a := article("s-det", NFL, "Dolphins update",
		"The Dolphins denied reports it signed John Smith, but confirmed the signing of Jane Doe.")
	first := extract(t, e, a)
	for i := 0; i < 3; i++ {
		again := extract(t, e, a)
		if len(again.Events) != len(first.Events) {
			t.Fatalf("event count changed: %d vs %d", len(again.Events), len(first.Events))
		}
		for i := range again.Events {
			if again.Events[i].Status != first.Events[i].Status {
				t.Fatalf("status not deterministic: %q vs %q", again.Events[i].Status, first.Events[i].Status)
			}
		}
	}
}
