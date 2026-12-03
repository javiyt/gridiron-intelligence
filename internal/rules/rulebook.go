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
}

// Rulebook is the compiled, immutable form of a configuration: the rule
// set plus the normalized alias→team and id→team indexes. Construct it with
// NewBook after ValidateConfig has passed.
type Rulebook struct {
	Rules   []CompiledRule
	Aliases map[string][]domain.Team // normalized name/alias -> candidate teams
	Names   map[string]domain.Team   // team id -> team
	RoleRE  *regexp.Regexp           // ^<role>\s+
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
	b := &Rulebook{Aliases: map[string][]domain.Team{}, Names: map[string]domain.Team{}}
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
	roles := `(?i:` + alternatives(append([]string(nil), c.Roles...)) + `)`
	b.RoleRE = regexp.MustCompile(`^` + roles + `\s+`)
	// A name requires two capitalized tokens; permits initials, apostrophes, hyphens, suffixes.
	word := `(?:\p{Lu}[\p{L}\p{M}'’.-]*|[A-Z]{2,})`
	name := word + `(?:[ \t]+(?:` + word + `|(?:de|van|von|da|del|la|st\.))){1,5}`
	person := `(?:(?:` + roles + `)\s+)?` + name + `(?:\s*(?:,\s*|\s+)(?:` + roles + `))?`
	list := person + `(?:\s*(?:,\s*(?:(?i:and)\s+)?|\s+(?i:and)\s+)` + person + `)*`
	for i := range c.Rules {
		r := c.Rules[i]
		if r.Kind == "" {
			r.Kind = "person"
		}
		cr := CompiledRule{Rule: r}
		for j, p := range r.Patterns {
			p = strings.NewReplacer("{{team}}", `(?P<team>`+team+`)`, "{{origin}}", `(?P<origin>`+team+`)`, "{{opponent}}", `(?P<opponent>`+team+`)`, "{{person}}", `(?P<person>`+list+`)`).Replace(p)
			re, err := regexp.Compile(`\b(?:` + p + `)\b`)
			if err != nil {
				return nil, &validation.ValidationError{Field: fmt.Sprintf("rules[%d].patterns[%d]", i, j), Message: "invalid RE2: " + err.Error(), Cause: validation.ErrInvalidConfig}
			}
			cr.Patterns = append(cr.Patterns, re)
		}
		b.Rules = append(b.Rules, cr)
	}
	return b, nil
}
