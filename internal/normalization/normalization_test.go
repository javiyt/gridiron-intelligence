package normalization

import (
	"reflect"
	"testing"
)

// Ticket #13: Unicode-aware person-name tokenization and normalization.
// Table-driven coverage of Unicode letters, curly apostrophes, hyphens,
// initials, generation suffixes, multi-part names and byte offsets; every
// normalization here must be idempotent and deterministic.

func TestNormTable(t *testing.T) {
	cases := []struct{ in, want string }{
		{"John Smith", "john smith"},
		{"  J.J.   McCarthy ", "j.j. mccarthy"},
		{"De’Von Achane", "de'von achane"},  // U+2019 curly apostrophe
		{"De‘Von Achane", "de'von achane"},  // U+2018 left quote
		{"DeʼVon Achane", "de'von achane"},  // U+02BC modifier letter
		{"DeʻVon Achane", "de'von achane"},  // U+02BB modifier letter
		{"De′Von Achane", "de'von achane"},  // U+2032 prime
		{"De'Von Achane", "de'von achane"},  // straight apostrophe
		{"Amon-Ra St. Brown", "amon-ra st. brown"},
		{"José García", "josé garcía"},
		{"Müller-Frey", "müller-frey"},
		{"UPPER\n  CASE", "upper case"},
	}
	for _, c := range cases {
		if got := Norm(c.in); got != c.want {
			t.Errorf("Norm(%q) = %q, want %q", c.in, got, c.want)
		}
		if got := Norm(Norm(c.in)); got != Norm(c.in) {
			t.Errorf("Norm not idempotent for %q: %q", c.in, got)
		}
	}
}

func TestPersonKeyTable(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"simple", "John Smith", "john smith"},
		{"initials with dots", "J.J. McCarthy", "jj mccarthy"},
		{"initials without dots", "JJ McCarthy", "jj mccarthy"},
		{"curly apostrophe", "De’Von Achane", "de'von achane"},
		{"straight apostrophe", "De'Von Achane", "de'von achane"},
		{"hyphen and saint", "Amon-Ra St. Brown", "amon-ra st brown"},
		{"jr suffix", "Ronnie Harrison Jr.", "ronnie harrison jr"},
		{"sr suffix", "Ronnie Harrison Sr.", "ronnie harrison sr"},
		{"roman suffixes", "Jordan Rodgers II", "jordan rodgers ii"},
		{"roman suffix iii", "Jordan Rodgers III", "jordan rodgers iii"},
		{"unicode letters", "José García", "josé garcía"},
		{"whitespace collapse", "  Ronnie   Harrison  ", "ronnie harrison"},
		{"case fold", "RONNIE HARRISON", "ronnie harrison"},
	}
	for _, c := range cases {
		if got := PersonKey(c.in); got != c.want {
			t.Errorf("%s: PersonKey(%q) = %q, want %q", c.name, c.in, got, c.want)
		}
		if got := PersonKey(PersonKey(c.in)); got != c.want {
			t.Errorf("%s: PersonKey not idempotent for %q: %q", c.name, c.in, got)
		}
		if again := PersonKey(c.in); again != c.want {
			t.Errorf("%s: PersonKey not deterministic for %q: %q vs %q", c.name, c.in, c.want, again)
		}
	}
	// Distinct identities must stay distinct (ticket #13 edge cases).
	if PersonKey("Ronnie Harrison Jr.") == PersonKey("Ronnie Harrison Sr.") {
		t.Error("Jr. and Sr. conflated")
	}
	if PersonKey("Jordan Rodgers II") == PersonKey("Jordan Rodgers III") {
		t.Error("II and III conflated")
	}
	if PersonKey("José Barredo") == PersonKey("Jose Barredo") {
		t.Error("José and Jose conflated")
	}
	// Initials must canonicalize to one identity.
	if PersonKey("J.J. McCarthy") != PersonKey("JJ McCarthy") {
		t.Error("J.J. McCarthy and JJ McCarthy must key identically")
	}
	if PersonKey("De’Von Achane") != PersonKey("De'Von Achane") {
		t.Error("apostrophe variants must key identically")
	}
}

func TestPersonNameSpanTable(t *testing.T) {
	tok := func(display, key string, start, end int) PersonToken {
		return PersonToken{Display: display, Key: key, Start: start, End: end}
	}
	cases := []struct {
		name   string
		src    string
		want   PersonName
	}{
		{"initials", "J.J. McCarthy", PersonName{Display: "J.J. McCarthy", Key: "jj mccarthy", Start: 0, End: 13, Tokens: []PersonToken{
			tok("J.J.", "jj", 0, 4), tok("McCarthy", "mccarthy", 5, 13)}}},
		{"curly apostrophe", "  De’Von Achane  ", PersonName{Display: "De’Von Achane", Key: "de'von achane", Start: 2, End: 17, Tokens: []PersonToken{
			tok("De’Von", "de'von", 2, 10), tok("Achane", "achane", 11, 17)}}},
		{"hyphen and saint", "Amon-Ra St. Brown", PersonName{Display: "Amon-Ra St. Brown", Key: "amon-ra st brown", Start: 0, End: 17, Tokens: []PersonToken{
			tok("Amon-Ra", "amon-ra", 0, 7), tok("St.", "st", 8, 11), tok("Brown", "brown", 12, 17)}}},
		{"jr suffix", "Ronnie Harrison Jr.", PersonName{Display: "Ronnie Harrison Jr.", Key: "ronnie harrison jr", Start: 0, End: 19, Tokens: []PersonToken{
			tok("Ronnie", "ronnie", 0, 6), tok("Harrison", "harrison", 7, 15), tok("Jr.", "jr", 16, 19)}}},
		{"unicode multi-byte offsets", "José García", PersonName{Display: "José García", Key: "josé garcía", Start: 0, End: 13, Tokens: []PersonToken{
			tok("José", "josé", 0, 5), tok("García", "garcía", 6, 13)}}},
		{"roman suffix", "Jordan Rodgers III", PersonName{Display: "Jordan Rodgers III", Key: "jordan rodgers iii", Start: 0, End: 18, Tokens: []PersonToken{
			tok("Jordan", "jordan", 0, 6), tok("Rodgers", "rodgers", 7, 14), tok("III", "iii", 15, 18)}}},
		{"list separators trimmed", " John Smith , and  Robert Jones ", PersonName{
			Display: "John Smith , and  Robert Jones", Key: "john smith and robert jones", Start: 1, End: 31,
			Tokens: []PersonToken{tok("John", "john", 1, 5), tok("Smith", "smith", 6, 11), tok("and", "and", 14, 17), tok("Robert", "robert", 19, 25), tok("Jones", "jones", 26, 31)}}},
		{"empty", "", PersonName{}},
		{"no tokens", "   , . ; ", PersonName{}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := PersonNameSpan(c.src)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("PersonNameSpan(%q) = %+v, want %+v", c.src, got, c.want)
			}
			if c.want.Display != "" && c.src[got.Start:got.End] != got.Display {
				t.Fatalf("span does not reproduce display: %q[%d:%d]", c.src, got.Start, got.End)
			}
		})
	}
}

func TestPersonNameSpanIdempotentAndDeterministic(t *testing.T) {
	for _, src := range []string{
		"J.J. McCarthy",
		"De’Von Achane",
		"Amon-Ra St. Brown",
		"Ronnie Harrison Jr.",
		"José García",
		"  DeʼVon   Achane ",
	} {
		first := PersonNameSpan(src)
		second := PersonNameSpan(first.Display)
		if first.Display != second.Display || first.Key != second.Key {
			t.Errorf("idempotence broken for %q: %+v vs %+v", src, first, second)
		}
		if len(first.Tokens) != len(second.Tokens) {
			t.Fatalf("token count for %q: %+v vs %+v", src, first, second)
		}
		for i := range first.Tokens {
			if first.Tokens[i].Display != second.Tokens[i].Display || first.Tokens[i].Key != second.Tokens[i].Key {
				t.Errorf("token %d for %q: %+v vs %+v", i, src, first.Tokens[i], second.Tokens[i])
			}
		}
		if !reflect.DeepEqual(PersonNameSpan(src), first) {
			t.Errorf("determinism broken for %q", src)
		}
	}
}
