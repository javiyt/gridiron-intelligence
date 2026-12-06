package gridironintelligence

import (
	"testing"
	"time"
)

// TestTicket21... pins the extended taxonomy and structured extraction
// behavior of ticket #21: identity fields per family (games, draft
// selections, awards, discipline, rule changes), CFL/UFL-specific
// transactions, and abstention when a required identity field is missing.
// Every test has a positive and a negative example; all are deterministic.

func datedArticle(id string, c Competition, title, content, eventDate string) Article {
	return Article{
		ID:          id,
		Competition: c,
		Title:       title,
		Content:     content,
		PublishedAt: time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC),
		EventDate:   eventDate,
	}
}

// findAction returns the events of f whose action equals a.
func findAction(f Features, a string) []Event {
	out := []Event{}
	for _, ev := range f.Events {
		if ev.Action == a {
			out = append(out, ev)
		}
	}
	return out
}

func TestTicket21GameIdentity(t *testing.T) {
	e := newEngine(t)

	t.Run("dated game win carries the game date", func(t *testing.T) {
		f := extract(t, e, datedArticle("g-win", NFL, "Dolphins beat Broncos", "The Miami Dolphins defeated the Denver Broncos.", "2026-11-20"))
		evs := findAction(f, "game_win")
		if len(evs) != 1 {
			t.Fatalf("want 1 game_win, got %+v", f.Events)
		}
		ev := evs[0]
		if ev.Team != "nfl.miami_dolphins" || ev.Opponent != "nfl.denver_broncos" {
			t.Fatalf("bad teams: %+v", ev)
		}
		if ev.EventDate != "2026-11-20" {
			t.Fatalf("game result must keep the verified game date, got %q", ev.EventDate)
		}
	})

	t.Run("dated game loss", func(t *testing.T) {
		f := extract(t, e, datedArticle("g-loss", NFL, "Broncos beat Dolphins", "The Miami Dolphins lost to the Denver Broncos.", "2026-11-20"))
		evs := findAction(f, "game_loss")
		if len(evs) != 1 {
			t.Fatalf("want 1 game_loss, got %+v", f.Events)
		}
		if evs[0].Team != "nfl.miami_dolphins" || evs[0].Opponent != "nfl.denver_broncos" {
			t.Fatalf("bad team pair on loss: %+v", evs[0])
		}
	})

	t.Run("season is captured as game identity", func(t *testing.T) {
		f := extract(t, e, datedArticle("g-season", NFL, "Dolphins beat Broncos", "2026 Miami Dolphins beat the Denver Broncos.", "2026-11-20"))
		evs := findAction(f, "game_win")
		if len(evs) != 1 {
			t.Fatalf("want 1 game_win, got %+v", f.Events)
		}
		if evs[0].Season != "2026" {
			t.Fatalf("want season 2026, got %q", evs[0].Season)
		}
	})

	t.Run("undated game result abstains", func(t *testing.T) {
		f := extract(t, e, datedArticle("g-undated", NFL, "Dolphins beat Jets", "The Miami Dolphins defeated the New York Jets.", ""))
		if len(f.Events) != 0 {
			t.Fatalf("game result without a game date must abstain, got %+v", f.Events)
		}
		if len(f.Warnings) == 0 {
			t.Fatal("abstained extraction must record a warning")
		}
	})

	t.Run("historical recap abstains", func(t *testing.T) {
		f := extract(t, e, datedArticle("g-history", NFL, "Dolphins beat Broncos last year", "The Dolphins had defeated the Broncos last year.", "2026-11-20"))
		if len(f.Events) != 0 {
			t.Fatalf("historical recap must clear the game date and abstain, got %+v", f.Events)
		}
	})

	t.Run("preview needs no date", func(t *testing.T) {
		f := extract(t, e, datedArticle("g-preview", NFL, "Dolphins host Broncos", "The Miami Dolphins host the Denver Broncos on Sunday.", ""))
		evs := findAction(f, "game_preview")
		if len(evs) != 1 {
			t.Fatalf("want 1 game_preview, got %+v", f.Events)
		}
		if evs[0].Team != "nfl.miami_dolphins" || evs[0].Opponent != "nfl.denver_broncos" {
			t.Fatalf("bad preview pair: %+v", evs[0])
		}
	})

	t.Run("prediction is distinct from a result", func(t *testing.T) {
		f := extract(t, e, datedArticle("g-predict", NFL, "Dolphins favored", "The Miami Dolphins are expected to beat the Denver Broncos.", ""))
		evs := findAction(f, "game_prediction")
		if len(evs) != 1 {
			t.Fatalf("want 1 game_prediction, got %+v", f.Events)
		}
		if evs[0].Status != Planned {
			t.Fatalf("prediction must be planned, got %s", evs[0].Status)
		}
		if len(findAction(f, "game_win")) != 0 {
			t.Fatalf("prediction must not become a result: %+v", f.Events)
		}
	})

	t.Run("preview past tense does not become a result", func(t *testing.T) {
		f := extract(t, e, datedArticle("g-past", NFL, "Dolphins played Broncos", "The Miami Dolphins played the Denver Broncos.", ""))
		if len(findAction(f, "game_win")) != 0 || len(findAction(f, "game_loss")) != 0 {
			t.Fatalf("neutral past tense must not be a result: %+v", f.Events)
		}
	})
}

func TestTicket21DraftIdentity(t *testing.T) {
	e := newEngine(t)

	t.Run("overall pick is captured", func(t *testing.T) {
		f := extract(t, e, article("d-pick", NFL, "Dolphins make a selection", "The Miami Dolphins selected John Smith with the 10th overall pick."))
		evs := findAction(f, "draft_selected")
		if len(evs) != 1 {
			t.Fatalf("want 1 draft_selected, got %+v", f.Events)
		}
		if evs[0].DraftPick != 10 {
			t.Fatalf("want pick 10, got %+v", evs[0])
		}
	})

	t.Run("round and draft year are captured", func(t *testing.T) {
		f := extract(t, e, article("d-round", NFL, "Dolphins make a selection", "The Miami Dolphins selected John Smith in the second round of the 2026 NFL draft."))
		evs := findAction(f, "draft_selected")
		if len(evs) != 1 {
			t.Fatalf("want 1 draft_selected (round capture wins over the bare pattern), got %+v", f.Events)
		}
		if evs[0].DraftRound != 2 || evs[0].DraftYear != "2026" {
			t.Fatalf("want round 2 year 2026, got %+v", evs[0])
		}
	})

	t.Run("ordinal round word normalizes to a number", func(t *testing.T) {
		f := extract(t, e, article("d-ord", NFL, "Dolphins make a selection", "The Miami Dolphins selected John Smith in the fourth round of the 2026 NFL draft."))
		evs := findAction(f, "draft_selected")
		if len(evs) != 1 || evs[0].DraftRound != 4 {
			t.Fatalf("want round 4, got %+v", f.Events)
		}
	})

	t.Run("cross-league draft from an NCAA article", func(t *testing.T) {
		f := extract(t, e, article("d-cross", NCAA, "Wolverines make a selection", "The Michigan Wolverines drafted John Smith in the first round of the 2026 NFL draft."))
		evs := findAction(f, "draft_selected")
		if len(evs) != 1 {
			t.Fatalf("want 1 draft_selected, got %+v", f.Events)
		}
		ev := evs[0]
		if ev.Team != "ncaa.michigan_wolverines" || !ev.CrossLeague {
			t.Fatalf("want cross-league Michigan selection, got %+v", ev)
		}
		if ev.DraftRound != 1 || ev.DraftYear != "2026" {
			t.Fatalf("want round 1 year 2026, got %+v", ev)
		}
	})

	t.Run("plain selection stays non-exact without identity", func(t *testing.T) {
		f := extract(t, e, article("d-plain", NFL, "Dolphins make a selection", "The Miami Dolphins drafted John Smith."))
		evs := findAction(f, "draft_selected")
		if len(evs) != 1 {
			t.Fatalf("want 1 bare draft_selected, got %+v", f.Events)
		}
		if evs[0].DraftRound != 0 || evs[0].DraftPick != 0 || evs[0].DraftYear != "" {
			t.Fatalf("bare selection must not fabricate identity, got %+v", evs[0])
		}
	})

	t.Run("declaration carries the draft year", func(t *testing.T) {
		f := extract(t, e, article("d-decl", NCAA, "Smith declares", "Running back John Smith declared for the 2026 NFL draft."))
		evs := findAction(f, "draft_declared")
		if len(evs) != 1 {
			t.Fatalf("want 1 draft_declared, got %+v", f.Events)
		}
		if evs[0].DraftYear != "2026" || evs[0].Competition != NFL {
			t.Fatalf("declaration targets the NFL draft with year 2026, got %+v", evs[0])
		}
	})

	t.Run("draft talk without a selection abstains", func(t *testing.T) {
		f := extract(t, e, article("d-neg", NFL, "Draft strategy", "The Dolphins plan their draft strategy for the 2026 NFL draft."))
		if len(findAction(f, "draft_selected")) != 0 {
			t.Fatalf("draft strategy talk must not become a selection: %+v", f.Events)
		}
	})
}

func TestTicket21AwardIdentity(t *testing.T) {
	e := newEngine(t)

	t.Run("award win carries the award identifier and season", func(t *testing.T) {
		f := extract(t, e, article("a-won", NFL, "League awards announced", "Running back John Smith won the 2026 AP MVP award."))
		evs := findAction(f, "award_won")
		if len(evs) != 1 {
			t.Fatalf("want 1 award_won, got %+v", f.Events)
		}
		if evs[0].Award != "AP MVP" || evs[0].Season != "2026" {
			t.Fatalf("want award AP MVP season 2026, got %+v", evs[0])
		}
		if evs[0].Person == nil || evs[0].Person.Name != "John Smith" {
			t.Fatalf("want person John Smith, got %+v", evs[0].Person)
		}
	})

	t.Run("team names a player for an award", func(t *testing.T) {
		f := extract(t, e, article("a-team", NFL, "Dolphins name Smith POTW", "The Miami Dolphins named John Smith the 2026 Player of the Week."))
		evs := findAction(f, "award_won")
		if len(evs) != 1 {
			t.Fatalf("want 1 award_won, got %+v", f.Events)
		}
		if evs[0].Award != "Player of the Week" || evs[0].Team != "nfl.miami_dolphins" {
			t.Fatalf("bad award event: %+v", evs[0])
		}
	})

	t.Run("nomination is distinct from a win", func(t *testing.T) {
		f := extract(t, e, article("a-nom", NCAA, "Awards watch", "Quarterback John Smith was nominated for the Heisman Trophy."))
		evs := findAction(f, "award_nomination")
		if len(evs) != 1 {
			t.Fatalf("want 1 award_nomination, got %+v", f.Events)
		}
		if evs[0].Award != "Heisman Trophy" {
			t.Fatalf("want Heisman Trophy, got %+v", evs[0])
		}
		if len(findAction(f, "award_won")) != 0 {
			t.Fatalf("nomination must not become a win: %+v", f.Events)
		}
	})

	t.Run("finalist list is a nomination", func(t *testing.T) {
		f := extract(t, e, article("a-final", NCAA, "Awards watch", "Wide receiver John Smith is among the finalists for the 2026 MVP award."))
		evs := findAction(f, "award_nomination")
		if len(evs) != 1 {
			t.Fatalf("want 1 award_nomination, got %+v", f.Events)
		}
		if evs[0].Award != "MVP" || evs[0].Season != "2026" {
			t.Fatalf("want MVP season 2026, got %+v", evs[0])
		}
	})

	t.Run("scholarship is not an award event", func(t *testing.T) {
		f := extract(t, e, article("a-neg", NCAA, "Smith scholarship", "John Smith won a scholarship to stay in school."))
		if len(findAction(f, "award_won")) != 0 || len(findAction(f, "award_nomination")) != 0 {
			t.Fatalf("scholarship must not become an award event: %+v", f.Events)
		}
	})

	t.Run("coin toss is not an award event", func(t *testing.T) {
		f := extract(t, e, article("a-neg2", NFL, "Dolphins coin toss", "The Dolphins won the coin toss before the game."))
		if len(findAction(f, "award_won")) != 0 {
			t.Fatalf("coin toss must not become an award event: %+v", f.Events)
		}
	})
}

func TestTicket21DisciplineSanction(t *testing.T) {
	e := newEngine(t)

	t.Run("suspension carries the sanction identifier", func(t *testing.T) {
		f := extract(t, e, article("s-sanction", NFL, "Discipline news", "The Miami Dolphins suspended John Smith for four games under the personal conduct policy."))
		evs := findAction(f, "suspended")
		if len(evs) != 1 {
			t.Fatalf("want exactly 1 suspended (sanctioned pattern wins over the bare one), got %+v", f.Events)
		}
		if evs[0].Sanction != "personal conduct policy" {
			t.Fatalf("want sanction 'personal conduct policy', got %+v", evs[0])
		}
		if evs[0].Person == nil || evs[0].Person.Name != "John Smith" {
			t.Fatalf("want person John Smith, got %+v", evs[0].Person)
		}
	})

	t.Run("passive suspension with a rule", func(t *testing.T) {
		f := extract(t, e, article("s-passive", NFL, "Dolphins discipline news", "John Smith was suspended for two games under the anti-collision rule."))
		evs := findAction(f, "suspended")
		if len(evs) != 1 {
			t.Fatalf("want 1 suspended, got %+v", f.Events)
		}
		if evs[0].Sanction != "anti-collision rule" {
			t.Fatalf("want sanction 'anti-collision rule', got %+v", evs[0])
		}
	})

	t.Run("bare suspension has no fabricated sanction", func(t *testing.T) {
		f := extract(t, e, article("s-bare", NFL, "Discipline news", "The Miami Dolphins suspended John Smith."))
		evs := findAction(f, "suspended")
		if len(evs) != 1 {
			t.Fatalf("want 1 bare suspended, got %+v", f.Events)
		}
		if evs[0].Sanction != "" {
			t.Fatalf("bare suspension must not fabricate a sanction, got %q", evs[0].Sanction)
		}
	})

	t.Run("suspended practice is not a suspension", func(t *testing.T) {
		f := extract(t, e, article("s-neg", NFL, "Dolphins cancel practice", "The Dolphins cancelled practice on Monday."))
		if len(findAction(f, "suspended")) != 0 {
			t.Fatalf("suspended practice must not become a player suspension: %+v", f.Events)
		}
	})
}

func TestTicket21RuleChange(t *testing.T) {
	e := newEngine(t)

	t.Run("approved named rule carries the rule identifier", func(t *testing.T) {
		f := extract(t, e, article("r-named", NFL, "League approves no-huddle rule", "League officials approved the no-huddle rule."))
		evs := findAction(f, "rule_change")
		if len(evs) != 1 {
			t.Fatalf("want 1 rule_change, got %+v", f.Events)
		}
		if evs[0].RuleID != "no-huddle rule" {
			t.Fatalf("want rule_id 'no-huddle rule', got %+v", evs[0])
		}
	})

	t.Run("numbered rule identifier", func(t *testing.T) {
		f := extract(t, e, article("r-numbered", NFL, "League adopts Rule 12.3.1", "Rule 12.3.1 was adopted by the league."))
		evs := findAction(f, "rule_change")
		if len(evs) != 1 {
			t.Fatalf("want 1 rule_change, got %+v", f.Events)
		}
		if evs[0].RuleID != "Rule 12.3.1" {
			t.Fatalf("want rule_id 'Rule 12.3.1', got %+v", evs[0])
		}
	})

	t.Run("multi-word rule with season", func(t *testing.T) {
		f := extract(t, e, article("r-multi", NFL, "League approves overtime rule", "The 2026 overtime rule was approved."))
		evs := findAction(f, "rule_change")
		if len(evs) != 1 {
			t.Fatalf("want 1 rule_change, got %+v", f.Events)
		}
		if evs[0].RuleID == "" || evs[0].RuleID == "rule" {
			t.Fatalf("multi-word rule identifier must be captured, got %+v", evs[0])
		}
	})

	t.Run("proposed rule is a rule change event", func(t *testing.T) {
		f := extract(t, e, article("r-prop", NFL, "League rule talk", "The league proposed a two-minute clock rule."))
		evs := findAction(f, "rule_change")
		if len(evs) != 1 {
			t.Fatalf("want 1 rule_change, got %+v", f.Events)
		}
		if evs[0].RuleID != "two-minute clock rule" {
			t.Fatalf("want rule_id 'two-minute clock rule', got %+v", evs[0])
		}
	})

	t.Run("rule change without an identifier abstains", func(t *testing.T) {
		f := extract(t, e, article("r-neg", NFL, "League approves rule change", "The league approved a rule change."))
		if len(findAction(f, "rule_change")) != 0 {
			t.Fatalf("rule change without a rule identifier must abstain: %+v", f.Events)
		}
	})

	t.Run("rule discussion is not a rule change", func(t *testing.T) {
		f := extract(t, e, article("r-neg2", NFL, "League discusses helmet rule", "Officials discussed the helmet rule on Friday."))
		if len(findAction(f, "rule_change")) != 0 {
			t.Fatalf("discussion must not become a rule change: %+v", f.Events)
		}
	})
}

func TestTicket21CFLUFLTransactions(t *testing.T) {
	e := newEngine(t)

	t.Run("CFL suspended list addition", func(t *testing.T) {
		f := extract(t, e, article("c-cfl", CFL, "Redblacks add Smith to suspended list", "The Ottawa Redblacks added John Smith to the suspended list."))
		evs := findAction(f, "suspended_list_added")
		if len(evs) != 1 {
			t.Fatalf("want 1 suspended_list_added, got %+v", f.Events)
		}
		if evs[0].Team != "cfl.ottawa_redblacks" || evs[0].Competition != CFL {
			t.Fatalf("want CFL Ottawa event, got %+v", evs[0])
		}
	})

	t.Run("CFL transaction does not fire in an NFL article", func(t *testing.T) {
		f := extract(t, e, article("c-nfl", NFL, "Redblacks add Smith to suspended list", "The Ottawa Redblacks added John Smith to the suspended list."))
		if len(findAction(f, "suspended_list_added")) != 0 {
			t.Fatalf("CFL-scoped transaction must not fire in an NFL article: %+v", f.Events)
		}
	})

	t.Run("UFL team option exercised", func(t *testing.T) {
		f := extract(t, e, article("u-ex", UFL, "Renegades exercise team option", "The Dallas Renegades exercised their team option for John Smith."))
		evs := findAction(f, "team_option_exercised")
		if len(evs) != 1 {
			t.Fatalf("want 1 team_option_exercised, got %+v", f.Events)
		}
		if evs[0].Team != "ufl.dallas_renegades" || evs[0].Competition != UFL {
			t.Fatalf("want UFL Dallas event, got %+v", evs[0])
		}
	})

	t.Run("UFL team option report is planned", func(t *testing.T) {
		f := extract(t, e, article("u-exp", UFL, "Renegades expected to exercise option", "The Dallas Renegades are expected to exercise their team option for John Smith."))
		evs := findAction(f, "team_option_exercised")
		if len(evs) != 1 {
			t.Fatalf("want 1 team_option_exercised, got %+v", f.Events)
		}
		if evs[0].Status != Planned {
			t.Fatalf("reported option must be planned, got %s", evs[0].Status)
		}
	})

	t.Run("UFL transaction does not fire in an NFL article", func(t *testing.T) {
		f := extract(t, e, article("u-nfl", NFL, "Renegades exercise team option", "The Dallas Renegades exercised their team option for John Smith."))
		if len(findAction(f, "team_option_exercised")) != 0 {
			t.Fatalf("UFL-scoped transaction must not fire in an NFL article: %+v", f.Events)
		}
	})
}

func TestTicket21EventKeyIdentity(t *testing.T) {
	// Identity fields are part of the event key: the same actors with
	// different identity must not deduplicate into one event.
	gameA := Event{Competition: NFL, Action: "game_win", Team: "nfl.miami_dolphins", Opponent: "nfl.denver_broncos", Status: Asserted, EventDate: "2026-11-20", Kind: "team_pair"}
	gameB := gameA
	gameB.EventDate = "2026-11-27"
	if EventKey(gameA) == EventKey(gameB) {
		t.Fatal("games on different dates must have different keys")
	}

	draftBare := Event{Competition: NFL, Action: "draft_selected", Team: "nfl.miami_dolphins", Status: Asserted, Kind: "person", Person: &Person{Name: "John Smith", Key: "john smith"}}
	draftFull := draftBare
	draftFull.DraftYear = "2026"
	draftFull.DraftRound = 2
	draftFull.DraftPick = 10
	if EventKey(draftBare) == EventKey(draftFull) {
		t.Fatal("draft selection with and without round/pick identity must have different keys")
	}

	suspBare := Event{Competition: NFL, Action: "suspended", Team: "nfl.miami_dolphins", Status: Asserted, Kind: "person", Person: &Person{Name: "John Smith", Key: "john smith"}}
	suspFull := suspBare
	suspFull.Sanction = "personal conduct policy"
	if EventKey(suspBare) == EventKey(suspFull) {
		t.Fatal("suspension with and without sanction must have different keys")
	}

	aw1 := Event{Competition: NCAA, Action: "award_nomination", Status: Asserted, Kind: "person", Person: &Person{Name: "John Smith", Key: "john smith"}, Award: "Heisman Trophy"}
	aw2 := aw1
	aw2.Award = "MVP"
	if EventKey(aw1) == EventKey(aw2) {
		t.Fatal("nominations for different awards must have different keys")
	}

	rc := Event{Competition: NFL, Action: "rule_change", Status: Asserted, Kind: "league", RuleID: "no-huddle rule"}
	rc2 := rc
	rc2.RuleID = "two-minute clock rule"
	if EventKey(rc) == EventKey(rc2) {
		t.Fatal("different rule identifiers must have different keys")
	}
}
