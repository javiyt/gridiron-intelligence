package gridironintelligence

import (
	"testing"
)

// Ticket #7: the shipped team catalogue is complete and validated for the
// documented 2026 season (internal/catalog/PROVENANCE.md).

func TestCatalogProvenance(t *testing.T) {
	p, err := CatalogProvenance()
	if err != nil {
		t.Fatal(err)
	}
	if p.VerifiedOn == "" {
		t.Fatal("verified_on is required")
	}
	for _, c := range []Competition{NFL, CFL, UFL, NCAA} {
		if p.Seasons[c] != "2026" {
			t.Fatalf("season for %s must be documented as 2026, got %q", c, p.Seasons[c])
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
	// Every catalogue entry must carry the documented season for its
	// competition, so validity metadata and provenance stay in sync.
	for _, tm := range DefaultConfig().Teams {
		if tm.Season != p.Seasons[tm.Competition] {
			t.Fatalf("%s: season %q does not match provenance %q", tm.ID, tm.Season, p.Seasons[tm.Competition])
		}
	}
}

func TestCatalogCompleteness(t *testing.T) {
	teams := DefaultConfig().Teams
	count := map[Competition]int{}
	ids := map[string]bool{}
	for _, tm := range teams {
		count[tm.Competition]++
		if ids[tm.ID] {
			t.Fatalf("duplicate id %s", tm.ID)
		}
		ids[tm.ID] = true
		if tm.City == "" || tm.Nickname == "" {
			t.Fatalf("%s: city and nickname are required", tm.ID)
		}
	}
	if count[NFL] != 32 {
		t.Fatalf("NFL must have 32 teams for 2026, got %d", count[NFL])
	}
	if count[CFL] != 9 {
		t.Fatalf("CFL must have 9 teams for 2026, got %d", count[CFL])
	}
	if count[UFL] != 8 {
		t.Fatalf("UFL must have 8 teams for 2026, got %d", count[UFL])
	}
	if err := ValidateConfig(DefaultConfig()); err != nil {
		t.Fatal("shipped catalogue must validate:", err)
	}
}

func TestCatalogAmbiguousAliases(t *testing.T) {
	// The shipped catalogue has exactly three same-competition alias
	// collisions: "Los Angeles" and "New York" in the NFL (two franchises
	// each) and "Tigers" in the NCAA seed (four programs). They resolve to
	// nothing by design; everything else is disambiguated by the article's
	// declared competition.
	conflicts := AmbiguousAliases(DefaultConfig().Teams)
	want := []AliasConflict{
		{Alias: "los angeles", Competition: NFL, Teams: []string{"nfl.los_angeles_chargers", "nfl.los_angeles_rams"}},
		{Alias: "new york", Competition: NFL, Teams: []string{"nfl.new_york_giants", "nfl.new_york_jets"}},
		{Alias: "tigers", Competition: NCAA, Teams: []string{"ncaa.lsu_tigers", "ncaa.auburn_tigers", "ncaa.clemson_tigers", "ncaa.missouri_tigers"}},
	}
	if len(conflicts) != len(want) {
		t.Fatalf("got %+v, want %+v", conflicts, want)
	}
	for i := range want {
		if conflicts[i].Alias != want[i].Alias || conflicts[i].Competition != want[i].Competition || len(conflicts[i].Teams) != len(want[i].Teams) {
			t.Fatalf("got %+v, want %+v", conflicts[i], want[i])
		}
		for j := range want[i].Teams {
			if conflicts[i].Teams[j] != want[i].Teams[j] {
				t.Fatalf("got %+v, want %+v", conflicts[i], want[i])
			}
		}
	}
}

func TestAmbiguousAliasResolution(t *testing.T) {
	e := newEngine(t)
	// Cross-competition "Lions": the declared competition disambiguates.
	nfl := extract(t, e, article("1", NFL, "Lions sign John Smith", ""))
	if len(nfl.Teams) != 1 || nfl.Teams[0] != "nfl.detroit_lions" {
		t.Fatalf("NFL Lions: %v", nfl.Teams)
	}
	cfl := extract(t, e, article("2", CFL, "Lions sign John Smith", ""))
	if len(cfl.Teams) != 1 || cfl.Teams[0] != "cfl.bc_lions" {
		t.Fatalf("CFL Lions: %v", cfl.Teams)
	}
	// Same-competition ambiguity: "Tigers" in NCAA resolves to nothing
	// rather than guessing between four programs.
	amb := extract(t, e, article("3", NCAA, "Tigers sign John Smith", ""))
	if len(amb.Events) != 0 || len(amb.Teams) != 0 {
		t.Fatalf("ambiguous NCAA Tigers must resolve to nothing: events=%d teams=%v", len(amb.Events), amb.Teams)
	}
}
