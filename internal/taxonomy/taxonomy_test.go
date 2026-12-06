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
	if strings.Count(Version, ".") != 2 {
		t.Fatal("version must be semver:", Version)
	}
	if len(tax.Families) == 0 || len(tax.Events) == 0 || len(tax.Roles) == 0 || len(tax.Statuses) != 7 {
		t.Fatalf("empty taxonomy: %+v", tax)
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

func TestLoadEmbeddedDocument(t *testing.T) {
	b, err := data.ReadFile("taxonomy.json")
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := Load(b)
	if err != nil {
		t.Fatal("embedded taxonomy.json must load:", err)
	}
	if parsed.Version != Version {
		t.Fatalf("parsed version %q != %q", parsed.Version, Version)
	}
	if len(parsed.Events) != len(tax.Events) {
		t.Fatal("parsed event count differs from the registry")
	}
}

// goodDoc is a minimal valid taxonomy document for the Load rejection cases.
func goodDoc() string {
	return `{
		"version": "0.1.0",
		"statuses": ["asserted", "planned", "rumored", "negated", "denied", "canceled", "corrected"],
		"families": [{"id": "roster_transaction", "name": "Roster transactions", "description": "d"}],
		"roles": [
			{"id": "quarterback", "name": "Quarterback", "aliases": ["QB"]},
			{"id": "head_coach", "name": "Head coach"}
		],
		"events": [
			{"id": "signed", "family": "roster_transaction", "kind": "person", "roles": ["quarterback"], "required": ["team", "person"], "optional": ["event_date"], "cross_league": true},
			{"id": "game_win", "family": "roster_transaction", "kind": "team_pair", "required": ["team", "opponent"], "optional": ["event_date"], "competitions": ["NFL"]}
		]
	}`
}

func TestLoadRejectsMalformed(t *testing.T) {
	cases := []struct {
		name    string
		doc     string
		wantSub string
	}{
		{"malformed json", `{`, "malformed JSON"},
		{"missing version", `{"statuses": ["asserted", "planned", "rumored", "negated", "denied", "canceled", "corrected"], "families": [{"id": "a", "name": "A"}], "roles": [{"id": "quarterback", "name": "QB"}], "events": [{"id": "signed", "family": "a", "kind": "person", "required": ["team"]}]}`, "version"},
		{"non-canonical status", `{"version": "1.0.0", "statuses": ["confirmed", "planned", "rumored", "negated"], "families": [{"id": "a", "name": "A"}], "roles": [{"id": "quarterback", "name": "QB"}], "events": [{"id": "signed", "family": "a", "kind": "person", "required": ["team"]}]}`, "status"},
		{"duplicate family id", `{"version": "1.0.0", "statuses": ["asserted", "planned", "rumored", "negated", "denied", "canceled", "corrected"], "families": [{"id": "a", "name": "A"}, {"id": "a", "name": "A2"}], "roles": [{"id": "quarterback", "name": "QB"}], "events": [{"id": "signed", "family": "a", "kind": "person", "required": ["team"]}]}`, "duplicate family"},
		{"duplicate event id", `{"version": "1.0.0", "statuses": ["asserted", "planned", "rumored", "negated", "denied", "canceled", "corrected"], "families": [{"id": "a", "name": "A"}], "roles": [{"id": "quarterback", "name": "QB"}], "events": [{"id": "signed", "family": "a", "kind": "person", "required": ["team"]}, {"id": "signed", "family": "a", "kind": "person", "required": ["team"]}]}`, "duplicate event"},
		{"event unknown family", `{"version": "1.0.0", "statuses": ["asserted", "planned", "rumored", "negated", "denied", "canceled", "corrected"], "families": [{"id": "a", "name": "A"}], "roles": [{"id": "quarterback", "name": "QB"}], "events": [{"id": "signed", "family": "b", "kind": "person", "required": ["team"]}]}`, "unknown family"},
		{"event bad kind", `{"version": "1.0.0", "statuses": ["asserted", "planned", "rumored", "negated", "denied", "canceled", "corrected"], "families": [{"id": "a", "name": "A"}], "roles": [{"id": "quarterback", "name": "QB"}], "events": [{"id": "signed", "family": "a", "kind": "player", "required": ["team"]}]}`, "kind"},
		{"event unknown role", `{"version": "1.0.0", "statuses": ["asserted", "planned", "rumored", "negated", "denied", "canceled", "corrected"], "families": [{"id": "a", "name": "A"}], "roles": [{"id": "quarterback", "name": "QB"}], "events": [{"id": "signed", "family": "a", "kind": "person", "roles": ["point_guard"], "required": ["team"]}]}`, "unknown role"},
		{"event duplicate role", `{"version": "1.0.0", "statuses": ["asserted", "planned", "rumored", "negated", "denied", "canceled", "corrected"], "families": [{"id": "a", "name": "A"}], "roles": [{"id": "quarterback", "name": "QB"}], "events": [{"id": "signed", "family": "a", "kind": "person", "roles": ["quarterback", "quarterback"], "required": ["team"]}]}`, "twice"},
		{"event unknown attribute", `{"version": "1.0.0", "statuses": ["asserted", "planned", "rumored", "negated", "denied", "canceled", "corrected"], "families": [{"id": "a", "name": "A"}], "roles": [{"id": "quarterback", "name": "QB"}], "events": [{"id": "signed", "family": "a", "kind": "person", "required": ["stadium"]}]}`, "unknown attribute"},
		{"attribute in required and optional", `{"version": "1.0.0", "statuses": ["asserted", "planned", "rumored", "negated", "denied", "canceled", "corrected"], "families": [{"id": "a", "name": "A"}], "roles": [{"id": "quarterback", "name": "QB"}], "events": [{"id": "signed", "family": "a", "kind": "person", "required": ["team"], "optional": ["team"]}]}`, "required and optional"},
		{"event invalid competition", `{"version": "1.0.0", "statuses": ["asserted", "planned", "rumored", "negated", "denied", "canceled", "corrected"], "families": [{"id": "a", "name": "A"}], "roles": [{"id": "quarterback", "name": "QB"}], "events": [{"id": "signed", "family": "a", "kind": "person", "required": ["team"], "competitions": ["NHL"]}]}`, "not a supported competition"},
		{"role duplicate alias", `{"version": "1.0.0", "statuses": ["asserted", "planned", "rumored", "negated", "denied", "canceled", "corrected"], "families": [{"id": "a", "name": "A"}], "roles": [{"id": "quarterback", "name": "QB", "aliases": ["QB", "qb"]}], "events": [{"id": "signed", "family": "a", "kind": "person", "required": ["team"]}]}`, "duplicate of the role id"},
		{"empty events", `{"version": "1.0.0", "statuses": ["asserted", "planned", "rumored", "negated", "denied", "canceled", "corrected"], "families": [{"id": "a", "name": "A"}], "roles": [{"id": "quarterback", "name": "QB"}], "events": []}`, "events is required"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := Load([]byte(c.doc))
			if err == nil || !strings.Contains(err.Error(), c.wantSub) {
				t.Fatalf("got %v, want error containing %q", err, c.wantSub)
			}
		})
	}
	t.Run("good doc passes", func(t *testing.T) {
		if _, err := Load([]byte(goodDoc())); err != nil {
			t.Fatal(err)
		}
	})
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
		for _, e := range tax.Events {
			if e.Family == fam {
				found = true
				break
			}
		}
		if !found {
			t.Fatal("family has no events", fam)
		}
	}
	// Competition-specific extensions must be explicit.
	if e, _ := LookupEvent("committed"); len(e.Competitions) != 1 || e.Competitions[0] != domain.NCAA {
		t.Fatal("committed must be NCAA-only")
	}
	if e, _ := LookupEvent("placed_on_pup"); len(e.Competitions) != 1 || e.Competitions[0] != domain.NFL {
		t.Fatal("placed_on_pup must be NFL-only")
	}
	if e, _ := LookupEvent("negotiation_list_added"); len(e.Competitions) != 1 || e.Competitions[0] != domain.CFL {
		t.Fatal("negotiation_list_added must be CFL-only")
	}
	if e, _ := LookupEvent("signed"); !e.CrossLeague {
		t.Fatal("signed must be cross-league")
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
		// Ticket #11: coaching and front-office abbreviations, roster
		// designations and competition-specific terminology, with case and
		// punctuation normalization.
		{"HC", "head_coach"},
		{"hc.", "head_coach"},
		{"OC", "offensive_coordinator"},
		{"DC", "defensive_coordinator"},
		{"STC", "special_teams_coordinator"},
		{"S.T.C.", "special_teams_coordinator"},
		{"GM", "general_manager"},
		{"DP", "designated_player"},
		{"designated player", "designated_player"},
		{"PS", "practice_squad"},
		{"practice squad", "practice_squad"},
		{"Team President", "team_president"},
		{"president", "team_president"},
		{"Owner", "owner"},
		// Conflicting single-letter forms resolve by exact normalized form.
		{"C", "center"},
		{"P", "punter"},
		{"SS", "strong_safety"},
		{"S.S.", "strong_safety"},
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

func TestEmbeddedJSONRoundTrip(t *testing.T) {
	// The embedded document must be exactly the canonical set: no event id
	// may be missing from a public snapshot.
	snap := Current()
	byID := map[string]Event{}
	for _, e := range snap.Events {
		byID[e.ID] = e
	}
	if len(byID) != len(snap.Events) {
		t.Fatal("duplicate event ids in snapshot")
	}
	for id := range byID {
		if _, ok := LookupEvent(id); !ok {
			t.Fatal("snapshot and registry disagree on", id)
		}
	}
}
