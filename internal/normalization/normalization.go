// Package normalization is the shared deterministic text-normalization
// layer used by extraction and matching: case-folding, apostrophe
// canonicalization, whitespace collapse, clause splitting, person-name
// tokenization and trigram tokenization. It has no learned components, no
// locale tables and no external NER (ARCHITECTURE.md, B4).
//
// Offset convention: every offset reported by this package is a byte
// offset in the Go source string, start-inclusive and end-exclusive, so
// src[start:end] yields the referenced span.
package normalization

import (
	"regexp"
	"strings"
	"unicode"
)

// Apostrophe maps every apostrophe variant to the canonical ASCII
// apostrophe: U+2018/U+2019 curly single quotes, U+02BC/U+02BB modifier
// letters and U+2032 prime.
var apostrophes = map[rune]rune{
	'’': '\'', // U+2019 right single quotation mark
	'‘': '\'', // U+2018 left single quotation mark
	'ʼ': '\'', // U+02BC modifier letter apostrophe
	'ʻ': '\'', // U+02BB modifier letter left curly apostrophe
	'′': '\'', // U+2032 prime
}

// canonRune maps apostrophe variants to the canonical ASCII apostrophe and
// leaves every other rune untouched.
func canonRune(r rune) rune {
	if c, ok := apostrophes[r]; ok {
		return c
	}
	return r
}

// Norm case-folds, canonicalizes apostrophe variants and collapses
// whitespace runs to single spaces. Norm is idempotent and deterministic.
func Norm(s string) string {
	s = strings.ToLower(strings.Map(canonRune, s))
	return strings.Join(strings.Fields(s), " ")
}

// PersonKey is the stable normalized form of a person name: case-folded,
// apostrophes canonicalized, whitespace collapsed and reduced to letters,
// digits, spaces, apostrophes and hyphens. Initials and generation-suffix
// dots are dropped, so "J.J. McCarthy" and "JJ McCarthy" key identically
// while "Ronnie Harrison Jr." and "Ronnie Harrison Sr." do not. Diacritics
// are preserved on purpose: José and Jose are distinct keys, never
// conflated. Punctuation removal never leaves whitespace runs. PersonKey
// is idempotent and deterministic.
func PersonKey(s string) string {
	v := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '\'' || r == '-' {
			return r
		}
		return -1
	}, Norm(s))
	return strings.Join(strings.Fields(v), " ")
}

var (
	suffix    = regexp.MustCompile(`(?i),\s*(jr\.?|sr\.?|ii|iii|iv)\b`)
	initials  = regexp.MustCompile(`\b(?:[A-Z]\.)+`)
	suffixDot = regexp.MustCompile(`(?i)\b(?:jr|sr|st)\.`)
	splitRE   = regexp.MustCompile(`[!?;\n]+|\.\s+`)
)

// Clauses splits text into sentence clauses, protecting initial letters and
// Roman-numeral/suffix dots from the clause splitter.
func Clauses(s string) []string {
	s = suffix.ReplaceAllString(s, " $1")
	s = initials.ReplaceAllStringFunc(s, func(x string) string { return strings.ReplaceAll(x, ".", "\uE000") })
	s = suffixDot.ReplaceAllStringFunc(s, func(x string) string { return strings.ReplaceAll(x, ".", "\uE000") })
	v := splitRE.Split(s, -1)
	for i := range v {
		v[i] = strings.TrimSpace(strings.ReplaceAll(v[i], "\uE000", "."))
	}
	return v
}

// Tokens splits normalized text into letters/digits tokens, preserving
// apostrophes for names.
func Tokens(s string) []string {
	return strings.FieldsFunc(Norm(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' })
}

// stopwords is the closed stop-word set shared by the text-similarity and
// TF-IDF layers (ticket #27): it is deliberately small and fixed, with no
// locale tables and no learned components.
var stopwords = map[string]bool{"the": true, "a": true, "an": true, "to": true, "in": true, "on": true, "of": true, "and": true, "for": true, "with": true, "is": true, "was": true, "has": true, "have": true}

// Stopword reports whether a token is a member of the closed stop-word set.
func Stopword(tok string) bool { return stopwords[tok] }

// TextTermFreqs counts term frequencies over the documented text
// tokenization: normalized Tokens (case-folded, letter/digit/apostrophe),
// stop-worded unigrams plus every bigram and trigram of the raw token
// sequence (space-joined). It is the single tokenization shared by the
// pairwise similarity signal and the TF-IDF candidate retrieval layer
// (ticket #27); it is deterministic and idempotent in content.
func TextTermFreqs(text string) map[string]int {
	v := Tokens(text)
	m := map[string]int{}
	for i, t := range v {
		if !Stopword(t) {
			m[t]++
		}
		for n := 2; n <= 3 && i+n <= len(v); n++ {
			m[strings.Join(v[i:i+n], " ")]++
		}
	}
	return m
}

// TextGrams returns the presence set of TextTermFreqs: the stop-worded
// uni/bi/trigram token set used by the similarity signal.
func TextGrams(text string) map[string]bool {
	f := TextTermFreqs(text)
	m := make(map[string]bool, len(f))
	for k := range f {
		m[k] = true
	}
	return m
}

// PersonToken is one word-like unit of a person name: "De'Von", "J.J.",
// "Amon-Ra", "St.", "Jr." or "José". Display keeps the original text as
// found; Key is its canonical form (case-folded, apostrophes canonicalized,
// dots dropped); Start and End are byte offsets (start-inclusive,
// end-exclusive) of Display in the source string.
type PersonToken struct {
	Display string
	Key     string
	Start   int
	End     int
}

// PersonName is a tokenized person-name span: the original display text
// and its byte span preserved alongside the normalized matching key. Start
// and End are byte offsets (start-inclusive, end-exclusive) in the source
// string, so source[Start:End] == Display. Key equals PersonKey(Display),
// so person keys stay stable across the library.
type PersonName struct {
	Display string
	Key     string
	Start   int
	End     int
	Tokens  []PersonToken
}

// nameRune reports the runes that make up a person-name token: Unicode
// letters, digits, canonical and variant apostrophes, hyphens and the dots
// that initials and generation suffixes carry ("J.J.", "St.", "III.").
func nameRune(r rune) bool {
	if _, ok := apostrophes[r]; ok {
		return true
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '-' || r == '.'
}

// tokenKey is the canonical form of one person-name token: Norm minus the
// dots that initials and suffixes carry.
func tokenKey(t string) string {
	return strings.ReplaceAll(Norm(t), ".", "")
}

// PersonNameSpan tokenizes src as a person name. It trims text outside
// name tokens (whitespace and list separators), reports the span, its
// tokens with byte offsets, the original display text and the stable
// matching key. A name token must contain at least one letter or digit,
// so runs of bare punctuation (".", "-", "'") are not names. The result is
// deterministic and idempotent: re-tokenizing PersonNameSpan(src).Display
// yields identical display text, key and token keys. A src without name
// tokens yields the zero value.
func PersonNameSpan(src string) PersonName {
	var tokens []PersonToken
	runStart := -1
	hasLetter := false
	flush := func(end int) {
		if runStart >= 0 && hasLetter {
			tok := src[runStart:end]
			tokens = append(tokens, PersonToken{Display: tok, Key: tokenKey(tok), Start: runStart, End: end})
		}
		runStart, hasLetter = -1, false
	}
	for i, r := range src {
		if nameRune(r) {
			if runStart < 0 {
				runStart = i
			}
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				hasLetter = true
			}
			continue
		}
		flush(i)
	}
	flush(len(src))
	if len(tokens) == 0 {
		return PersonName{}
	}
	s, e := tokens[0].Start, tokens[len(tokens)-1].End
	display := src[s:e]
	return PersonName{Display: display, Key: PersonKey(display), Start: s, End: e, Tokens: tokens}
}
