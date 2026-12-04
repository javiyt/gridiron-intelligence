package catalog

import (
	"reflect"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/cataloggen"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/taxonomy"
)

// TestDefaultConfig verifies the merged catalogue loads with the expected
// per-league coverage: NFL 32, CFL 9, UFL 8 and NCAA 265 (138 FBS + 127
// FCS) for the documented 2026 season.
func TestDefaultConfig(t *testing.T) {
	c, err := DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	count := map[domain.Competition]int{}
	division := map[string]int{}
	for _, team := range c.Teams {
		count[team.Competition]++
		if team.Competition == domain.NCAA {
			division[team.Division]++
		}
		if team.City == "" || team.Nickname == "" {
			t.Fatalf("%s: city and nickname are required", team.ID)
		}
	}
	if count[domain.NFL] != 32 {
		t.Fatalf("NFL must have 32 teams, got %d", count[domain.NFL])
	}
	if count[domain.CFL] != 9 {
		t.Fatalf("CFL must have 9 teams, got %d", count[domain.CFL])
	}
	if count[domain.UFL] != 8 {
		t.Fatalf("UFL must have 8 teams, got %d", count[domain.UFL])
	}
	if count[domain.NCAA] != 265 {
		t.Fatalf("NCAA must have 265 teams, got %d", count[domain.NCAA])
	}
	if division["FBS"] != 138 || division["FCS"] != 127 {
		t.Fatalf("NCAA subdivision counts wrong: FBS=%d FCS=%d", division["FBS"], division["FCS"])
	}
}

// TestNCAAStructure verifies the NCAA team convention: school is the
// program name, division is the subdivision, conference is the primary
// conference, season matches provenance and the name composes school and
// nickname.
// TestDefaultConfigRoles verifies the default role dictionary (ticket #11):
// every entry resolves to a canonical taxonomy role and the dictionary spans
// positions, coaching, front office, roster designations and
// competition-specific terminology.
func TestDefaultConfigRoles(t *testing.T) {
	c, err := DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range c.Roles {
		if _, ok := taxonomy.LookupRole(r); !ok {
			t.Fatalf("role %q does not resolve to a canonical taxonomy role", r)
		}
	}
	for i, a := range c.Roles {
		for _, b := range c.Roles[i+1:] {
			if a == b {
				t.Fatalf("duplicate role entry %q", a)
			}
		}
	}
	// The ticket-required categories must each be represented by the default
	// dictionary.
	for _, form := range []string{"QB", "running back", "HC", "special teams coordinator", "GM", "owner", "practice squad", "designated player"} {
		if _, ok := taxonomy.LookupRole(form); !ok {
			t.Fatal("default dictionary must resolve", form)
		}
	}
}

func TestNCAAStructure(t *testing.T) {
	c, err := DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	p, err := Provenance()
	if err != nil {
		t.Fatal(err)
	}
	conferences := map[string]int{}
	for _, team := range c.Teams {
		if team.Competition != domain.NCAA {
			continue
		}
		if team.School == "" {
			t.Errorf("%s: school is required for NCAA teams", team.ID)
		}
		if team.Division != "FBS" && team.Division != "FCS" {
			t.Errorf("%s: division must be FBS or FCS, got %q", team.ID, team.Division)
		}
		if team.Conference == "" {
			t.Errorf("%s: conference is required for NCAA teams", team.ID)
		}
		if team.Season != p.Seasons[domain.NCAA] {
			t.Errorf("%s: season %q does not match provenance %q", team.ID, team.Season, p.Seasons[domain.NCAA])
		}
		if want := team.School + " " + team.Nickname; team.Name != want {
			t.Errorf("%s: name %q must be %q", team.ID, team.Name, want)
		}
		conferences[team.Division+"/"+team.Conference]++
	}
	if len(conferences) < 20 {
		t.Fatalf("expected at least 20 distinct conference/subdivision groups, got %d", len(conferences))
	}
}

// TestProStructure verifies professional teams carry no school and no
// FBS/FCS subdivision (those are NCAA-only concepts).
func TestProStructure(t *testing.T) {
	c, err := DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, team := range c.Teams {
		if team.Competition == domain.NCAA {
			continue
		}
		if team.School != "" {
			t.Errorf("%s: school must be empty for %s teams", team.ID, team.Competition)
		}
		if team.Division != "" {
			t.Errorf("%s: division must be empty for %s teams (got %q)", team.ID, team.Competition, team.Division)
		}
		if want := team.City + " " + team.Nickname; team.Name != want {
			t.Errorf("%s: name %q must be %q", team.ID, team.Name, want)
		}
	}
}

// TestProvenanceStructure verifies the provenance record: documented
// season, verified date and at least five URL-cited sources.
func TestProvenanceStructure(t *testing.T) {
	p, err := Provenance()
	if err != nil {
		t.Fatal(err)
	}
	if p.VerifiedOn == "" {
		t.Fatal("verified_on is required")
	}
	for _, comp := range []domain.Competition{domain.NFL, domain.NCAA, domain.CFL, domain.UFL} {
		if p.Seasons[comp] == "" {
			t.Errorf("season for %s is required", comp)
		}
	}
	urled := 0
	for _, s := range p.Sources {
		if s.URL != "" {
			urled++
		}
		if s.Name == "" || s.UsedFor == "" {
			t.Fatal("every source needs a name and usage note")
		}
	}
	if urled < 5 {
		t.Fatalf("expected at least 5 URL-cited sources, got %d", urled)
	}
}

// TestGeneratorDeterminism re-runs the catalogue generator against the
// embedded standings snapshots and asserts the tool output is
// byte-identical across runs and matches the embedded team files exactly:
// the committed catalogue must be the reproducible output of the tool.
func TestGeneratorDeterminism(t *testing.T) {
	fbsHTML, err := snapshots.ReadFile("snapshots/fbs.html")
	if err != nil {
		t.Fatalf("embedded FBS snapshot: %v", err)
	}
	fcsHTML, err := snapshots.ReadFile("snapshots/fcs.html")
	if err != nil {
		t.Fatalf("embedded FCS snapshot: %v", err)
	}
	fbsBlocks, err := cataloggen.ParseStandingsHTML(string(fbsHTML))
	if err != nil {
		t.Fatalf("parse FBS snapshot: %v", err)
	}
	fcsBlocks, err := cataloggen.ParseStandingsHTML(string(fcsHTML))
	if err != nil {
		t.Fatalf("parse FCS snapshot: %v", err)
	}
	first, err := cataloggen.Generate(fbsBlocks, fcsBlocks)
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	second, err := cataloggen.Generate(fbsBlocks, fcsBlocks)
	if err != nil {
		t.Fatalf("generate (second run): %v", err)
	}
	for name, b := range first {
		if !reflect.DeepEqual(b, second[name]) {
			t.Fatalf("generator output for %s is not deterministic", name)
		}
		embedded, err := data.ReadFile(name)
		if err != nil {
			t.Fatalf("embedded %s: %v", name, err)
		}
		if !reflect.DeepEqual(b, embedded) {
			t.Fatalf("embedded %s does not match generator output (regenerate with cmd/gencatalog)", name)
		}
	}
}
