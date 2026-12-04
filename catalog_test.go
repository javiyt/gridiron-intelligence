package gridironintelligence

import (
	"reflect"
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
		if tm.Competition == NCAA {
			if tm.School == "" {
				t.Fatalf("%s: school is required for NCAA teams", tm.ID)
			}
			if tm.Division != "FBS" && tm.Division != "FCS" {
				t.Fatalf("%s: NCAA division must be FBS or FCS, got %q", tm.ID, tm.Division)
			}
			if tm.Conference == "" {
				t.Fatalf("%s: conference is required for NCAA teams", tm.ID)
			}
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
	if count[NCAA] != 265 {
		t.Fatalf("NCAA must have 265 teams for 2026 (138 FBS + 127 FCS), got %d", count[NCAA])
	}
	if err := ValidateConfig(DefaultConfig()); err != nil {
		t.Fatal("shipped catalogue must validate:", err)
	}
}

// Ticket #54: an FCS team resolves by its full name and the resolved entry
// carries the FCS subdivision (the shipped catalogue is complete for both
// NCAA subdivisions, not just FBS).
func TestFCSTeamLookup(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, article("1", NCAA, "Yale Bulldogs sign John Smith", ""))
	if len(f.Teams) != 1 || f.Teams[0] != "ncaa.yale_bulldogs" {
		t.Fatalf("FCS lookup: expected ncaa.yale_bulldogs, got %v", f.Teams)
	}
	var found bool
	for _, tm := range DefaultConfig().Teams {
		if tm.ID == "ncaa.yale_bulldogs" {
			found = true
			if tm.Division != "FCS" {
				t.Fatalf("ncaa.yale_bulldogs: division must be FCS, got %q", tm.Division)
			}
			if tm.Competition != NCAA || tm.School == "" {
				t.Fatalf("ncaa.yale_bulldogs: bad entry %+v", tm)
			}
		}
	}
	if !found {
		t.Fatal("ncaa.yale_bulldogs missing from the shipped catalogue")
	}
}

func TestCatalogAmbiguousAliases(t *testing.T) {
	// With full NCAA coverage, same-competition nickname collisions are
	// expected and reported: a bare nickname mention in an article of that
	// competition resolves to nothing by design. The report must be
	// deterministic, cross-competition free, and must include the known
	// structural collisions.
	teams := DefaultConfig().Teams
	conflicts := AmbiguousAliases(teams)
	again := AmbiguousAliases(teams)
	if len(conflicts) == 0 {
		t.Fatal("expected same-competition alias conflicts with full NCAA coverage")
	}
	if !reflect.DeepEqual(conflicts, again) {
		t.Fatal("AmbiguousAliases is not deterministic")
	}
	byKey := map[string]AliasConflict{}
	for _, c := range conflicts {
		byKey[string(c.Competition)+"/"+c.Alias] = c
		if c.Competition != NFL && c.Competition != NCAA && c.Competition != CFL && c.Competition != UFL {
			t.Fatalf("unknown competition in conflict %+v", c)
		}
	}
	// Known structural collisions.
	wantLA := byKey["NFL/los angeles"]
	if !reflect.DeepEqual(wantLA.Teams, []string{"nfl.los_angeles_chargers", "nfl.los_angeles_rams"}) {
		t.Fatalf("los angeles conflict: %+v", wantLA)
	}
	wantNY := byKey["NFL/new york"]
	if !reflect.DeepEqual(wantNY.Teams, []string{"nfl.new_york_giants", "nfl.new_york_jets"}) {
		t.Fatalf("new york conflict: %+v", wantNY)
	}
	wantTigers := byKey["NCAA/tigers"]
	tigers := map[string]bool{}
	for _, id := range wantTigers.Teams {
		tigers[id] = true
	}
	if len(wantTigers.Teams) < 8 {
		t.Fatalf("tigers conflict must cover at least 8 programs, got %+v", wantTigers)
	}
	for _, id := range []string{"ncaa.lsu_tigers", "ncaa.auburn_tigers", "ncaa.clemson_tigers", "ncaa.missouri_tigers"} {
		if !tigers[id] {
			t.Fatalf("tigers conflict missing %s: %+v", id, wantTigers)
		}
	}
	// Cross-competition collisions must not be reported: "Lions" appears in
	// the NFL (Detroit), the CFL (BC) and the NCAA, but no single pro league
	// carries two Lions franchises.
	for _, key := range []string{"NFL/lions", "CFL/lions"} {
		if c, ok := byKey[key]; ok {
			t.Fatalf("%s must not be a same-competition conflict: %+v", key, c)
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
