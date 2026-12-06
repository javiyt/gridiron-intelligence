package validation

import (
	"errors"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

func teamFixture() domain.Team {
	return domain.Team{
		ID:          "nfl.test_dolphins",
		Competition: domain.NFL,
		City:        "Testville",
		Nickname:    "Dolphins",
		Name:        "Testville Dolphins",
		Aliases:     []string{"Dolphins"},
		Season:      "2026",
	}
}

func configWithTeams(teams ...domain.Team) domain.Config {
	return domain.Config{
		Teams:         teams,
		Rules:         []domain.Rule{{ID: "signed", Category: "roster_transaction", Patterns: []string{"x"}}},
		Roles:         []string{"quarterback"},
		WindowHours:   48,
		TextThreshold: 0.45,
	}
}

func TestValidateConfigTeamFields(t *testing.T) {
	if err := ValidateConfig(configWithTeams(teamFixture())); err != nil {
		t.Fatal("valid team must pass:", err)
	}
	cases := []struct {
		name string
		mod  func(*domain.Team)
		want string // field prefix
	}{
		{"unqualified id", func(t *domain.Team) { t.ID = "test_dolphins" }, "teams[0].id"},
		{"wrong competition prefix", func(t *domain.Team) { t.ID = "cfl.test_dolphins" }, "teams[0].id"},
		{"empty city", func(t *domain.Team) { t.City = "  " }, "teams[0].city"},
		{"empty nickname", func(t *domain.Team) { t.Nickname = "" }, "teams[0].nickname"},
		{"name not city+nickname", func(t *domain.Team) { t.Name = "Other Dolphins" }, "teams[0].name"},
		{"missing season", func(t *domain.Team) { t.Season = "" }, "teams[0].season"},
		{"bad season", func(t *domain.Team) { t.Season = "202" }, "teams[0].season"},
		{"empty alias", func(t *domain.Team) { t.Aliases = []string{"Dolphins", ""} }, "teams[0].aliases[1]"},
		{"duplicate alias", func(t *domain.Team) { t.Aliases = []string{"Dolphins", "dolphins"} }, "teams[0].aliases[1]"},
		{"abbreviation equals alias", func(t *domain.Team) { t.Abbreviations = []string{"DOLPHINS"} }, "teams[0].abbreviations[0]"},
		{"historical empty name", func(t *domain.Team) { t.HistoricalNames = []domain.HistoricalName{{From: "2024", To: "2025"}} }, "teams[0].historical_names[0].name"},
		{"historical bad from", func(t *domain.Team) { t.HistoricalNames = []domain.HistoricalName{{Name: "X", From: "24", To: "2025"}} }, "teams[0].historical_names[0].from"},
		{"historical bad to", func(t *domain.Team) {
			t.HistoricalNames = []domain.HistoricalName{{Name: "X", From: "2024", To: "2025x"}}
		}, "teams[0].historical_names[0].to"},
		{"historical inverted window", func(t *domain.Team) {
			t.HistoricalNames = []domain.HistoricalName{{Name: "X", From: "2025", To: "2024"}}
		}, "teams[0].historical_names[0].to"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := teamFixture()
			c.mod(&f)
			err := ValidateConfig(configWithTeams(f))
			if err == nil {
				t.Fatal("expected error")
			}
			var ve *ValidationError
			if !errors.As(err, &ve) || !strings.HasPrefix(ve.Field, c.want) {
				t.Fatalf("got %+v, want field prefix %q", ve, c.want)
			}
		})
	}
	t.Run("open-ended historical window", func(t *testing.T) {
		f := teamFixture()
		f.HistoricalNames = []domain.HistoricalName{{Name: "Old Dolphins", From: "1960", To: "1994"}}
		if err := ValidateConfig(configWithTeams(f)); err != nil {
			t.Fatal(err)
		}
		f.HistoricalNames[0].To = ""
		if err := ValidateConfig(configWithTeams(f)); err != nil {
			t.Fatal("open-ended to must be valid:", err)
		}
	})
}

func TestValidateConfigTaxonomy(t *testing.T) {
	base := func() domain.Config { return configWithTeams(teamFixture()) }
	cases := []struct {
		name  string
		mod   func(*domain.Config)
		want  error
		field string
	}{
		{"unknown event id", func(c *domain.Config) { c.Rules[0].ID = "made_up_event" }, ErrUnknownTaxonomy, "rules[0].id"},
		{"wrong family", func(c *domain.Config) { c.Rules[0].Category = "injury" }, ErrIncompatibleTaxonomy, "rules[0].category"},
		{"incompatible kind", func(c *domain.Config) { c.Rules[0].Kind = "team_pair" }, ErrIncompatibleTaxonomy, "rules[0].kind"},
		{"cross_league on non-cross event", func(c *domain.Config) {
			c.Rules[0] = domain.Rule{ID: "released", Category: "roster_transaction", Patterns: []string{"x"}, CrossLeague: true}
		}, ErrIncompatibleTaxonomy, "rules[0].cross_league"},
		{"unknown role", func(c *domain.Config) { c.Roles = []string{"point guard"} }, ErrUnknownTaxonomy, "roles[0]"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cfg := base()
			c.mod(&cfg)
			err := ValidateConfig(cfg)
			ve := mustVE(t, err)
			if !errors.Is(err, c.want) || !strings.HasPrefix(ve.Field, c.field) {
				t.Fatalf("got %+v", ve)
			}
		})
	}
	t.Run("competition scope", func(t *testing.T) {
		cfg := base()
		cfg.Rules[0] = domain.Rule{ID: "placed_on_pup", Category: "injury_transaction", Patterns: []string{"x"}, Competitions: []domain.Competition{domain.NCAA}}
		err := ValidateConfig(cfg)
		ve := mustVE(t, err)
		if !errors.Is(err, ErrIncompatibleTaxonomy) || ve.Field != "rules[0].competitions[0]" {
			t.Fatalf("got %+v", ve)
		}
	})
	t.Run("scope allowed", func(t *testing.T) {
		cfg := base()
		cfg.Rules[0] = domain.Rule{ID: "placed_on_pup", Category: "injury_transaction", Patterns: []string{"x"}, Competitions: []domain.Competition{domain.NFL}}
		if err := ValidateConfig(cfg); err != nil {
			t.Fatal("NFL-scoped PUP rule must validate:", err)
		}
	})
}

func mustVE(t *testing.T, err error) *ValidationError {
	t.Helper()
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("expected *ValidationError, got %v", err)
	}
	return ve
}

func TestValidateEvent(t *testing.T) {
	base := func() domain.Event {
		return domain.Event{Competition: domain.NFL, ArticleCompetition: domain.NFL, Category: "roster_transaction", Action: "signed", Team: "nfl.a_lions", Status: domain.Asserted, Kind: "person", Person: &domain.Person{Name: "John Smith", Key: "johnsmith"}}
	}
	if err := ValidateEvent(base()); err != nil {
		t.Fatal("valid event must pass:", err)
	}
	cases := []struct {
		name  string
		mod   func(*domain.Event)
		want  error
		field string
	}{
		{"invalid competition", func(e *domain.Event) { e.Competition = "NHL" }, ErrInvalidCompetition, "competition"},
		{"unknown status", func(e *domain.Event) { e.Status = "confirmed" }, ErrUnknownTaxonomy, "status"},
		{"unknown action", func(e *domain.Event) { e.Action = "yelled" }, ErrUnknownTaxonomy, "action"},
		{"wrong family", func(e *domain.Event) { e.Category = "game" }, ErrIncompatibleTaxonomy, "category"},
		{"incompatible kind", func(e *domain.Event) { e.Kind = "team_pair" }, ErrIncompatibleTaxonomy, "kind"},
		{"missing required team", func(e *domain.Event) { e.Team = "" }, ErrInvalidConfig, "team"},
		{"missing required person", func(e *domain.Event) { e.Person = nil }, ErrInvalidConfig, "person"},
		{"invalid article competition", func(e *domain.Event) { e.ArticleCompetition = "NHL" }, ErrInvalidCompetition, "article_competition"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := base()
			c.mod(&e)
			err := ValidateEvent(e)
			ve := mustVE(t, err)
			if !errors.Is(err, c.want) || ve.Field != c.field {
				t.Fatalf("got %+v", ve)
			}
		})
	}
	t.Run("competition scope", func(t *testing.T) {
		e := base()
		e.Category = "injury_transaction"
		e.Action = "placed_on_pup"
		e.ArticleCompetition = domain.NCAA
		err := ValidateEvent(e)
		ve := mustVE(t, err)
		if !errors.Is(err, ErrIncompatibleTaxonomy) || ve.Field != "article_competition" {
			t.Fatalf("got %+v", ve)
		}
	})
	t.Run("cross league allowed", func(t *testing.T) {
		e := base()
		e.ArticleCompetition = domain.UFL
		if err := ValidateEvent(e); err != nil {
			t.Fatal("signed is a cross-league event:", err)
		}
		c := base()
		c.Action = "released"
		c.ArticleCompetition = domain.UFL
		if err := ValidateEvent(c); err == nil {
			t.Fatal("non-cross event with a different article competition must fail")
		}
	})
	t.Run("trade requires origin", func(t *testing.T) {
		e := base()
		e.Category = "trade"
		e.Action = "traded"
		if err := ValidateEvent(e); !errors.Is(err, ErrInvalidConfig) {
			t.Fatal("trade without origin must fail:", err)
		}
		e.Origin = "nfl.b_lions"
		if err := ValidateEvent(e); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("game requires opponent", func(t *testing.T) {
		e := base()
		e.Category = "game"
		e.Action = "game_win"
		e.Kind = "team_pair"
		e.Person = nil
		e.EventDate = "2026-11-20"
		if err := ValidateEvent(e); !errors.Is(err, ErrInvalidConfig) {
			t.Fatal("game without opponent must fail:", err)
		}
		e.Opponent = "nfl.b_lions"
		if err := ValidateEvent(e); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("game result requires event date (ticket #21)", func(t *testing.T) {
		e := base()
		e.Category = "game"
		e.Action = "game_win"
		e.Kind = "team_pair"
		e.Person = nil
		e.Opponent = "nfl.b_lions"
		if err := ValidateEvent(e); !errors.Is(err, ErrInvalidConfig) {
			t.Fatal("game result without event_date must fail:", err)
		}
		e.EventDate = "2026-11-20"
		if err := ValidateEvent(e); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("rule change requires rule identifier (ticket #21)", func(t *testing.T) {
		e := base()
		e.Category = "rule_change"
		e.Action = "rule_change"
		e.Kind = "league"
		e.Person = nil
		if err := ValidateEvent(e); !errors.Is(err, ErrInvalidConfig) {
			t.Fatal("rule change without rule_id must fail:", err)
		}
		e.RuleID = "no-huddle rule"
		if err := ValidateEvent(e); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("award requires award identifier (ticket #21)", func(t *testing.T) {
		e := base()
		e.Category = "award"
		e.Action = "award_won"
		e.Person = &domain.Person{Name: "John Smith", Key: "john smith"}
		if err := ValidateEvent(e); !errors.Is(err, ErrInvalidConfig) {
			t.Fatal("award event without award identifier must fail:", err)
		}
		e.Award = "AP MVP"
		if err := ValidateEvent(e); err != nil {
			t.Fatal(err)
		}
	})
}

func TestAmbiguousAliases(t *testing.T) {
	// "Lions" in two competitions: expected to disambiguate by article
	// competition, so it is NOT a conflict.
	// "Tigers" twice in NCAA: a same-competition conflict.
	teams := []domain.Team{
		{ID: "nfl.a_lions", Competition: domain.NFL, City: "A", Nickname: "Lions", Name: "A Lions", Season: "2026"},
		{ID: "cfl.b_lions", Competition: domain.CFL, City: "B", Nickname: "Lions", Name: "B Lions", Season: "2026"},
		{ID: "ncaa.x_tigers", Competition: domain.NCAA, City: "X", Nickname: "Tigers", Name: "X Tigers", Season: "2026", Aliases: []string{"Tigers"}},
		{ID: "ncaa.y_tigers", Competition: domain.NCAA, City: "Y", Nickname: "Tigers", Name: "Y Tigers", Season: "2026", Aliases: []string{"Tigers"}},
		{ID: "ufl.z_kings", Competition: domain.UFL, City: "Z", Nickname: "Kings", Name: "Z Kings", Season: "2026"},
	}
	conflicts := AmbiguousAliases(teams)
	if len(conflicts) != 1 {
		t.Fatalf("got %+v, want exactly one conflict", conflicts)
	}
	c := conflicts[0]
	if c.Alias != "tigers" || c.Competition != domain.NCAA || len(c.Teams) != 2 || c.Teams[0] != "ncaa.x_tigers" || c.Teams[1] != "ncaa.y_tigers" {
		t.Fatalf("got %+v", c)
	}
	// Determinism: repeated calls return identical results.
	for i := 0; i < 3; i++ {
		if got := AmbiguousAliases(teams); len(got) != len(conflicts) {
			t.Fatalf("unstable: %+v", got)
		}
	}
}
