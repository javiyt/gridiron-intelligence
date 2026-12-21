package gridironintelligence

import "testing"

// TestTicket109... pins the month-name/modal-verb split in statusOf (issue
// #109): planRE was case-insensitive and \bmay\b matched the month name, so
// any article containing "May" graded Planned — a past result dated in May
// was reported as a future event, and the Planned grade blocked same-story
// matching against the asserted rendering of the same result. The month
// readings ("May 5", "May 5, 2026", "in May") are stripped before the grade;
// the modal readings ("may sign", "might waive", "could waive", "will face")
// are untouched. Every test is offline and deterministic.

// A month name is not a modal verb: a past result dated in May grades
// asserted, never planned.
func TestT109MonthNamesAreNotModals(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name    string
		content string
	}{
		{"month with day and year", "The Jaguars beat the Packers 24-21 at Harbor Field on May 5, 2026."},
		{"month with day, no year", "The Jaguars beat the Packers 24-21 at Harbor Field on May 5."},
		{"month alone after a preposition", "The Dolphins signed John Smith in May."},
		{"month with day after by", "The Dolphins signed John Smith by May 5."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := extract(t, e, article("t109-month", NFL, "Results", c.content))
			evs := statusByAction(t, f, "signed", "John Smith")
			if len(evs) == 0 {
				evs = statusByAction(t, f, "game_win", "")
			}
			assertStatus(t, evs, Asserted)
		})
	}
}

// The modal readings still grade planned: "may sign", "might waive", "could
// waive" and "will face" keep the ticket #22 contract.
func TestT109ModalsStillGradePlanned(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name    string
		title   string
		action  string
		person  string
		content string
	}{
		{"may sign", "Dolphins update", "signed", "John Smith", "The Dolphins may sign John Smith."},
		{"might waive", "Dolphins update", "waived", "John Smith", "The Dolphins might waive John Smith."},
		{"could waive", "Dolphins update", "waived", "John Smith", "The Dolphins could waive John Smith."},
		{"will face", "Jaguars update", "game_preview", "", "The Jaguars will face the Packers."},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := extract(t, e, article("t109-modal", NFL, c.title, c.content))
			assertStatus(t, statusByAction(t, f, c.action, c.person), Planned)
		})
	}
}

// A modal and a month date in the same clause: the month is stripped, the
// modal survives, and the clause still grades planned.
func TestT109ModalSurvivesMonthStrip(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, article("t109-mixed", NFL, "Dolphins update",
		"The Dolphins may sign John Smith on May 5."))
	assertStatus(t, statusByAction(t, f, "signed", "John Smith"), Planned)
}

// Two articles reporting the same May-dated result match: before the fix the
// month graded one side planned and the status conflict kept them separate
// (the issue's blocking consequence). Both sides now grade asserted and the
// pair is one story.
func TestT109MayDatedResultsMatch(t *testing.T) {
	e := newEngine(t)
	a := extract(t, e, article("t109-a", NFL, "Jaguars beat the Packers",
		"The Jaguars beat the Packers 24-21 at Harbor Field on May 5, 2026."))
	b := extract(t, e, article("t109-b", NFL, "Jaguars top the Packers in May",
		"The Jaguars beat the Packers 24-21 at Harbor Field on May 5, 2026."))
	if len(a.Events) != 1 || len(b.Events) != 1 {
		t.Fatalf("events: a=%d b=%d, want 1 each", len(a.Events), len(b.Events))
	}
	m := e.Match(a, b)
	if m.Decision != SameStory && m.Decision != Duplicate {
		t.Fatalf("decision = %v, want same_story or duplicate: %+v", m.Decision, m)
	}
}
