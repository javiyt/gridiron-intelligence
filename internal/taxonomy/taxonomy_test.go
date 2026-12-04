package taxonomy

import (
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

func TestCurrentSnapshot(t *testing.T) {
	tax := Current()
	if tax.Version != Version {
		t.Fatal(tax.Version)
	}
	if !strings.HasPrefix(Version, "1.") {
		t.Fatal(Version)
	}
	if len(tax.Families) == 0 || len(tax.Events) == 0 || len(tax.Roles) == 0 || len(tax.Statuses) == 0 {
		t.Fatal("empty taxonomy")
	}
	if len(tax.Statuses) != 4 {
		t.Fatal(tax.Statuses)
	}
	// Mutation isolation: the snapshot must not share backing arrays.
	tax.Events[0].ID = "mutated"
	tax.Events[0].Required = append(tax.Events[0].Required, "bogus")
	tax.Roles[0].Aliases = append(tax.Roles[0].Aliases, "bogus")
	if e, ok := LookupEvent("signed"); !ok || len(e.Required) != 2 {
		t.Fatal("Current must return copies, not shared backing arrays")
	}
	if r, _ := LookupRole("QB"); len(r.Aliases) != 2 {
		t.Fatal("role aliases must not be shared with the registry")
	}
}

func TestRegistryIsWellFormed(t *testing.T) {
	famIDs := map[string]bool{}
	for _, f := range families {
		if f.ID == "" || f.Name == "" {
			t.Fatal(f)
		}
		if famIDs[f.ID] {
			t.Fatal("duplicate family", f.ID)
		}
		famIDs[f.ID] = true
	}
	eventIDs := map[string]bool{}
	roleIDs := map[string]bool{}
	for _, r := range roles {
		if roleIDs[r.ID] {
			t.Fatal("duplicate role", r.ID)
		}
		roleIDs[r.ID] = true
	}
	for _, e := range events {
		if eventIDs[e.ID] {
			t.Fatal("duplicate event id", e.ID)
		}
		eventIDs[e.ID] = true
		if !famIDs[e.Family] {
			t.Fatal("event references unknown family", e.ID, e.Family)
		}
		if e.Kind != KindPerson && e.Kind != KindTeamPair && e.Kind != KindTeam && e.Kind != KindLeague {
			t.Fatal("event has unknown kind", e.ID)
		}
		seen := map[string]bool{}
		for _, a := range append(append(e.Required, e.Optional...), e.Roles...) {
			if seen[a] {
				t.Fatal("event attribute listed twice", e.ID, a)
			}
			seen[a] = true
		}
		for _, a := range append(e.Required, e.Optional...) {
			switch a {
			case AttrTeam, AttrOrigin, AttrOpponent, AttrPerson, AttrEventDate:
			default:
				t.Fatal("event references unknown attribute", e.ID, a)
			}
		}
		for _, r := range e.Roles {
			if !roleIDs[r] {
				t.Fatal("event references unknown role", e.ID, r)
			}
		}
		compet := map[domain.Competition]bool{}
		for _, c := range e.Competitions {
			if !c.Valid() {
				t.Fatal("event references invalid competition", e.ID, c)
			}
			if compet[c] {
				t.Fatal("event lists competition twice", e.ID, c)
			}
			compet[c] = true
		}
	}
	for _, s := range statuses {
		if !s.Valid() {
			t.Fatal("taxonomy status is not a domain status", s)
		}
	}
}

func TestCoverage(t *testing.T) {
	// Every ticket-required area maps to at least one family with events.
	for _, fam := range []string{
		"roster_transaction", "injury", "contract", "trade", "coaching", "game",
		"draft", "tryout", "practice", "discipline", "recruiting",
		"transfer_portal", "league_transaction",
	} {
		if _, ok := LookupFamily(fam); !ok {
			t.Fatal("missing family", fam)
		}
		found := false
		for _, e := range events {
			if e.Family == fam {
				found = true
				break
			}
		}
		if !found {
			t.Fatal("family has no events", fam)
		}
	}
	// NCAA-only events must be explicit.
	if e, _ := LookupEvent("committed"); len(e.Competitions) != 1 || e.Competitions[0] != domain.NCAA {
		t.Fatal("committed must be NCAA-only")
	}
	if e, _ := LookupEvent("placed_on_pup"); len(e.Competitions) != 1 || e.Competitions[0] != domain.NFL {
		t.Fatal("placed_on_pup must be NFL-only")
	}
}

func TestRoleResolution(t *testing.T) {
	cases := []struct {
		form string
		want string
	}{
		{"QB", "quarterback"},
		{"qb", "quarterback"},
		{"running back", "running_back"},
		{"Running Back", "running_back"},
		{"running-back", "running_back"},
		{"head coach", "head_coach"},
		{"Head Coach", "head_coach"},
		{"S", "safety"},
		{"LS", "long_snapper"},
		{"quarterback", "quarterback"},
	}
	for _, c := range cases {
		got, ok := LookupRole(c.form)
		if !ok || got.ID != c.want {
			t.Fatalf("LookupRole(%q) = %q, %v; want %q", c.form, got.ID, ok, c.want)
		}
	}
	if _, ok := LookupRole("point guard"); ok {
		t.Fatal("unknown role form must not resolve")
	}
	if _, ok := LookupRole("  "); ok {
		t.Fatal("blank role form must not resolve")
	}
}
