package catalog

import (
	"slices"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/cataloggen"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

// t64Correction is one corrected 2026 FCS entry, recorded here as an expected
// value rather than read back out of the catalogue.
//
// The expectations in this file are deliberately written independently of the
// generated JSON. TestGeneratorDeterminism proves the committed team files
// match the generator's output, which says nothing about whether that output
// is *right* — a regenerated catalogue that repeated the same metadata error
// would pass that test cleanly. These literals are the specification.
type t64Correction struct {
	label      string // NCAA.com standings label: the generator's input key
	id         string // canonical id after the correction
	school     string
	city       string
	nickname   string
	conference string
	idChanged  bool // the program identity changed, so the id changed with it
	oldID      string
}

// t64Corrections are the five metadata errors reported in ticket #64.
//
// The UIW entry named a different university (Texas A&M International of
// Laredo), which is not in the 2026 FCS standings at all; the other four were
// wrong metadata on the right program. Only the first two change a canonical
// id, because id is derived from school + " " + nickname.
func t64Corrections() []t64Correction {
	return []t64Correction{
		{
			label: "UIW", id: "ncaa.incarnate_word_cardinals",
			school: "Incarnate Word", city: "San Antonio", nickname: "Cardinals",
			conference: "Southland", idChanged: true, oldID: "ncaa.texas_a_m_international_dustdevils",
		},
		{
			label: "Southeastern La.", id: "ncaa.southeastern_louisiana_lions",
			school: "Southeastern Louisiana", city: "Hammond", nickname: "Lions",
			conference: "Southland", idChanged: true, oldID: "ncaa.southeastern_louisiana_fires",
		},
		{
			label: "North Dakota", id: "ncaa.north_dakota_fighting_hawks",
			school: "North Dakota", city: "Grand Forks", nickname: "Fighting Hawks",
			conference: "MVFC",
		},
		{
			label: "Indiana St.", id: "ncaa.indiana_state_sycamores",
			school: "Indiana State", city: "Terre Haute", nickname: "Sycamores",
			conference: "MVFC",
		},
		{
			label: "Western Caro.", id: "ncaa.western_carolina_catamounts",
			school: "Western Carolina", city: "Cullowhee", nickname: "Catamounts",
			conference: "SoCon",
		},
	}
}

// t64WrongValues are the incorrect values the catalogue used to ship. None of
// them may survive anywhere in the corrected entry.
var t64WrongValues = map[string][]string{
	"ncaa.incarnate_word_cardinals":     {"Texas A&M International", "Laredo", "Dustdevils"},
	"ncaa.southeastern_louisiana_lions": {"Fires"},
	"ncaa.north_dakota_fighting_hawks":  {"Fargo"},
	"ncaa.indiana_state_sycamores":      {"South Bend"},
	"ncaa.western_carolina_catamounts":  {"Cullman"},
}

// t64Find returns the NCAA team with the given id, failing if it is absent.
func t64Find(t *testing.T, teams []domain.Team, id string) domain.Team {
	t.Helper()
	for _, team := range teams {
		if team.ID == id {
			return team
		}
	}
	t.Fatalf("team %q is missing from the catalogue", id)
	return domain.Team{}
}

// TestT64CorrectedTeamMetadata verifies the five corrected entries against the
// expected values written in this file, not against the catalogue's own claim
// about itself.
func TestT64CorrectedTeamMetadata(t *testing.T) {
	c, err := DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range t64Corrections() {
		team := t64Find(t, c.Teams, want.id)
		if team.School != want.school {
			t.Errorf("%s: school = %q, want %q", want.id, team.School, want.school)
		}
		if team.City != want.city {
			t.Errorf("%s: city = %q, want %q", want.id, team.City, want.city)
		}
		if team.Nickname != want.nickname {
			t.Errorf("%s: nickname = %q, want %q", want.id, team.Nickname, want.nickname)
		}
		if team.Conference != want.conference {
			t.Errorf("%s: conference = %q, want %q", want.id, team.Conference, want.conference)
		}
		if expected := team.School + " " + team.Nickname; team.Name != expected {
			t.Errorf("%s: name = %q, want %q", want.id, team.Name, expected)
		}
		if team.Division != "FCS" {
			t.Errorf("%s: division = %q, want FCS", want.id, team.Division)
		}
		if team.Competition != domain.NCAA {
			t.Errorf("%s: competition = %q, want NCAA", want.id, team.Competition)
		}
		for _, wrong := range t64WrongValues[want.id] {
			for field, got := range map[string]string{
				"school": team.School, "city": team.City, "nickname": team.Nickname,
			} {
				if strings.EqualFold(got, wrong) {
					t.Errorf("%s: field %s is the incorrect value %q", want.id, field, wrong)
				}
			}
			for _, alias := range team.Aliases {
				if strings.EqualFold(alias, wrong) {
					t.Errorf("%s: alias %q is the incorrect value %q", want.id, alias, wrong)
				}
			}
		}
	}
}

// TestT64CorrectedMetadataComesFromTheGenerator pins the fix to its source:
// building each standings label through the generator must produce the
// corrected entry. A hand-edited team file that happens to agree with these
// expectations would still be wrong, because the generator is what rewrites
// the files.
func TestT64CorrectedMetadataComesFromTheGenerator(t *testing.T) {
	for _, want := range t64Corrections() {
		team, err := cataloggen.BuildNAATeam(want.label, want.conference, "FCS")
		if err != nil {
			t.Fatalf("%s: %v", want.label, err)
		}
		if team.ID != want.id {
			t.Errorf("generator produced id %q for %q, want %q", team.ID, want.label, want.id)
		}
		if team.City != want.city || team.Nickname != want.nickname {
			t.Errorf("generator produced %q %s for %q, want %q %s",
				team.City, team.Nickname, want.label, want.city, want.nickname)
		}
		if team.School != want.school {
			t.Errorf("generator produced school %q for %q, want %q", team.School, want.label, want.school)
		}
	}
}

// TestT64CityOnlyCorrectionsKeepTheirIDs is the acceptance criterion that the
// three city-only corrections leave their canonical ids untouched. The program
// and nickname were already right, so nothing about identity moved.
func TestT64CityOnlyCorrectionsKeepTheirIDs(t *testing.T) {
	c, err := DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, team := range c.Teams {
		ids[team.ID] = true
	}
	for _, want := range t64Corrections() {
		if want.idChanged {
			continue
		}
		if !ids[want.id] {
			t.Errorf("canonical id %q changed; a city correction must not renumber teams", want.id)
		}
	}
}

// TestT64ChangedIDsAreDocumented pins the migration story: exactly two ids
// changed, both replaced ids are gone, and provenance records the change so a
// consumer holding an old id can find its replacement.
func TestT64ChangedIDsAreDocumented(t *testing.T) {
	c, err := DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	p, err := Provenance()
	if err != nil {
		t.Fatal(err)
	}
	live := map[string]bool{}
	for _, team := range c.Teams {
		live[team.ID] = true
	}
	notes := strings.Join(p.Notes, "\n")
	for _, want := range t64Corrections() {
		if !want.idChanged {
			continue
		}
		if live[want.oldID] {
			t.Errorf("%q is still in the catalogue after the identity correction", want.oldID)
		}
		for _, id := range []string{want.oldID, want.id} {
			if !strings.Contains(notes, id) {
				t.Errorf("provenance does not record the id change for %q", id)
			}
		}
	}
	if !strings.Contains(notes, "CORRECTIONS") {
		t.Error("provenance carries no correction note")
	}
}

// TestT64WrongIdentitiesAreGone verifies the whole wrong identity was removed,
// not just the five fields the ticket listed: no team in any competition may
// still be the Texas A&M International Dustdevils, no NCAA entry may still
// carry the "Fires" nickname, and Laredo has no 2026 FCS program.
func TestT64WrongIdentitiesAreGone(t *testing.T) {
	c, err := DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, team := range c.Teams {
		switch {
		case team.ID == "ncaa.texas_a_m_international_dustdevils":
			t.Errorf("the wrong UIW identity is still present as %q", team.ID)
		case team.ID == "ncaa.southeastern_louisiana_fires":
			t.Errorf("the wrong Southeastern Louisiana identity is still present as %q", team.ID)
		case strings.EqualFold(team.Nickname, "Dustdevils") || strings.EqualFold(team.Nickname, "Fires"):
			t.Errorf("%s: nickname %q belongs to a program that is not in the 2026 standings", team.ID, team.Nickname)
		case team.Competition == domain.NCAA && strings.EqualFold(team.City, "Laredo"):
			t.Errorf("%s: Laredo has no 2026 FCS program in the catalogue", team.ID)
		}
	}
}

// TestT64WrongAliasesAreNotIndexed verifies the aliases that came from the
// incorrect identities are no longer indexed anywhere. An unindexed alias is
// the only thing standing between a consumer writing "Dustdevils" and a
// confident, wrong team assignment.
func TestT64WrongAliasesAreNotIndexed(t *testing.T) {
	c, err := DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	for _, team := range t64NCAATeams(c.Teams) {
		for _, candidate := range slices.Concat([]string{team.Name}, team.Aliases) {
			for _, banned := range []string{"Texas A&M International", "Dustdevils", "Fires"} {
				if strings.EqualFold(strings.TrimSpace(candidate), banned) {
					t.Errorf("alias %q is still indexed on %s (%s)", banned, team.ID, candidate)
				}
			}
			for _, abbrev := range team.Abbreviations {
				if strings.EqualFold(abbrev, "Dustdevils") || strings.EqualFold(abbrev, "Fires") {
					t.Errorf("abbreviation %q is still indexed on %s", abbrev, team.ID)
				}
			}
		}
	}
}

// TestT64RosterCountsAreUnchanged guards the one thing a metadata correction
// must not touch: who is in the catalogue. The UIW entry was replaced rather
// than deleted, and no conference lost or gained a member.
func TestT64RosterCountsAreUnchanged(t *testing.T) {
	c, err := DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, team := range c.Teams {
		if team.Competition != domain.NCAA {
			continue
		}
		counts[team.Conference]++
		if team.Division == "FCS" {
			counts["FCS"]++
		}
	}
	for conference, want := range map[string]int{
		"Southland": 10,
		"MVFC":      9,
		"SoCon":     10,
		"FCS":       127,
	} {
		if got := counts[conference]; got != want {
			t.Errorf("%s must have %d teams, got %d", conference, want, got)
		}
	}
	if !slices.Contains(t64ConferenceTeams(c.Teams, "Southland"), "ncaa.incarnate_word_cardinals") {
		t.Error("the Incarnate Word Cardinals are not in the Southland")
	}
}

// TestT64SouthlandHasBothLions records the collision the corrected nickname
// creates, at the data level: the Southland now holds two Lions, and they are
// distinguishable only by their full name.
func TestT64SouthlandHasBothLions(t *testing.T) {
	c, err := DefaultConfig()
	if err != nil {
		t.Fatal(err)
	}
	var lions []domain.Team
	for _, team := range c.Teams {
		if team.Conference == "Southland" && strings.EqualFold(team.Nickname, "Lions") {
			lions = append(lions, team)
		}
	}
	got := make([]string, 0, len(lions))
	for _, team := range lions {
		got = append(got, team.Name)
	}
	slices.Sort(got)
	want := []string{"East Texas A&M Lions", "Southeastern Louisiana Lions"}
	if !slices.Equal(got, want) {
		t.Fatalf("Southland Lions = %v, want %v", got, want)
	}
	for _, team := range lions {
		if team.City == "" {
			t.Errorf("%s: city is required to tell the two Lions apart", team.ID)
		}
	}
}

// t64NCAATeams returns the NCAA teams in deterministic order.
func t64NCAATeams(teams []domain.Team) []domain.Team {
	out := make([]domain.Team, 0, len(teams))
	for _, team := range teams {
		if team.Competition == domain.NCAA {
			out = append(out, team)
		}
	}
	slices.SortStableFunc(out, func(a, b domain.Team) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// t64ConferenceTeams returns the sorted ids of one conference's teams.
func t64ConferenceTeams(teams []domain.Team, conference string) []string {
	var out []string
	for _, team := range teams {
		if team.Conference == conference {
			out = append(out, team.ID)
		}
	}
	slices.Sort(out)
	return out
}
