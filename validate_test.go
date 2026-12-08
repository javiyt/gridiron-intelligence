package gridironintelligence

import (
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

func mustValidationError(t *testing.T, err error) *ValidationError {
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
func TestValidateArticle(t *testing.T) {
	if err := ValidateArticle(article("a", NFL, "Dolphins sign John Smith", "")); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC)
	cases := []struct {
		name string
		a    Article
		want error
	}{
		{"invalid competition", Article{ID: "a", Competition: "NHL", Title: "x", PublishedAt: now}, ErrInvalidCompetition},
		{"empty competition", Article{ID: "a", Title: "x", PublishedAt: now}, ErrInvalidCompetition},
		{"zero published_at", Article{ID: "a", Competition: NFL, Title: "x"}, ErrMissingPublishedAt},
		{"missing text", Article{ID: "a", Competition: NFL, PublishedAt: now}, ErrMissingText},
		{"whitespace-only text", Article{ID: "a", Competition: NFL, Title: "  \t", Description: "\n", Content: " ", PublishedAt: now}, ErrMissingText},
		{"bad event date format", Article{ID: "a", Competition: NFL, Title: "x", PublishedAt: now, EventDate: "2026-12-01T00:00:00Z"}, ErrInvalidEventDate},
		{"impossible event date", Article{ID: "a", Competition: NFL, Title: "x", PublishedAt: now, EventDate: "2026-02-30"}, ErrInvalidEventDate},
		{"invalid timezone", Article{ID: "a", Competition: NFL, Title: "x", PublishedAt: now, Timezone: "Not/AZone"}, ErrInvalidTimezone},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidateArticle(c.a)
			if err == nil {
				t.Fatal("expected error")
			}
			if !errors.Is(err, c.want) {
				t.Fatalf("got %v, want errors.Is %v", err, c.want)
			}
			if ve := mustValidationError(t, err); ve.Field == "" {
				t.Fatal("expected field in error")
			}
		})
	}
}
func TestValidateArticles(t *testing.T) {
	a := article("a", NFL, "Dolphins sign John Smith", "")
	b := a
	b.ID = ""
	if err := ValidateArticles([]Article{a, b}); err != nil {
		t.Fatalf("empty ids must be allowed: %v", err)
	}
	b.ID = "a"
	err := ValidateArticles([]Article{a, b})
	ve := mustValidationError(t, err)
	if !errors.Is(err, ErrDuplicateID) || !strings.HasPrefix(ve.Field, "articles[1].id") {
		t.Fatalf("got %+v", ve)
	}
	b.ID = "b"
	b.Competition = "NHL"
	if err := ValidateArticles([]Article{a, b}); !errors.Is(err, ErrInvalidCompetition) {
		t.Fatalf("member errors must propagate: %v", err)
	}
}
func TestValidateConfig(t *testing.T) {
	base := func() Config { return DefaultConfig() }
	if err := ValidateConfig(base()); err != nil {
		t.Fatal("default config must validate:", err)
	}
	t.Run("bounds", func(t *testing.T) {
		for _, mod := range []func(*Config){
			func(c *Config) { c.WindowHours = 0 },
			func(c *Config) { c.WindowHours = -1 },
			func(c *Config) { c.TextThreshold = 0 },
			func(c *Config) { c.TextThreshold = 1.5 },
			func(c *Config) { c.TextThreshold = math.NaN() },
		} {
			c := base()
			mod(&c)
			err := ValidateConfig(c)
			ve := mustValidationError(t, err)
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("got %+v", ve)
			}
		}
	})
	t.Run("required collections", func(t *testing.T) {
		for _, mod := range []func(*Config){
			func(c *Config) { c.Teams = nil },
			func(c *Config) { c.Rules = nil },
			func(c *Config) { c.Roles = nil },
		} {
			c := base()
			mod(&c)
			if err := ValidateConfig(c); !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("got %v", err)
			}
		}
	})
	t.Run("teams", func(t *testing.T) {
		cases := []struct {
			name string
			mod  func(*Config)
			want error
		}{
			{"empty id", func(c *Config) { c.Teams[0].ID = "  " }, ErrInvalidConfig},
			{"duplicate id", func(c *Config) { c.Teams[1].ID = c.Teams[0].ID }, ErrInvalidConfig},
			{"empty name", func(c *Config) { c.Teams[0].Name = "\t" }, ErrInvalidConfig},
			{"invalid competition", func(c *Config) { c.Teams[0].Competition = "NHL" }, ErrInvalidCompetition},
			// FBS/FCS are NCAA-only subdivisions: a professional team carrying
			// one must be rejected (ticket #54).
			{"FBS division on pro team", func(c *Config) { c.Teams[0].Division = "FBS" }, ErrInvalidConfig},
			{"FCS division on pro team", func(c *Config) { c.Teams[0].Division = "FCS" }, ErrInvalidConfig},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				cfg := base()
				c.mod(&cfg)
				err := ValidateConfig(cfg)
				ve := mustValidationError(t, err)
				if !errors.Is(err, c.want) || !strings.HasPrefix(ve.Field, "teams[") {
					t.Fatalf("got %+v", ve)
				}
			})
		}
	})
	t.Run("rules", func(t *testing.T) {
		cases := []struct {
			name string
			mod  func(*Config)
			want error
		}{
			{"empty id", func(c *Config) { c.Rules[0].ID = "" }, ErrInvalidConfig},
			{"duplicate id", func(c *Config) { c.Rules[1].ID = c.Rules[0].ID }, ErrInvalidConfig},
			{"empty category", func(c *Config) { c.Rules[0].Category = " " }, ErrInvalidConfig},
			{"no patterns", func(c *Config) { c.Rules[0].Patterns = nil }, ErrInvalidConfig},
			{"empty pattern", func(c *Config) { c.Rules[0].Patterns = []string{"  "} }, ErrInvalidConfig},
			{"invalid kind", func(c *Config) { c.Rules[0].Kind = "player" }, ErrInvalidConfig},
			{"invalid competition", func(c *Config) { c.Rules[0].Competitions = []Competition{"XFL"} }, ErrInvalidCompetition},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				cfg := base()
				c.mod(&cfg)
				err := ValidateConfig(cfg)
				ve := mustValidationError(t, err)
				if !errors.Is(err, c.want) || !strings.HasPrefix(ve.Field, "rules[") {
					t.Fatalf("got %+v", ve)
				}
			})
		}
	})
	t.Run("roles", func(t *testing.T) {
		c := base()
		c.Roles[0] = ""
		err := ValidateConfig(c)
		ve := mustValidationError(t, err)
		if !errors.Is(err, ErrInvalidConfig) || !strings.HasPrefix(ve.Field, "roles[") {
			t.Fatalf("got %+v", ve)
		}
	})
}
func TestEventTaxonomyContract(t *testing.T) {
	tax := EventTaxonomy()
	if tax.Version == "" || len(tax.Families) == 0 || len(tax.Events) == 0 || len(tax.Roles) == 0 || len(tax.Statuses) != 7 {
		t.Fatalf("bad taxonomy snapshot: %+v", tax)
	}
	// The default config references only canonical events, families, roles
	// and competitions, so it validates against the taxonomy.
	if err := ValidateConfig(DefaultConfig()); err != nil {
		t.Fatal("default config must validate against the taxonomy:", err)
	}
	c := DefaultConfig()
	c.Rules[0].ID = "made_up_event"
	if err := ValidateConfig(c); !errors.Is(err, ErrUnknownTaxonomy) {
		t.Fatal("unknown rule event id must be rejected:", err)
	}
	c = DefaultConfig()
	c.Rules[0].Category = "game"
	if err := ValidateConfig(c); !errors.Is(err, ErrIncompatibleTaxonomy) {
		t.Fatal("wrong rule family must be rejected:", err)
	}
	c = DefaultConfig()
	c.Roles = append(c.Roles, "point guard")
	if err := ValidateConfig(c); !errors.Is(err, ErrUnknownTaxonomy) {
		t.Fatal("unknown role must be rejected:", err)
	}
	// The public taxonomy snapshot must stay in sync with config checks:
	// every default rule id is a canonical event id of its category family.
	byID := map[string]TaxonomyEvent{}
	for _, e := range EventTaxonomy().Events {
		byID[e.ID] = e
	}
	for _, r := range DefaultConfig().Rules {
		ev, ok := byID[r.ID]
		if !ok {
			t.Fatal("shipped rule references unknown canonical event:", r.ID)
		}
		if ev.Family != r.Category {
			t.Fatal("shipped rule category does not match canonical family:", r.ID)
		}
	}
}
func TestValidateEventPublic(t *testing.T) {
	valid := Event{Competition: NFL, ArticleCompetition: NFL, Category: "roster_transaction", Action: "signed", Team: "nfl.miami_dolphins", Status: Asserted, Kind: "person", Person: &Person{Name: "John Smith", Key: "johnsmith"}}
	if err := ValidateEvent(valid); err != nil {
		t.Fatal("valid event must pass:", err)
	}
	bad := valid
	bad.Action = "yelled"
	if err := ValidateEvent(bad); !errors.Is(err, ErrUnknownTaxonomy) {
		t.Fatal("unknown action must be rejected:", err)
	}
	bad = valid
	bad.Status = "confirmed"
	if err := ValidateEvent(bad); !errors.Is(err, ErrUnknownTaxonomy) {
		t.Fatal("non-canonical status must be rejected:", err)
	}
	bad = valid
	bad.Team = ""
	if err := ValidateEvent(bad); !errors.Is(err, ErrInvalidConfig) {
		t.Fatal("missing required team must be rejected:", err)
	}
}
func TestNewRejectsInvalidConfig(t *testing.T) {
	c := DefaultConfig()
	c.Roles[0] = ""
	if _, err := New(c); !errors.Is(err, ErrInvalidConfig) {
		t.Fatal("expected ErrInvalidConfig:", err)
	}
	c = DefaultConfig()
	c.Rules[0].Patterns = []string{"("}
	if _, err := New(c); !errors.Is(err, ErrInvalidConfig) {
		t.Fatal("expected ErrInvalidConfig for invalid RE2:", err)
	}
}
func TestExtractRejectsInvalidArticle(t *testing.T) {
	e := newEngine(t)
	a := article("a", NFL, "Dolphins sign John Smith", "")
	a.EventDate = "2026-13-01"
	if _, err := e.Extract(a); !errors.Is(err, ErrInvalidEventDate) {
		t.Fatal("expected ErrInvalidEventDate:", err)
	}
	a.EventDate = ""
	a.Competition = "NHL"
	if _, err := e.Extract(a); !errors.Is(err, ErrInvalidCompetition) {
		t.Fatal("expected ErrInvalidCompetition:", err)
	}
	a.Competition = NFL
	a.PublishedAt = time.Time{}
	if _, err := e.Extract(a); !errors.Is(err, ErrMissingPublishedAt) {
		t.Fatal("expected ErrMissingPublishedAt:", err)
	}
}
func TestValidationErrorMessage(t *testing.T) {
	if got := (&ValidationError{Message: "whole document"}).Error(); got != "validation: whole document" {
		t.Fatal(got)
	}
	if got := (&ValidationError{Field: "teams[0].id", Message: "is required"}).Error(); got != "validation: teams[0].id: is required" {
		t.Fatal(got)
	}
}
