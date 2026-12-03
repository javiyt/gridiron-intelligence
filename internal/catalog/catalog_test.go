package catalog

import (
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

// TestDefaultConfig loads teams.json with conference and division fields
func TestDefaultConfig(t *testing.T) {
	c := DefaultConfig()
	if len(c.Teams) == 0 {
		t.Fatal("teams.json must contain team entries")
	}
	for _, team := range c.Teams {
		if team.City == "" || team.Nickname == "" {
			t.Fatalf("%s: city and nickname are required", team.ID)
		}
	}
}

// TestConferenceField verifies all teams have conference data
func TestConferenceField(t *testing.T) {
	c := DefaultConfig()
	for _, team := range c.Teams {
		if team.Conference == "" {
			t.Errorf("%s: conference is required", team.ID)
		}
	}
}

// TestDivisionField verifies all teams have division data
func TestDivisionField(t *testing.T) {
	c := DefaultConfig()
	for _, team := range c.Teams {
		if team.Division == "" {
			t.Errorf("%s: division is required", team.ID)
		}
	}
}

// TestProvenance verifies provenance records documented season
func TestProvenanceStructure(t *testing.T) {
	p, err := Provenance()
	if err != nil {
		t.Fatal(err)
	}
	if p.VerifiedOn == "" {
		t.Fatal("verified_on is required")
	}
	for _, c := range []domain.Competition{domain.NFL, domain.NCAA, domain.CFL, domain.UFL} {
		if p.Seasons[c] == "" {
			t.Errorf("season for %s is required", c)
		}
	}
	if len(p.Sources) == 0 {
		t.Fatal("at least one provenance source is required")
	}
}

// TestNFLTeams verifies NFL coverage
func TestNFLTeams(t *testing.T) {
	c := DefaultConfig()
	nflTeams := 0
	for _, team := range c.Teams {
		if team.Competition == domain.NFL {
			nflTeams++
		}
	}
	if nflTeams != 32 {
		t.Fatalf("NFL must have 32 teams, got %d", nflTeams)
	}
}

// TestCFLTeams verifies CFL coverage
func TestCFLTeams(t *testing.T) {
	c := DefaultConfig()
	cflTeams := 0
	for _, team := range c.Teams {
		if team.Competition == domain.CFL {
			cflTeams++
		}
	}
	if cflTeams != 9 {
		t.Fatalf("CFL must have 9 teams, got %d", cflTeams)
	}
}

// TestUFTeams verifies UFL coverage
func TestUFLTeams(t *testing.T) {
	c := DefaultConfig()
	uflTeams := 0
	for _, team := range c.Teams {
		if team.Competition == domain.UFL {
			uflTeams++
		}
	}
	if uflTeams != 8 {
		t.Fatalf("UFL must have 8 teams, got %d", uflTeams)
	}
}

// TestNCAAConferences verifies NCAA teams have conference data
func TestNCAAConferences(t *testing.T) {
	c := DefaultConfig()
	conferences := map[string]int{}
	for _, team := range c.Teams {
		if team.Competition == domain.NCAA {
			conferences[team.Conference]++
		}
	}
	// Verify NCAA teams are distributed across major conferences
	if len(conferences) == 0 {
		t.Fatal("NCAA teams must have conference affiliations")
	}
	for conf, count := range conferences {
		t.Logf("  %s: %d teams", conf, count)
	}
}
