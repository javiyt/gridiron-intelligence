// Fuzz targets for the documented tokenization and normalization contracts
// (ticket #35). Every target asserts a promise the package already makes —
// idempotence, determinism, alphabet restrictions and the absence of
// panics — and bounds the input size so a fuzzing run cannot become an
// uncontrolled input-amplification test.
//
// Run the bounded smoke variant in CI:
//
//	go test ./internal/normalization -run '^$' -fuzz FuzzNorm -fuzztime 20s
//
// and longer local sweeps:
//
//	go test ./internal/normalization -run '^$' -fuzz FuzzNorm -fuzztime 5m
//
// Failing inputs are written by the go tool to testdata/fuzz/<FuzzName>/ and
// become permanent regression seeds; promote them to unit tests once triaged.
package normalization_test

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/javiyt/gridiron-intelligence/internal/normalization"
)

// t35MaxFuzzInput bounds every target in this file (and the package's other
// targets) so a single input cannot dominate a fuzzing session.
const t35MaxFuzzInput = 4096

func t35Cap(t *testing.T, s string) string {
	t.Helper()
	if len(s) > t35MaxFuzzInput {
		t.Skipf("input %d bytes exceeds the %d byte fuzz bound", len(s), t35MaxFuzzInput)
	}
	return s
}

// FuzzNorm asserts the documented Norm contract on arbitrary (possibly
// invalid UTF-8) input: no panic, idempotent, whitespace-collapsed.
func FuzzNorm(f *testing.F) {
	for _, seed := range []string{
		"",
		"  ",
		"Dolphins",
		"dolphins",
		"  Multiple   Spaces  ",
		"O'Brien",
		"O\u2019Brien", // U+2019 right single quote -> apostrophe
		"J.J. McCarthy",
		"José Fernández",
		"!!!!!!!!!!!!!!!!!!!",
		"\x00\x01\x02",
		"\xff\xfe\xfd",       // invalid UTF-8
		"\xed\xa0\x80",       // encoded surrogate, invalid UTF-8
		"\xf0\x9f\x8f\x88",   // U+1F3C8 football
		"ᴅᴏʟᴘʜɪɴs",           // small caps
		"\u00a0\u2007\u2028", // exotic whitespace
		"\uE000\uE000",       // private-use rune; Norm leaves it alone
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		s = t35Cap(t, s)
		got := normalization.Norm(s)
		if again := normalization.Norm(got); again != got {
			t.Fatalf("Norm not idempotent: %q -> %q -> %q", s, got, again)
		}
		if got != strings.TrimSpace(got) {
			t.Fatalf("Norm left surrounding whitespace: %q -> %q", s, got)
		}
		if strings.Contains(got, "  ") {
			t.Fatalf("Norm left a whitespace run: %q -> %q", s, got)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("Norm produced invalid UTF-8 from %q", s)
		}
	})
}

// FuzzPersonKey asserts the documented PersonKey contract: no panic,
// idempotent, and restricted to letters, digits, spaces, apostrophes and
// hyphens. Diacritics are preserved on purpose.
func FuzzPersonKey(f *testing.F) {
	for _, seed := range []string{
		"",
		"Patrick Mahomes",
		"  Patrick   Mahomes  ",
		"Patrick MAHOMES",
		"De'Von Andrews",
		"De\u2019Von Andrews",
		"J.J. McCarthy",
		"JJ McCarthy",
		"Ronnie Harrison Jr.",
		"Ronnie Harrison Sr.",
		"Amon-Ra St. Brown",
		"José Fernández",
		"...,,,///",
		"\xff\xfe",
		"\u200b", // zero-width space is not a letter or digit
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		s = t35Cap(t, s)
		got := normalization.PersonKey(s)
		if again := normalization.PersonKey(got); again != got {
			t.Fatalf("PersonKey not idempotent: %q -> %q -> %q", s, got, again)
		}
		for _, r := range got {
			if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '\'' || r == '-' {
				continue
			}
			t.Fatalf("PersonKey %q kept unexpected rune %q (from %q)", got, r, s)
		}
		if strings.Contains(got, "  ") {
			t.Fatalf("PersonKey left a whitespace run: %q -> %q", s, got)
		}
	})
}

// FuzzTokens asserts the token alphabet and that tokenization never panics,
// including on invalid UTF-8 and on huge punctuation runs.
func FuzzTokens(f *testing.F) {
	for _, seed := range []string{
		"",
		"the Dolphins signed John Smith",
		"  ,.,;:!?--(( ))  ",
		"!!!!!!",
		"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		"O'Brien's",
		"2026 NFL Draft",
		"\xff\xfe",
		"\u0301\u0301", // combining marks
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		s = t35Cap(t, s)
		toks := normalization.Tokens(s)
		for _, tok := range toks {
			if tok == "" {
				t.Fatalf("Tokens emitted an empty token from %q", s)
			}
			for _, r := range tok {
				if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' {
					continue
				}
				t.Fatalf("Tokens kept unexpected rune %q in %q (from %q)", r, tok, s)
			}
		}
	})
}

// FuzzClauses asserts clause splitting never panics and never leaks the
// internal dot sentinel into a clause.
func FuzzClauses(f *testing.F) {
	for _, seed := range []string{
		"",
		"One sentence. Another one.",
		"J.J. McCarthy signed. Ronnie Harrison Jr. left.",
		"Dr. Strangelove went.",
		"????????????",
		"....",
		"A\nB\nC",
		"\xff\xfe",
		". . . .",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		s = t35Cap(t, s)
		clauses := normalization.Clauses(s)
		for _, c := range clauses {
			if strings.ContainsRune(c, '\uE000') {
				t.Fatalf("Clauses leaked the dot sentinel: %q -> %q", s, clauses)
			}
			if c != strings.TrimSpace(c) {
				t.Fatalf("Clauses left untrimmed clause %q from %q", c, s)
			}
		}
	})
}

// FuzzPersonNameSpan asserts the person-name span contract: no panic and a
// deterministic, idempotent result.
func FuzzPersonNameSpan(f *testing.F) {
	for _, seed := range []string{
		"",
		"Jane Doe was waived",
		"waived Jane Doe",
		"The Miami Dolphins announced moves",
		"Harrison",
		"J.J.",
		"Rookie quarterback Sam Ellingson",
		"\xff\xfe",
		"'",
		"-",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		s = t35Cap(t, s)
		first := normalization.PersonNameSpan(s)
		second := normalization.PersonNameSpan(s)
		if first.Display != second.Display || first.Key != second.Key ||
			first.Start != second.Start || first.End != second.End ||
			len(first.Tokens) != len(second.Tokens) {
			t.Fatalf("PersonNameSpan not deterministic for %q: %+v vs %+v", s, first, second)
		}
		if first.Display == "" && first.Key != "" {
			t.Fatalf("PersonNameSpan reported a key without display text for %q: %+v", s, first)
		}
		if first.Start < 0 || first.End < first.Start || first.End > len(s) {
			t.Fatalf("PersonNameSpan span out of range for %q: %+v", s, first)
		}
		if first.Display != "" && s[first.Start:first.End] != first.Display {
			t.Fatalf("PersonNameSpan display %q does not slice src %q (span %d:%d)", first.Display, s, first.Start, first.End)
		}
		for _, tok := range first.Tokens {
			if tok.Start < 0 || tok.End < tok.Start || tok.End > len(s) || s[tok.Start:tok.End] != tok.Display {
				t.Fatalf("PersonNameSpan token %+v does not slice src %q", tok, s)
			}
		}
		// Documented idempotence: re-tokenizing the display text yields the
		// identical display text, key and token keys.
		again := normalization.PersonNameSpan(first.Display)
		if again.Display != first.Display || again.Key != first.Key {
			t.Fatalf("PersonNameSpan not idempotent for %q: %+v vs %+v", s, first, again)
		}
		for i := range first.Tokens {
			if i >= len(again.Tokens) {
				t.Fatalf("PersonNameSpan lost tokens when re-tokenizing %q", first.Display)
			}
			if first.Tokens[i].Key != again.Tokens[i].Key || first.Tokens[i].Display != again.Tokens[i].Display {
				t.Fatalf("PersonNameSpan token keys changed when re-tokenizing %q: %+v vs %+v", s, first.Tokens[i], again.Tokens[i])
			}
		}
	})
}

// FuzzTextGrams asserts the shared tokenization contract used by both the
// similarity signal and TF-IDF retrieval: no panic, deterministic, and the
// gram presence set always agrees with the term frequencies.
func FuzzTextGrams(f *testing.F) {
	for _, seed := range []string{
		"",
		"the Dolphins signed John Smith",
		"Dolphins signed John Smith and waived Jane Doe",
		"a a a a a",
		"!!!!",
		"\xff\xfe",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		s = t35Cap(t, s)
		freqs := normalization.TextTermFreqs(s)
		grams := normalization.TextGrams(s)
		if len(freqs) != len(grams) {
			t.Fatalf("TextGrams disagrees with TextTermFreqs for %q: %d vs %d", s, len(freqs), len(grams))
		}
		for k, v := range freqs {
			if !grams[k] {
				t.Fatalf("TextGrams missing %q for %q", k, s)
			}
			if v <= 0 {
				t.Fatalf("TextTermFreqs recorded non-positive count %d for %q", v, k)
			}
		}
		// Term frequency counts are bounded by the number of tokens, so a
		// pathological input cannot produce unbounded work downstream.
		tokens := normalization.Tokens(s)
		for k, v := range freqs {
			if v > len(tokens)+3 {
				t.Fatalf("TextTermFreqs count %d for %q exceeds the token bound %d", v, k, len(tokens))
			}
		}
	})
}
