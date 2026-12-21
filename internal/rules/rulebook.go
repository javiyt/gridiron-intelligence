// Package rules compiles the static rule catalogue into an immutable
// rulebook: compiled RE2 patterns plus the normalized alias and name
// indexes used for team resolution (ARCHITECTURE.md, decisions A2/A4).
package rules

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/normalization"
	"github.com/javiyt/gridiron-intelligence/internal/validation"
)

// CompiledRule is one rule with its patterns compiled and role/captures
// expanded into named RE2 groups.
type CompiledRule struct {
	Rule     domain.Rule
	Patterns []*regexp.Regexp
	// HasTeam parallels Patterns: true when the pattern carries a {{team}}
	// capture. Teamless patterns only drive the clause-team fallback when the
	// clause itself names no team (ticket #18 fallback gate).
	HasTeam []bool
}

// DefaultKind is the rule kind assumed when a catalogue rule declares none.
//
// Only 5 of the 41 rules carry an explicit kind in rules.json; the other 36
// are person rules and say so by omission. The default lives here rather than
// being re-derived by each consumer, because a consumer that guesses "" means
// something else would demand a person of a game result or an opponent of a
// signing.
const DefaultKind = "person"

// Rulebook is the compiled, immutable form of a configuration: the rule
// set plus the normalized alias→team and id→team indexes. Construct it with
// NewBook after ValidateConfig has passed.
type Rulebook struct {
	Rules      []CompiledRule
	Aliases    map[string][]domain.Team // normalized name/alias -> candidate teams
	Names      map[string]domain.Team   // team id -> team
	RoleSet    map[string]bool          // normalized role text -> true (ticket #14 person validation)
	RoleRE     *regexp.Regexp           // ^(role prefix)+: one or more chained role prefixes
	RoleTailRE *regexp.Regexp           // trailing role of a person span ("John Smith QB")
}

func alternatives(v []string) string {
	sort.Slice(v, func(i, j int) bool {
		if len(v[i]) == len(v[j]) {
			return v[i] < v[j]
		}
		return len(v[i]) > len(v[j])
	})
	for i := range v {
		v[i] = regexp.QuoteMeta(v[i])
	}
	return strings.Join(v, "|")
}

// NewBook builds the alias/name indexes and compiles every rule pattern,
// expanding {{team}}, {{origin}}, {{opponent}} and {{person}} into named
// capture groups. A malformed RE2 is rejected with ErrInvalidConfig.
func NewBook(c domain.Config) (*Rulebook, error) {
	b := &Rulebook{Aliases: map[string][]domain.Team{}, Names: map[string]domain.Team{}, RoleSet: map[string]bool{}}
	for _, r := range c.Roles {
		ws := strings.Fields(r)
		for i := range ws {
			ws[i] = strings.Trim(ws[i], ".")
		}
		if k := strings.ToLower(strings.Join(ws, " ")); k != "" {
			b.RoleSet[k] = true
		}
	}
	all := []string{}
	seen := map[string]bool{}
	for _, t := range c.Teams {
		b.Names[t.ID] = t
		local := map[string]bool{}
		for _, a := range append([]string{t.Name}, t.Aliases...) {
			k := normalization.Norm(a)
			if k == "" || local[k] {
				continue
			}
			local[k] = true
			b.Aliases[k] = append(b.Aliases[k], t)
			if !seen[k] {
				all = append(all, a)
				seen[k] = true
			}
		}
	}
	team := `(?i:` + alternatives(all) + `)`
	// Ticket #11: role grammar. Single-letter roles (C, G, Q, S, ...) never
	// consume a following dot: "C. Smith" is an initial, not center Smith.
	// Multi-letter forms may carry a trailing dot ("HC.", "QB.").
	single, multi := []string{}, []string{}
	for _, r := range c.Roles {
		if len(r) == 1 {
			single = append(single, r)
		} else {
			multi = append(multi, r)
		}
	}
	singleAlt := `(?i:` + alternatives(single) + `)`
	multiAlt := `(?i:` + alternatives(multi) + `)`
	var prefixParts, tailParts []string
	if len(multi) > 0 {
		prefixParts = append(prefixParts, `(?:`+multiAlt+`)[ \t]*\.?[ \t]+`)
		tailParts = append(tailParts, `(?:`+multiAlt+`)[ \t]*\.?`)
	}
	if len(single) > 0 {
		prefixParts = append(prefixParts, `(?:`+singleAlt+`)[ \t]+`)
		tailParts = append(tailParts, `(?:`+singleAlt+`)`)
	}
	rolePrefix := `(?:` + strings.Join(prefixParts, `|`) + `)`
	roleTail := `(?:` + strings.Join(tailParts, `|`) + `)`
	// Chained prefixes capture compound roles ("practice squad wide receiver").
	b.RoleRE = regexp.MustCompile(`^(?:` + rolePrefix + `)+`)
	b.RoleTailRE = regexp.MustCompile(`[ \t]*(?:,\s*|\s+)` + roleTail + `[ \t]*$`)
	// A name requires two capitalized tokens; permits initials, hyphens,
	// suffixes and every canonicalized apostrophe variant (ticket #13):
	// U+2019/U+2018 curly quotes, U+02BC/U+02BB modifier letters, U+2032 prime.
	word := `(?:\p{Lu}[\p{L}\p{M}'’‘ʼʻ′.-]*|[A-Z]{2,})`
	name := word + `(?:[ \t]+(?:` + word + `|(?:de|van|von|da|del|la|st\.))){1,5}`
	// Ticket #15: a single word is also a person-span alternative so that
	// short references (surname-only "Harrison", initials-only "J.J.") are
	// detected; leftmost-first order keeps multi-token full names preferred.
	shortRef := word
	nameAlt := name + `|` + shortRef
	// Ticket #103: descriptor tokens sit between a transaction verb and the
	// person ("signed American offensive lineman X", "added former NFL
	// starting quarterback Y"). The vocabulary is closed on purpose and
	// carries no role word ("receiver", "quarterback", "wide", ...): a role
	// chain must stay available to the person macro as its role prefix, so
	// "signed designated player John Smith" keeps its role while
	// "signed American offensive lineman John Smith" still skips the
	// descriptor. A capitalized token outside the nationality/acronym lists
	// never matches, so the run cannot consume the start of a person's name.
	// "new" is deliberately absent: it would split the location "New Orleans"
	// into a descriptor plus a one-word "Orleans" capture (ticket #103).
	descriptorToken := `(?:` +
		`(?i:former|ex|incoming|outgoing|young|veteran|starting|starter|backup|star|top|restricted|unrestricted|pending|amateur|reserve|rookie|current|future|undrafted)` +
		`|(?i:american|canadian|mexican|cuban|import|foreign|homegrown)` +
		`|(?i:nfl|ncaa|cfl|ufl|xfl|fbs|fcs)` +
		`|(?i:receivers|linebackers|cornerbacks|safeties|linemen|quarterbacks)` +
		`)`
	descriptorRun := descriptorToken + `(?:[ \t]+` + descriptorToken + `){0,3}`
	person := `(?:(?:` + rolePrefix + `)+)?` + `(?:` + nameAlt + `)` + `(?:[ \t]*(?:,\s*|\s+)` + roleTail + `)?`
	list := person + `(?:\s*(?:,\s*(?:(?i:and)\s+)?|\s+(?i:and)\s+)` + person + `)*`
	for i := range c.Rules {
		r := c.Rules[i]
		if r.Kind == "" {
			r.Kind = DefaultKind
		}
		cr := CompiledRule{Rule: r}
		for j, p := range r.Patterns {
			hasTeam := strings.Contains(p, "{{team}}")
			// Placeholders (ticket #21 adds the family identity captures):
			// {{team}}, {{origin}}, {{opponent}}, {{person}}, {{season}},
			// {{draft_year}}, {{draft_round}}, {{draft_pick}}, {{award}},
			// {{sanction}}, {{rule_id}}, {{descriptor}} (ticket #103).
			repl := strings.NewReplacer(
				"{{team}}", `(?P<team>`+team+`)`,
				"{{origin}}", `(?P<origin>`+team+`)`,
				// {{descriptor}}: a bounded run of 1-4 descriptor tokens between a
				// transaction verb and the person it applies to ("signed American
				// offensive lineman John Smith", "added former NFL starting
				// quarterback Jane Doe", ticket #103). The token vocabulary is
				// closed (descriptor adjectives, nationality/import markers, league
				// acronyms, plural position words) and carries no role word, so a
				// role chain stays with the person macro and a person's first name
				// can never be consumable as a descriptor.
				"{{descriptor}}", `(?P<descriptor>`+descriptorRun+`)`,
				"{{opponent}}", `(?P<opponent>`+team+`)`,
				"{{person}}", `(?P<person>`+list+`)`,
				"{{season}}", `(?P<season>19[0-9]{2}|20[0-9]{2})`,
				"{{draft_year}}", `(?P<draft_year>19[0-9]{2}|20[0-9]{2})`,
				"{{draft_round}}", `(?P<draft_round>(?i:first|second|third|fourth|fifth|sixth|seventh|eighth|[0-9]{1,2}))`,
				"{{draft_pick}}", `(?P<draft_pick>[0-9]{1,3})`,
				// {{award}}: up to three leading capitalized qualifiers followed
				// by a canonical award noun ("AP MVP", "Super Bowl MVP", "Heisman
				// Trophy", "Most Valuable Player Award"); the captured text is
				// the award name/edition identifier.
				"{{award}}", `(?P<award>(?:[A-Z][A-Za-z'\x{2019}\-]*(?:[ \t]+[A-Z][A-Za-z'\x{2019}\-]*){0,3}[ \t]+)?(?:MVP|Super Bowl MVP|Offensive Player of the Year|Defensive Player of the Year|Offensive Rookie of the Year|Defensive Rookie of the Year|Coach of the Year|Player of the Week|Player of the Month|Coach of the Month|Heisman Trophy|Award))`,
				// {{sanction}}: up to four lowercase words ending in a policy noun
				// ("personal conduct policy", "anti-collision rule").
				"{{sanction}}", `(?P<sanction>(?i:[a-z][a-z'\-]*(?:[ \t]+[a-z][a-z'\-]*){0,3}[ \t]+(?:policy|rule|code|standard|agreement)))`,
				// {{rule_id}}: a "Rule N.N" identifier or a named rule ending in
				// the word "rule" ("no-huddle rule", "two-minute clock rule").
				"{{rule_id}}", `(?P<rule_id>(?:Rule[ \t]?[0-9]+(?:\.[0-9]+)*|(?:[A-Za-z][A-Za-z0-9\-]*[ \t]+){0,4}[A-Za-z][A-Za-z0-9\-]*[ \t]+rule))`,
			)
			p = repl.Replace(p)
			re, err := regexp.Compile(`\b(?:` + p + `)\b`)
			if err != nil {
				return nil, &validation.ValidationError{Field: fmt.Sprintf("rules[%d].patterns[%d]", i, j), Message: "invalid RE2: " + err.Error(), Cause: validation.ErrInvalidConfig}
			}
			cr.Patterns = append(cr.Patterns, re)
			cr.HasTeam = append(cr.HasTeam, hasTeam)
		}
		b.Rules = append(b.Rules, cr)
	}
	return b, nil
}
