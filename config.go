package gridironintelligence

import (
	"embed"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

//go:embed catalog/*.json
var catalog embed.FS

func DefaultConfig() Config {
	var c Config
	// The embedded catalog ships with the build; if a file is ever missing or
	// malformed, New rejects the incomplete configuration instead of panicking.
	if b, err := catalog.ReadFile("catalog/teams.json"); err == nil {
		_ = json.Unmarshal(b, &c.Teams)
	}
	if b, err := catalog.ReadFile("catalog/rules.json"); err == nil {
		_ = json.Unmarshal(b, &c.Rules)
	}
	c.Roles = []string{"QB", "RB", "FB", "WR", "TE", "OL", "OT", "OG", "C", "G", "T", "DL", "DT", "DE", "EDGE", "LB", "ILB", "OLB", "CB", "DB", "S", "FS", "SS", "K", "P", "LS", "quarterback", "running back", "wide receiver", "safety", "cornerback", "linebacker", "defensive tackle", "defensive end", "offensive tackle", "offensive lineman", "head coach", "offensive coordinator", "defensive coordinator", "special teams coordinator", "general manager", "coach", "kicker", "punter", "center", "guard", "tight end"}
	c.WindowHours = 48
	c.TextThreshold = .45
	return c
}

type compiledRule struct {
	rule     Rule
	patterns []*regexp.Regexp
}
type Engine struct {
	config  Config
	rules   []compiledRule
	aliases map[string][]Team
	names   map[string]Team
	roleRE  *regexp.Regexp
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
func New(c Config) (*Engine, error) {
	// Own a deep copy so callers cannot mutate a live engine.
	b, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(b, &c); err != nil {
		return nil, err
	}
	if err := ValidateConfig(c); err != nil {
		return nil, err
	}
	e := &Engine{config: c, aliases: map[string][]Team{}, names: map[string]Team{}}
	all := []string{}
	seen := map[string]bool{}
	for _, t := range c.Teams {
		e.names[t.ID] = t
		local := map[string]bool{}
		for _, a := range append([]string{t.Name}, t.Aliases...) {
			k := norm(a)
			if k == "" || local[k] {
				continue
			}
			local[k] = true
			e.aliases[k] = append(e.aliases[k], t)
			if !seen[k] {
				all = append(all, a)
				seen[k] = true
			}
		}
	}
	team := `(?i:` + alternatives(all) + `)`
	roles := `(?i:` + alternatives(append([]string(nil), c.Roles...)) + `)`
	e.roleRE = regexp.MustCompile(`^` + roles + `\s+`)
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
		cr := compiledRule{rule: r}
		for j, p := range r.Patterns {
			p = strings.NewReplacer("{{team}}", `(?P<team>`+team+`)`, "{{origin}}", `(?P<origin>`+team+`)`, "{{opponent}}", `(?P<opponent>`+team+`)`, "{{person}}", `(?P<person>`+list+`)`).Replace(p)
			re, err := regexp.Compile(`\b(?:` + p + `)\b`)
			if err != nil {
				return nil, validationError(fmt.Sprintf("rules[%d].patterns[%d]", i, j), "invalid RE2: "+err.Error(), ErrInvalidConfig)
			}
			cr.patterns = append(cr.patterns, re)
		}
		e.rules = append(e.rules, cr)
	}
	return e, nil
}
