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
		Rules:         []domain.Rule{{ID: "r1", Category: "c", Patterns: []string{"x"}}},
		Roles:         []string{"qb"},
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
