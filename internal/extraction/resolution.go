// Document-local short-reference resolution (ticket #15): surname-only,
// initials-only and surname+suffix mentions are resolved against the
// full-name candidates of the same article only. A reference resolves when
// exactly one compatible candidate remains under surname, initials,
// suffix, team and role evidence; otherwise it abstains with an explicit
// reason and no resolved key or name is fabricated. Identity is never
// inferred across articles, and the source mention (Name/Key/Start/End)
// is preserved unchanged.
package extraction

import (
	"strings"
	"unicode"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

// personKind distinguishes full-name candidates from short references.
type personKind int

const (
	personFullName personKind = iota // >=2 real tokens, or initials + one surname
	personShortRef                   // surname only, initials only, or surname + suffix
)

// generationSuffixes are the identity-bearing generation suffixes
// recognized in person names: a mention carrying one resolves only to a
// candidate carrying the same suffix, so "Harrison Jr." never collapses
// with "Harrison Sr." (ticket #15).
var generationSuffixes = map[string]bool{
	"jr": true, "sr": true,
	"ii": true, "iii": true, "iv": true,
	"2nd": true, "3rd": true, "4th": true,
}

// personStructure is the deterministic decomposition of one person name
// into identity-bearing parts (ticket #15): the surname (last real
// token), the initial letter sequence, the generation suffix and the kind.
type personStructure struct {
	surname  string
	initials string // letters contributed by initial tokens only
	suffix   string
	reals    int
	kind     personKind
}

// isLetters reports whether s is a non-empty run of Unicode letters.
func isLetters(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return true
}

// isInitialToken reports whether one name token is an initial or initial
// run: all-uppercase letters, optionally dotted ("J", "JJ", "J.J.").
// Digits are never initials.
func isInitialToken(raw string) bool {
	core := strings.ReplaceAll(raw, ".", "")
	return isLetters(core) && core == strings.ToUpper(core)
}

// analyzeNameTokens decomposes whitespace-separated name tokens. A token
// is a generation suffix when its dot-stripped lowercase form is one of
// generationSuffixes; an initial token when it is an initial or initial
// run; everything else is a real name token. The kind is a full-name
// candidate when at least two real tokens remain, or one real token with
// initials ("J.J. McCarthy"); anything else is a short reference.
func analyzeNameTokens(toks []string) personStructure {
	var st personStructure
	var reals []string
	for _, raw := range toks {
		t := strings.ToLower(strings.Trim(raw, "."))
		if t == "" {
			continue
		}
		if generationSuffixes[t] {
			if st.suffix == "" {
				st.suffix = t
			}
			continue
		}
		if isInitialToken(raw) {
			st.initials += strings.ToLower(strings.ReplaceAll(raw, ".", ""))
			continue
		}
		reals = append(reals, t)
	}
	st.reals = len(reals)
	if n := len(reals); n > 0 {
		st.surname = reals[n-1]
	}
	switch {
	case st.reals >= 2:
		st.kind = personFullName
	case st.reals == 1 && st.initials != "":
		st.kind = personFullName // initials + surname is a full-name candidate
	default:
		st.kind = personShortRef
	}
	return st
}

// candidateInitials is the initial letter sequence used to test mention
// compatibility: initial tokens contribute all their letters and real
// tokens contribute their first letter, in name order ("J.J. McCarthy"
// -> "jjm", "John Smith" -> "js"). Suffixes never contribute.
func candidateInitials(toks []string) string {
	var b strings.Builder
	for _, raw := range toks {
		t := strings.ToLower(strings.Trim(raw, "."))
		if t == "" || generationSuffixes[t] {
			continue
		}
		if isInitialToken(raw) {
			b.WriteString(strings.ToLower(strings.ReplaceAll(raw, ".", "")))
			continue
		}
		if r := []rune(t); len(r) > 0 {
			b.WriteRune(r[0])
		}
	}
	return b.String()
}

// normRoleText normalizes a captured role for conflict comparison:
// case-folded, dots dropped, whitespace collapsed.
func normRoleText(role string) string {
	ws := strings.Fields(role)
	for i := range ws {
		ws[i] = strings.ToLower(strings.Trim(ws[i], "."))
	}
	return strings.Join(ws, " ")
}

// referencedCandidate is one full-name candidate with its event context.
type referencedCandidate struct {
	ev   *domain.Event
	st   personStructure
	init string
}

// strictlyMoreSpecific reports whether candidate c is a strictly longer
// name than the initials+surname reference r: more initial letters or a
// real given token. Used so an initials+surname mention like "J. Smith"
// resolves to "John Smith" instead of to itself.
func strictlyMoreSpecific(c referencedCandidate, r personStructure) bool {
	return len(c.init) > len(r.initials) || c.st.reals >= 2
}

// resolveReferences performs the document-local resolution of ticket #15
// over the extracted events of one article. It is deterministic for fixed
// input and never modifies the source mention text or span.
func resolveReferences(f *domain.Features) {
	var candidates, refs []referencedCandidate
	for i := range f.Events {
		ev := &f.Events[i]
		if ev.Person == nil || ev.Person.Key == "" {
			continue
		}
		toks := strings.Fields(ev.Person.Name)
		c := referencedCandidate{ev: ev, st: analyzeNameTokens(toks), init: candidateInitials(toks)}
		if c.st.kind != personFullName {
			refs = append(refs, c)
			continue
		}
		candidates = append(candidates, c)
		// Initials+surname forms are both a candidate (for other mentions)
		// and a resolvable reference (to a strictly longer name).
		if c.st.reals == 1 && c.st.initials != "" {
			refs = append(refs, referencedCandidate{ev: ev, st: c.st, init: c.init})
		}
	}
	if len(refs) == 0 {
		return
	}
	for _, r := range refs {
		mTeam := r.ev.Team
		mRole := normRoleText(r.ev.Person.Role)
		var compatible []string
		seen := map[string]bool{}
		for _, c := range candidates {
			if c.ev == r.ev {
				continue // never resolve a mention to itself
			}
			// Initials+surname references require a strictly longer name;
			// plain short references only require a full-name candidate.
			if r.st.reals == 1 && r.st.initials != "" && !strictlyMoreSpecific(c, r.st) {
				continue
			}
			if mTeam != "" && c.ev.Team != "" && mTeam != c.ev.Team {
				continue
			}
			if cRole := normRoleText(c.ev.Person.Role); mRole != "" && cRole != "" && mRole != cRole {
				continue
			}
			if r.st.surname != "" && r.st.surname != c.st.surname {
				continue
			}
			if r.st.initials != "" && !strings.HasPrefix(c.init, r.st.initials) {
				continue
			}
			if r.st.suffix != "" && r.st.suffix != c.st.suffix {
				continue
			}
			k := c.ev.Person.Key
			if seen[k] {
				continue
			}
			seen[k] = true
			compatible = append(compatible, k)
		}
		res := &domain.Resolution{}
		switch {
		case len(candidates) == 0:
			res.Reason = domain.ResolutionNoFullNameCandidate
		case len(compatible) == 0:
			res.Reason = domain.ResolutionNoCompatibleCandidate
		case len(compatible) == 1:
			res.Resolved = true
			res.Reason = domain.ResolutionUniqueCandidate
			for _, c := range candidates {
				if c.ev.Person.Key == compatible[0] {
					res.Key = c.ev.Person.Key
					res.Name = c.ev.Person.Name
					break
				}
			}
		default:
			res.Reason = domain.ResolutionMultipleCandidates
		}
		r.ev.Person.Resolution = res
	}
}
