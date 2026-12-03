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
	b, _ := catalog.ReadFile("catalog/teams.json")
	if err := json.Unmarshal(b, &c.Teams); err != nil {
		panic(err)
	}
	b, _ = catalog.ReadFile("catalog/rules.json")
	if err := json.Unmarshal(b, &c.Rules); err != nil {
		panic(err)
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
	if c.WindowHours <= 0 || c.TextThreshold <= 0 || c.TextThreshold > 1 {
		return nil, fmt.Errorf("invalid thresholds")
	}
	if len(c.Teams) == 0 || len(c.Rules) == 0 || len(c.Roles) == 0 {
		return nil, fmt.Errorf("teams, rules and roles are required")
	}
	e := &Engine{config: c, aliases: map[string][]Team{}, names: map[string]Team{}}
	all := []string{}
	seen := map[string]bool{}
	for _, t := range c.Teams {
		if t.ID == "" || t.Name == "" || !t.Competition.Valid() {
			return nil, fmt.Errorf("invalid team: %v", t)
		}
		if _, ok := e.names[t.ID]; ok {
			return nil, fmt.Errorf("duplicate team %s", t.ID)
		}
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
	ids := map[string]bool{}
	for _, r := range c.Rules {
		if r.ID == "" || r.Category == "" || len(r.Patterns) == 0 || ids[r.ID] {
			return nil, fmt.Errorf("invalid/duplicate rule %q", r.ID)
		}
		ids[r.ID] = true
		if r.Kind == "" {
			r.Kind = "person"
		}
		if r.Kind != "person" && r.Kind != "team_pair" && r.Kind != "team" && r.Kind != "league" {
			return nil, fmt.Errorf("invalid kind %s", r.Kind)
		}
		for _, l := range r.Competitions {
			if !l.Valid() {
				return nil, fmt.Errorf("invalid competition %s", l)
			}
		}
		cr := compiledRule{rule: r}
		for _, p := range r.Patterns {
			p = strings.NewReplacer("{{team}}", `(?P<team>`+team+`)`, "{{origin}}", `(?P<origin>`+team+`)`, "{{opponent}}", `(?P<opponent>`+team+`)`, "{{person}}", `(?P<person>`+list+`)`).Replace(p)
			re, err := regexp.Compile(`\b(?:` + p + `)\b`)
			if err != nil {
				return nil, fmt.Errorf("rule %s: %w", r.ID, err)
			}
			cr.patterns = append(cr.patterns, re)
		}
		e.rules = append(e.rules, cr)
	}
	return e, nil
}
