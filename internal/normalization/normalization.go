// Package normalization is the shared deterministic text-normalization
// layer used by extraction and matching: case-folding, whitespace
// collapse, clause splitting and tokenization. It has no learned
// components, no locale tables and no external NER (ARCHITECTURE.md, B4).
package normalization

import (
	"regexp"
	"strings"
	"unicode"
)

// Norm lowercases, straightens curly quotes and collapses whitespace.
func Norm(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "’", "'"))
	return strings.Join(strings.Fields(s), " ")
}

// PersonKey is the stable normalized form of a person name: case-folded,
// punctuation-stripped to letters, digits, spaces, apostrophes and hyphens.
func PersonKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '\'' || r == '-' {
			return r
		}
		return -1
	}, Norm(s))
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
