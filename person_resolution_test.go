package gridironintelligence

import (
	"reflect"
	"strings"
	"testing"
)

// personIn returns the first person named name (or keyed by its
// punctuation-stripped lowercase form, since pattern-end spans lose a
// trailing dot) in f, failing the test when absent.
func personIn(t *testing.T, f Features, name string) *Person {
	t.Helper()
	key := strings.ToLower(strings.ReplaceAll(name, ".", ""))
	for i := range f.Events {
		if f.Events[i].Person != nil && f.Events[i].Person.Name == name {
			return f.Events[i].Person
		}
	}
	for i := range f.Events {
		if f.Events[i].Person != nil && f.Events[i].Person.Key == key {
			return f.Events[i].Person
		}
	}
	t.Fatalf("no person %q in %+v", name, f.Events)
	return nil
}

// checkSpan pins that the source mention span reproduces the mention
// name in the clause it came from (title or content).
func checkSpan(t *testing.T, title, content string, p *Person) {
	t.Helper()
	for _, clause := range []string{title, content} {
		if clause == "" || p.Start < 0 || p.End > len(clause) {
			continue
		}
		if clause[p.Start:p.End] == p.Name {
			return
		}
	}
	t.Fatalf("span [%d:%d] does not reproduce %q in %q / %q", p.Start, p.End, p.Name, title, content)
}

// TestShortReferenceExtraction pins the ticket #15 candidate detection:
// surname-only and initials-only mentions are extracted (with high
// uncertainty) and carry an explicit unresolved resolution when the
// document holds no full-name candidate; ordinals, team aliases and lone
// role tokens never yield a person.
func TestShortReferenceExtraction(t *testing.T) {
	e := newEngine(t)
	for _, wantPerson := range []string{"Harrison", "J.J."} {
		t.Run(wantPerson, func(t *testing.T) {
			title := "Dolphins waive " + wantPerson
			f := extract(t, e, article("a", NFL, title, ""))
			p := personIn(t, f, wantPerson)
			if string(p.Uncertainty) != "high" {
				t.Fatalf("uncertainty %q, want high", p.Uncertainty)
			}
			if p.Resolution == nil {
				t.Fatalf("short reference has no resolution: %+v", p)
			}
			if p.Resolution.Resolved {
				t.Fatalf("reference resolved without a full-name context: %+v", p)
			}
			if p.Resolution.Key != "" || p.Resolution.Name != "" {
				t.Fatalf("unresolved reference must not carry a resolved identity: %+v", p.Resolution)
			}
			if p.Resolution.Reason != ResolutionNoFullNameCandidate {
				t.Fatalf("reason %q, want %q", p.Resolution.Reason, ResolutionNoFullNameCandidate)
			}
			checkSpan(t, title, "", p)
		})
	}
	// Hard negatives: a single capitalized word is not a person when it is
	// an ordinal, a team alias or a lone role token.
	for _, title := range []string{
		"Bengals sign Third",
		"Packers waive Washington",
		"Dolphins sign S",
	} {
		t.Run("negative/"+title, func(t *testing.T) {
			f := extract(t, e, article("n", NFL, title, ""))
			for i := range f.Events {
				if f.Events[i].Person != nil {
					t.Fatalf("%q yielded person %+v", title, f.Events[i].Person)
				}
			}
		})
	}
}

// TestReferenceResolution pins the ticket #15 examples: a full name and a
// later (or earlier) abbreviated mention resolve when exactly one
// compatible full-name candidate remains in the same article. The source
// mention (name, key, span) stays untouched; the resolved key and name
// travel separately on Person.Resolution.
func TestReferenceResolution(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name, title, content, mention, wantKey, wantName string
	}{
		{
			"full name then surname", "Dolphins place Ronnie Harrison Jr. on injured reserve",
			"Harrison missed practice.", "Harrison",
			"ronnie harrison jr", "Ronnie Harrison Jr.",
		},
		{
			"surname then full name (backward)", "Dolphins waive Harrison",
			"The Dolphins placed Ronnie Harrison Jr. on injured reserve.", "Harrison",
			"ronnie harrison jr", "Ronnie Harrison Jr.",
		},
		{
			"initials full name then surname", "Dolphins sign J.J. McCarthy",
			"The Dolphins placed McCarthy on injured reserve.", "McCarthy",
			"jj mccarthy", "J.J. McCarthy",
		},
		{
			"initials-only mention", "Dolphins sign J.J. McCarthy",
			"Dolphins waived J.J.", "J.J.",
			"jj mccarthy", "J.J. McCarthy",
		},
		{
			"initials plus surname resolves to longer name", "Dolphins sign John Smith",
			"Dolphins waived J. Smith.", "J. Smith",
			"john smith", "John Smith",
		},
		{
			"surname plus suffix matches same suffix", "Lions sign Ronnie Harrison Sr.",
			"The Lions waived Harrison Sr.", "Harrison Sr.",
			"ronnie harrison sr", "Ronnie Harrison Sr",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := extract(t, e, article("a", NFL, c.title, c.content))
			p := personIn(t, f, c.mention)
			if p.Resolution == nil {
				t.Fatalf("reference has no resolution: %+v", p)
			}
			if !p.Resolution.Resolved {
				t.Fatalf("reference not resolved: %+v", p.Resolution)
			}
			if p.Resolution.Reason != ResolutionUniqueCandidate {
				t.Fatalf("reason %q, want %q", p.Resolution.Reason, ResolutionUniqueCandidate)
			}
			if p.Resolution.Key != c.wantKey || p.Resolution.Name != c.wantName {
				t.Fatalf("resolved %q/%q, want %q/%q", p.Resolution.Key, p.Resolution.Name, c.wantKey, c.wantName)
			}
			checkSpan(t, c.title, c.content, p)
		})
	}
}

// TestReferenceAmbiguity pins the ticket #15 abstentions: two compatible
// people (shared surname, Jr./Sr. pair) keep the reference unresolved with
// an explicit reason and no fabricated full name.
func TestReferenceAmbiguity(t *testing.T) {
	e := newEngine(t)
	cases := []struct {
		name, title, content, mention, reason string
	}{
		{
			"two Smiths in one article", "Dolphins sign John Smith and Jane Smith",
			"The Dolphins waived Smith.", "Smith",
			ResolutionMultipleCandidates,
		},
		{
			"Jr and Sr candidates, plain mention", "Lions sign Ronnie Harrison Jr.",
			"The Lions placed Ronnie Harrison Sr. on injured reserve. The Lions waived Harrison.",
			"Harrison", ResolutionMultipleCandidates,
		},
		{
			"suffix mismatch never collapses", "Lions sign Ronnie Harrison Jr.",
			"The Lions waived Harrison Sr.", "Harrison Sr.",
			ResolutionNoCompatibleCandidate,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := extract(t, e, article("a", NFL, c.title, c.content))
			p := personIn(t, f, c.mention)
			if p.Resolution == nil {
				t.Fatalf("reference has no resolution: %+v", p)
			}
			if p.Resolution.Resolved {
				t.Fatalf("ambiguous reference resolved: %+v", p.Resolution)
			}
			if p.Resolution.Reason != c.reason {
				t.Fatalf("reason %q, want %q", p.Resolution.Reason, c.reason)
			}
			if p.Resolution.Key != "" || p.Resolution.Name != "" {
				t.Fatalf("unresolved reference carries a fabricated identity: %+v", p.Resolution)
			}
		})
	}
}

// TestReferenceConflicts pins that role and team evidence veto resolution:
// a compatible surname with a conflicting role or a different event team
// yields no_compatible_candidate, not a guess.
func TestReferenceConflicts(t *testing.T) {
	e := newEngine(t)
	roleCase := extract(t, e, article("a", NFL, "Dolphins sign WR John Smith", "The Dolphins waived safety Smith."))
	if p := personIn(t, roleCase, "Smith"); p.Resolution == nil || p.Resolution.Resolved || p.Resolution.Reason != ResolutionNoCompatibleCandidate {
		t.Fatalf("role conflict not abstained: %+v", p)
	}
	teamCase := extract(t, e, article("a", NFL, "Dolphins sign John Smith", "The Jets waived Smith."))
	if p := personIn(t, teamCase, "Smith"); p.Resolution == nil || p.Resolution.Resolved || p.Resolution.Reason != ResolutionNoCompatibleCandidate {
		t.Fatalf("team conflict not abstained: %+v", p)
	}
}

// TestReferenceNoCrossDocument pins that resolution is document-local: a
// mention only resolves against candidates of its own article, and
// distinct person keys keep cross-article matching separate (people are
// never globally merged by surname alone).
func TestReferenceNoCrossDocument(t *testing.T) {
	e := newEngine(t)
	x := extract(t, e, article("a", NFL, "Dolphins waive Harrison", ""))
	y := extract(t, e, article("b", NFL, "Dolphins sign Ronnie Harrison Jr.", ""))
	px := personIn(t, x, "Harrison")
	if px.Resolution == nil || px.Resolution.Resolved || px.Resolution.Reason != ResolutionNoFullNameCandidate {
		t.Fatalf("cross-document resolution leaked: %+v", px.Resolution)
	}
	if py := personIn(t, y, "Ronnie Harrison Jr"); py.Resolution != nil {
		t.Fatalf("full-name candidate carries a resolution: %+v", py)
	}
	if m := e.Match(x, y); m.Decision != Separate {
		t.Fatalf("surname-only matching merged distinct people: %+v", m)
	}
}

// TestReferenceResolutionDeterministic pins deterministic output: the same
// article extracts identical features (including resolution decisions) on
// repeated runs.
func TestReferenceResolutionDeterministic(t *testing.T) {
	e := newEngine(t)
	a := article("a", NFL, "Dolphins sign John Smith and Jane Smith",
		"The Dolphins waived Smith. The Dolphins placed John Smith on injured reserve. The Jets waived Smith.")
	first := extract(t, e, a)
	for i := 0; i < 3; i++ {
		if again := extract(t, e, a); !reflect.DeepEqual(first, again) {
			t.Fatalf("resolution not deterministic:\ngot:\n%+v\nwant:\n%+v", again, first)
		}
	}
}
