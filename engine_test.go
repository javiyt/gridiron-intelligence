package gridironintelligence

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"
)

func newEngine(t *testing.T) *Engine {
	t.Helper()
	e, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	return e
}
func article(id string, c Competition, title, content string) Article {
	return Article{ID: id, Competition: c, Title: title, Content: content, PublishedAt: time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC)}
}
func extract(t *testing.T, e *Engine, a Article) Features {
	t.Helper()
	f, err := e.Extract(a)
	if err != nil {
		t.Fatal(err)
	}
	return f
}
func TestDolphinsRegression(t *testing.T) {
	e := newEngine(t)
	b, err := os.ReadFile("testdata/dolphins-ir.json")
	if err != nil {
		t.Fatal(err)
	}
	var a []Article
	if err = json.Unmarshal(b, &a); err != nil {
		t.Fatal(err)
	}
	x, y := extract(t, e, a[0]), extract(t, e, a[1])
	if len(x.Events) != 2 || len(y.Events) != 2 {
		t.Fatalf("events: %+v %+v", x.Events, y.Events)
	}
	// Ticket #16: the exact participant set is the two IR-placed players.
	// Unrelated mentions in article a — planned starter Malik Willis,
	// background mention JuJu Brents and attributed source Adam Schefter —
	// must never appear as affected players.
	for name, f := range map[string]Features{"a": x, "b": y} {
		want := map[string]bool{"Malik Washington": true, "Ronnie Harrison Jr.": true}
		if name == "b" {
			want = map[string]bool{"Ronnie Harrison Jr.": true, "Malik Washington": true}
		}
		got := map[string]bool{}
		for _, ev := range f.Events {
			if ev.Person == nil {
				t.Fatalf("article %s event without person: %+v", name, ev)
			}
			got[ev.Person.Name] = true
			if ev.Person.MentionRole != MentionParticipant && ev.Person.MentionRole != MentionActor {
				t.Fatalf("article %s person %q has non-participant mention role %q", name, ev.Person.Name, ev.Person.MentionRole)
			}
			for _, excluded := range []string{"Malik Willis", "JuJu Brents", "Adam Schefter"} {
				if ev.Person.Name == excluded {
					t.Fatalf("article %s treats %q as an affected player: %+v", name, excluded, ev)
				}
			}
		}
		if len(got) != len(want) || !subset(got, want) {
			t.Fatalf("article %s participant set %v, want %v", name, got, want)
		}
	}
	if !reflect.DeepEqual(x.Teams, []string{"nfl.miami_dolphins"}) {
		t.Fatal(x.Teams)
	}
	m := e.Match(x, y)
	if m.Decision != SameStory || m.Overlap != 1 || m.Jaccard != 1 {
		t.Fatalf("%+v", m)
	}
	if _, ok := Fingerprint(x.Events[0]); ok {
		t.Fatal("unknown actual date must not get strict fingerprint")
	}
}

func subset(a, b map[string]bool) bool {
	for k := range a {
		if !b[k] {
			return false
		}
	}
	return true
}

// TestRoleGrammar pins the role-dictionary extraction behavior (ticket #11):
// multiword role prefixes, trailing-dot abbreviations, single-letter roles
// versus person initials, trailing role reduction and compound role chains.
func TestRoleGrammar(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name     string
		title    string
		wantName string
		wantRole string
	}{
		{"multiword role prefix", "Dolphins hire special teams coordinator John Smith", "John Smith", "special teams coordinator"},
		{"abbreviated coaching role", "Dolphins named GM John Smith", "John Smith", "GM"},
		{"initials not a role", "Lions sign C. Smith", "C. Smith", ""},
		{"single-letter role", "Lions sign P Parker Jones", "Parker Jones", "P"},
		{"compound role chain", "Dolphins sign practice squad wide receiver John Smith", "John Smith", "practice squad wide receiver"},
		{"trailing role", "Dolphins sign John Smith QB", "John Smith", ""},
		{"cfl designated player", "Lions sign designated player John Smith", "John Smith", "designated player"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := extract(t, e, article("role", NFL, c.title, ""))
			if len(f.Events) != 1 || f.Events[0].Person == nil {
				t.Fatalf("want one person event, got %+v", f.Events)
			}
			p := f.Events[0].Person
			if p.Name != c.wantName {
				t.Fatalf("name %q, want %q", p.Name, c.wantName)
			}
			if p.Role != c.wantRole {
				t.Fatalf("role %q, want %q", p.Role, c.wantRole)
			}
		})
	}
}
func TestMatchDecisions(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name string
		a, b Article
		want Decision
	}{
		{"different action", article("1", NFL, "Dolphins place John Smith on IR", ""), article("2", NFL, "Dolphins activate John Smith from IR", ""), Separate},
		{"different player", article("1", NFL, "Dolphins sign John Smith", ""), article("2", NFL, "Dolphins sign Robert Jones", ""), Separate},
		{"rumor", article("1", NFL, "Dolphins may sign John Smith", ""), article("2", NFL, "Dolphins sign John Smith", ""), Separate},
		{"negated", article("1", NFL, "Dolphins did not sign John Smith", ""), article("2", NFL, "Dolphins sign John Smith", ""), Separate},
		{"planned", article("1", NCAA, "Michigan QB John Smith will enter the transfer portal", ""), article("2", NCAA, "Michigan QB John Smith enters the transfer portal", ""), Separate},
		{"different league", article("1", NFL, "Lions sign John Smith", ""), article("2", CFL, "Lions sign John Smith", ""), Separate},
		{"cross league", article("1", UFL, "Miami Dolphins sign John Smith", ""), article("2", NFL, "Dolphins sign John Smith", ""), SameStory},
		{"subset", article("1", NFL, "Dolphins place John Smith and Robert Jones on IR", ""), article("2", NFL, "Dolphins place John Smith on IR", ""), Related},
		{"initials", article("1", NFL, "Dolphins sign J.J. McCarthy", ""), article("2", NFL, "Dolphins sign JJ McCarthy", ""), SameStory},
		{"apostrophe", article("1", NFL, "Dolphins sign De’Von Achane", ""), article("2", NFL, "Miami Dolphins sign De'Von Achane", ""), SameStory},
		{"passive", article("1", NFL, "Dolphins make roster moves", "John Smith placed on IR."), article("2", NFL, "Dolphins place John Smith on IR", ""), SameStory},
		{"implicit subject", article("1", NFL, "Dolphins make roster moves", "Placed WR John Smith on IR."), article("2", NFL, "Dolphins place John Smith on IR", ""), SameStory},
		{"CFL", article("1", CFL, "BC Lions add John Smith to negotiation list", ""), article("2", CFL, "Lions added John Smith to its negotiation list", ""), SameStory},
		{"draft", article("1", NCAA, "John Smith declares for the NFL draft", ""), article("2", NFL, "John Smith declared for the NFL draft", ""), SameStory},
		{"ambiguous nickname", article("1", NCAA, "Tigers sign John Smith", ""), article("2", NCAA, "LSU Tigers sign John Smith", ""), Candidate},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a, b := extract(t, e, c.a), extract(t, e, c.b)
			if got := e.Match(a, b); got.Decision != c.want {
				t.Fatalf("got %+v want %s; a=%+v b=%+v", got, c.want, a.Events, b.Events)
			}
		})
	}
}
func TestDatesAndCluster(t *testing.T) {
	e := newEngine(t)
	a := article("a", NFL, "Dolphins sign John Smith", "")
	b := article("b", NFL, "Miami Dolphins sign John Smith", "")
	c := article("c", NFL, "Dolphins signed John Smith", "")
	b.PublishedAt = b.PublishedAt.Add(36 * time.Hour)
	c.PublishedAt = c.PublishedAt.Add(72 * time.Hour)
	x, y, z := extract(t, e, a), extract(t, e, b), extract(t, e, c)
	if len(e.Cluster([]Features{x, y, z})) != 2 {
		t.Fatal("transitive merge")
	}
	if !reflect.DeepEqual(e.Cluster([]Features{x, y, z}), e.Cluster([]Features{z, y, x})) {
		t.Fatal("input order changed result")
	}
	a.EventDate = "2026-12-01"
	b.EventDate = "2026-12-02"
	x, y = extract(t, e, a), extract(t, e, b)
	if e.Match(x, y).Decision != Separate {
		t.Fatal("different verified dates")
	}
	if _, ok := Fingerprint(x.Events[0]); !ok {
		t.Fatal("missing fingerprint")
	}
	b.EventDate = a.EventDate
	y = extract(t, e, b)
	p, _ := Fingerprint(x.Events[0])
	q, _ := Fingerprint(y.Events[0])
	if p != q {
		t.Fatal("fingerprint mismatch")
	}
}
func TestValidation(t *testing.T) {
	e := newEngine(t)
	if _, err := e.Extract(Article{}); err == nil {
		t.Fatal("expected error")
	}
	c := DefaultConfig()
	c.Rules[0].Patterns = []string{"("}
	if _, err := New(c); err == nil {
		t.Fatal("invalid regexp accepted")
	}
}
func TestGame(t *testing.T) {
	e := newEngine(t)
	a := article("a", NFL, "Dolphins beat Jets", "")
	b := article("b", NFL, "Miami Dolphins defeat New York Jets", "")
	x, y := extract(t, e, a), extract(t, e, b)
	if e.Match(x, y).Decision != Separate {
		t.Fatal("game date is required")
	}
	a.EventDate = "2026-11-29"
	b.EventDate = a.EventDate
	x, y = extract(t, e, a), extract(t, e, b)
	if m := e.Match(x, y); m.Decision != SameStory {
		t.Fatalf("%+v %+v %+v", m, x.Events, y.Events)
	}
}
func TestDuplicatesAndCandidates(t *testing.T) {
	e := newEngine(t)
	a := article("a", NFL, "Dolphins make a surprising announcement", "")
	a.URL = "https://example.com/a?utm_source=x"
	b := a
	b.ID = "b"
	b.URL = "https://example.com/a"
	x, y := extract(t, e, a), extract(t, e, b)
	if e.Match(x, y).Decision != Duplicate {
		t.Fatal("URL")
	}
	b.URL = "https://example.com/b"
	y = extract(t, e, b)
	if e.Match(x, y).Decision != Candidate {
		t.Fatal("text-only must not merge")
	}
	if len(e.Candidates(x, []Features{x, y})) != 1 {
		t.Fatal("candidate retrieval")
	}
}

func TestMultiAction(t *testing.T) {
	e := newEngine(t)
	a := article("a", NFL, "Dolphins make roster moves", "Placed WR John Smith on IR. Signed QB Robert Jones.")
	b := article("b", NFL, "Dolphins place John Smith on IR", "")
	x, y := extract(t, e, a), extract(t, e, b)
	if len(x.Events) != 2 || e.Match(x, y).Decision != Related {
		t.Fatalf("%+v %+v", x.Events, e.Match(x, y))
	}
}
func TestConfigOwnsCopy(t *testing.T) {
	c := DefaultConfig()
	e, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	c.Teams[0].ID = "modified"
	x := extract(t, e, article("a", NFL, "Arizona Cardinals sign John Smith", ""))
	if len(x.Events) != 1 || x.Events[0].Team != "nfl.arizona_cardinals" {
		t.Fatal(x.Events)
	}
}
func BenchmarkExtract(b *testing.B) {
	e, err := New(DefaultConfig())
	if err != nil {
		b.Fatal(err)
	}
	a := article("a", NFL, "Dolphins make roster moves", "The Miami Dolphins placed wide receiver Malik Washington and safety Ronnie Harrison Jr. on injured reserve.")
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := e.Extract(a); err != nil {
			b.Fatal(err)
		}
	}
}
