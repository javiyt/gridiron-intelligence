package gridironintelligence

import (
	"strings"
	"testing"
)

// TestPersonNameNormalization pins the person-name tokenization contract
// (ticket #13): original display text and source byte spans are preserved
// alongside normalized keys; initials, apostrophe variants, hyphens,
// generation suffixes and Unicode letters behave as specified. In every
// case here the clause text equals the title, so clause[Start:End] must
// reproduce Person.Name exactly.
func TestPersonNameNormalization(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name      string
		title     string
		wantName  string
		wantKey   string
		wantStart int
		wantEnd   int
	}{
		{"initials with dots", "Dolphins sign J.J. McCarthy", "J.J. McCarthy", "jj mccarthy", 14, 27},
		{"initials without dots", "Dolphins sign JJ McCarthy", "JJ McCarthy", "jj mccarthy", 14, 25},
		{"curly apostrophe", "Dolphins sign De’Von Achane", "De’Von Achane", "de'von achane", 14, 29},
		{"straight apostrophe", "Dolphins sign De'Von Achane", "De'Von Achane", "de'von achane", 14, 27},
		{"hyphen and saint suffix", "Dolphins sign Amon-Ra St. Brown", "Amon-Ra St. Brown", "amon-ra st brown", 14, 31},
		// Mid-pattern person spans keep suffix dots; spans ending the rule
		// pattern lose a trailing dot to the rule's \b wrap (pre-existing
		// grammar behavior, ticket #49 baseline) — pinned here.
		{"jr suffix mid-pattern", "Dolphins place Ronnie Harrison Jr. on injured reserve", "Ronnie Harrison Jr.", "ronnie harrison jr", 15, 34},
		{"jr suffix at pattern end", "Dolphins sign Ronnie Harrison Jr.", "Ronnie Harrison Jr", "ronnie harrison jr", 14, 32},
		{"unicode letters", "Dolphins sign José García", "José García", "josé garcía", 14, 27},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := extract(t, e, article("person", NFL, c.title, ""))
			if len(f.Events) != 1 || f.Events[0].Person == nil {
				t.Fatalf("want one person event, got %+v", f.Events)
			}
			p := f.Events[0].Person
			if p.Name != c.wantName {
				t.Fatalf("name %q, want %q", p.Name, c.wantName)
			}
			if p.Key != c.wantKey {
				t.Fatalf("key %q, want %q", p.Key, c.wantKey)
			}
			if p.Start != c.wantStart || p.End != c.wantEnd {
				t.Fatalf("span [%d:%d], want [%d:%d]", p.Start, p.End, c.wantStart, c.wantEnd)
			}
			clause := c.title
			if p.Start < 0 || p.End > len(clause) || strings.TrimSpace(clause) != clause {
				t.Fatalf("test premise broken for %q", clause)
			}
			if got := clause[p.Start:p.End]; got != p.Name {
				t.Fatalf("clause[%d:%d] = %q, want %q", p.Start, p.End, got, p.Name)
			}
		})
	}
}

// TestPersonDistinctIdentities pins the ticket #13 edge case that similar
// names must never be conflated: generation suffixes (Jr./Sr.) and
// diacritics (José vs Jose) produce distinct person keys, so different
// people do not match.
func TestPersonDistinctIdentities(t *testing.T) {
	e := newEngine(t)
	cases := [][2]Article{
		{article("a", NFL, "Lions sign Ronnie Harrison Jr.", ""), article("b", NFL, "Lions sign Ronnie Harrison Sr.", "")},
		{article("c", NFL, "Lions sign José Barredo", ""), article("d", NFL, "Lions sign Jose Barredo", "")},
	}
	for _, pair := range cases {
		x, y := extract(t, e, pair[0]), extract(t, e, pair[1])
		if len(x.Events) != 1 || len(y.Events) != 1 {
			t.Fatalf("want one event each, got %+v %+v", x.Events, y.Events)
		}
		pa, pb := x.Events[0].Person, y.Events[0].Person
		if pa.Key == pb.Key {
			t.Fatalf("conflated person keys: %q == %q", pa.Key, pb.Key)
		}
		if m := e.Match(x, y); m.Decision != Separate {
			t.Fatalf("distinct people matched: %+v", m)
		}
	}
}

// TestPersonInitialsAndApostropheMatch pins that canonicalization does merge
// the same person: J.J. McCarthy and JJ McCarthy, and De’Von Achane and
// De'Von Achane, produce identical keys and same-story matches.
func TestPersonInitialsAndApostropheMatch(t *testing.T) {
	e := newEngine(t)
	cases := [][2]Article{
		{article("a", NFL, "Dolphins sign J.J. McCarthy", ""), article("b", NFL, "Dolphins sign JJ McCarthy", "")},
		{article("c", NFL, "Dolphins sign De’Von Achane", ""), article("d", NFL, "Miami Dolphins sign De'Von Achane", "")},
	}
	for _, pair := range cases {
		x, y := extract(t, e, pair[0]), extract(t, e, pair[1])
		pa, pb := x.Events[0].Person, y.Events[0].Person
		if pa.Key != pb.Key {
			t.Fatalf("same person keyed differently: %q vs %q", pa.Key, pb.Key)
		}
		if m := e.Match(x, y); m.Decision != SameStory {
			t.Fatalf("same person not matched: %+v", m)
		}
	}
}
