package gridironintelligence

import (
	"reflect"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/normalization"
)

// wantMention is one expected person mention of a ticket #14 fixture.
type wantMention struct {
	action      string
	team        string
	person      string
	role        string
	uncertainty string
	start, end  int
}

// TestPersonLinguisticPatterns pins the ticket #14 acceptance criteria:
// previously unseen names are extracted from role prefixes/suffixes, active
// and passive clauses and coordinated lists; each mention carries evidence
// (field, rule), exact byte spans and an uncertainty grade. Every fixture
// name is synthetic — absent from every team catalogue — because the
// library has no person or coach catalogue and performs no roster lookup.
func TestPersonLinguisticPatterns(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name  string
		comp  Competition
		title string
		want  []wantMention
	}{
		{
			name: "role prefixes and coordinated list", comp: NFL,
			title: "Dolphins sign WR Jane Doe and safety John Smith",
			want:  []wantMention{{"signed", "nfl.miami_dolphins", "Jane Doe", "WR", "medium", 17, 25}, {"signed", "nfl.miami_dolphins", "John Smith", "safety", "medium", 37, 47}},
		},
		{
			name: "passive clause with bare city team alias", comp: NFL,
			title: "Jane Doe was waived by Miami",
			want:  []wantMention{{"waived", "nfl.miami_dolphins", "Jane Doe", "", "low", 0, 8}},
		},
		{
			name: "passive clause with descriptor lead-in", comp: NFL,
			title: "Rookie John Smith Waived by the Jets",
			want:  []wantMention{{"waived", "nfl.new_york_jets", "John Smith", "", "high", 7, 17}},
		},
		{
			name: "passive coaching clause", comp: NFL,
			title: "John Smith was fired by the Titans",
			want:  []wantMention{{"fired", "nfl.tennessee_titans", "John Smith", "", "low", 0, 10}},
		},
		{
			name: "passive clause, UFL", comp: UFL,
			title: "Aisha Carter was signed by the Stallions",
			want:  []wantMention{{"signed", "ufl.birmingham_stallions", "Aisha Carter", "", "low", 0, 12}},
		},
		{
			name: "role prefix, NCAA", comp: NCAA,
			title: "Crimson Tide sign WR Jane Doe",
			want:  []wantMention{{"signed", "ncaa.alabama_crimson_tide", "Jane Doe", "WR", "medium", 21, 29}},
		},
		{
			name: "coaching role prefix, CFL", comp: CFL,
			title: "Alouettes sign designated player John Smith",
			want:  []wantMention{{"signed", "cfl.montreal_alouettes", "John Smith", "designated player", "medium", 33, 43}},
		},
		{
			name: "coordinated list, active clause", comp: NFL,
			title: "Panthers waive John Smith and Jane Doe",
			want:  []wantMention{{"waived", "nfl.carolina_panthers", "John Smith", "", "low", 15, 25}, {"waived", "nfl.carolina_panthers", "Jane Doe", "", "low", 30, 38}},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := extract(t, e, article(c.name, c.comp, c.title, ""))
			if len(f.Events) != len(c.want) {
				t.Fatalf("want %d events, got %+v", len(c.want), f.Events)
			}
			used := map[int]bool{}
			for _, w := range c.want {
				var got *Event
				for i := range f.Events {
					if used[i] || f.Events[i].Action != w.action {
						continue
					}
					if f.Events[i].Person != nil && f.Events[i].Person.Name == w.person {
						used[i] = true
						got = &f.Events[i]
					}
				}
				if got == nil {
					t.Fatalf("missing mention %q/%q in %+v", w.action, w.person, f.Events)
				}
				if got.Team != w.team {
					t.Errorf("team %q, want %q", got.Team, w.team)
				}
				if len(got.Evidence) == 0 || got.Evidence[0].Rule != w.action || got.Evidence[0].Field != "title" {
					t.Errorf("evidence %+v, want rule %q on title", got.Evidence, w.action)
				}
				p := got.Person
				if p == nil {
					t.Fatalf("event %s has no person", w.action)
				}
				if p.Name != w.person || p.Start != w.start || p.End != w.end {
					t.Errorf("person %+v, want name %q span [%d:%d]", p, w.person, w.start, w.end)
				}
				if c.title[p.Start:p.End] != p.Name {
					t.Errorf("clause[%d:%d] = %q, want %q", p.Start, p.End, c.title[p.Start:p.End], p.Name)
				}
				if p.Role != w.role {
					t.Errorf("role %q, want %q", p.Role, w.role)
				}
				if string(p.Uncertainty) != w.uncertainty {
					t.Errorf("uncertainty %q, want %q", p.Uncertainty, w.uncertainty)
				}
			}
		})
	}
}

// TestPersonFixtureNamesAbsentFromCatalogues pins the ticket #14 requirement
// that the positive fixtures use names absent from every catalogue: the
// fixtures exercise discovery, not lookup.
func TestPersonFixtureNamesAbsentFromCatalogues(t *testing.T) {
	c := DefaultConfig()
	fixture := []string{"Jane Doe", "John Smith", "Aisha Carter", "Robert Jones"}
	for _, n := range fixture {
		for _, team := range c.Teams {
			for _, a := range append([]string{team.Name}, team.Aliases...) {
				if normalization.Norm(a) == normalization.Norm(n) {
					t.Fatalf("fixture name %q collides with catalogue alias %q", n, a)
				}
			}
		}
	}
}

// TestPersonHardNegatives pins the ticket #14 hard negatives: title-case
// headlines, role boilerplate, descriptor-only captures and location phrases
// must never yield a person mention. A capitalized phrase is not a person
// unless it survives validation.
func TestPersonHardNegatives(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name  string
		comp  Competition
		title string
	}{
		{"title case headline", NFL, "Miami Dolphins Make Roster Moves"},
		{"role boilerplate with descriptor", NFL, "Titans Hire New Offensive Line Coach"},
		{"multiword role phrase headline", NFL, "Bengals Sign Veteran Outside Linebacker Third Down Leader"},
		{"coaching boilerplate headline", NFL, "Bears Name New Head Coach"},
		{"descriptors only", NFL, "Seahawks Sign Star Rookie"},
		{"location phrase as name", NFL, "Packers waive New Orleans"},
		{"ordinal plus role only", NFL, "Dolphins Sign Third Wide Receiver"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := extract(t, e, article(c.name, c.comp, c.title, ""))
			for i := range f.Events {
				if f.Events[i].Person != nil {
					t.Fatalf("%q yielded person %+v", c.title, f.Events[i].Person)
				}
			}
		})
	}
}

// TestPersonPatternsDeterministic pins that the same article extracts
// identical features repeatedly: deterministic output for fixed input and
// configuration (ticket #14).
func TestPersonPatternsDeterministic(t *testing.T) {
	e := newEngine(t)
	a := article("a", NFL, "Dolphins sign WR Jane Doe and safety John Smith",
		"Jane Doe was waived by Miami. Rookie John Smith Waived by the Jets. Miami Dolphins Make Roster Moves.")
	first := extract(t, e, a)
	for i := 0; i < 3; i++ {
		if again := extract(t, e, a); !reflect.DeepEqual(first, again) {
			t.Fatalf("extraction not deterministic:\ngot:\n%+v\nwant:\n%+v", again, first)
		}
	}
}
