package gridironintelligence

import (
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

func norm(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "’", "'"))
	return strings.Join(strings.Fields(s), " ")
}
func personKey(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == ' ' || r == '\'' || r == '-' {
			return r
		}
		return -1
	}, norm(s))
}

var separators = regexp.MustCompile(`\s*,\s*(?:(?i:and)\s+)?|\s+(?i:and)\s+`)
var suffix = regexp.MustCompile(`(?i),\s*(jr\.?|sr\.?|ii|iii|iv)\b`)
var initials = regexp.MustCompile(`\b(?:[A-Z]\.)+`)
var suffixDot = regexp.MustCompile(`(?i)\b(?:jr|sr|st)\.`)
var splitRE = regexp.MustCompile(`[!?;\n]+|\.\s+`)
var rumorRE = regexp.MustCompile(`(?i)\b(rumou?rs?|rumou?red|reportedly|could|may|might|considering|interest(?:ed)?)\b`)
var planRE = regexp.MustCompile(`(?i)\b(will|plans? to|expected to|set to|intends? to)\b`)
var negativeRE = regexp.MustCompile(`(?i)\b(not|never|denies|denied|false|won't|didn't|hasn't)\b`)
var historyRE = regexp.MustCompile(`(?i)\b(last (?:year|season|week)|previously|years? ago|in (?:19|20)\d{2})\b`)

func clauses(s string) []string {
	s = suffix.ReplaceAllString(s, " $1")
	s = initials.ReplaceAllStringFunc(s, func(x string) string { return strings.ReplaceAll(x, ".", "\uE000") })
	s = suffixDot.ReplaceAllStringFunc(s, func(x string) string { return strings.ReplaceAll(x, ".", "\uE000") })
	v := splitRE.Split(s, -1)
	for i := range v {
		v[i] = strings.TrimSpace(strings.ReplaceAll(v[i], "\uE000", "."))
	}
	return v
}
func status(s string) Status {
	if negativeRE.MatchString(s) {
		return Negated
	}
	if rumorRE.MatchString(s) {
		return Rumored
	}
	if planRE.MatchString(s) {
		return Planned
	}
	return Asserted
}
func (e *Engine) people(s string) []Person {
	var out []Person
	for _, p := range separators.Split(s, -1) {
		p = strings.TrimSpace(p)
		// Remove a leading explicit team name (e.g. Dolphins QB John Smith).
		words := strings.Fields(p)
		for j := len(words) - 2; j > 0; j-- {
			if _, ok := e.aliases[norm(strings.Join(words[:j], " "))]; ok {
				p = strings.Join(words[j:], " ")
				break
			}
		}
		role := ""
		if loc := e.roleRE.FindStringIndex(p); loc != nil {
			role = strings.TrimSpace(p[:loc[1]])
			p = p[loc[1]:]
		}
		p = strings.Trim(p, " .,:;")
		if len(strings.Fields(p)) < 2 {
			continue
		}
		if _, ok := e.aliases[norm(p)]; ok {
			continue
		}
		out = append(out, Person{Name: p, Key: personKey(p), Role: role})
	}
	return out
}
func (e *Engine) resolve(s string, league Competition, cross bool) string {
	v := e.aliases[norm(s)] // Fully qualified names override league context only for cross-league rules.
	if cross {
		var exact []Team
		for _, t := range v {
			if norm(t.Name) == norm(s) {
				exact = append(exact, t)
			}
		}
		if len(exact) == 1 {
			return exact[0].ID
		}
	}
	var local []Team
	for _, t := range v {
		if t.Competition == league {
			local = append(local, t)
		}
	}
	if len(local) == 1 {
		return local[0].ID
	}
	return ""
}
func (e *Engine) mentions(s string, league Competition) []string { // Token spans; longest match first; no substring matching.
	words := strings.FieldsFunc(s, func(r rune) bool {
		return !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '\'' || r == '’')
	})
	out := map[string]bool{}
	for i := 0; i < len(words); i++ {
		for j := min(i+6, len(words)); j > i; j-- {
			p := strings.Join(words[i:j], " ")
			if id := e.resolve(p, league, false); id != "" {
				out[id] = true
				i = j - 1
				break
			}
		}
	}
	return keys(out)
}
func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
func eventKey(v Event) string {
	p := ""
	if v.Person != nil {
		p = v.Person.Key
	}
	return strings.Join([]string{string(v.Competition), v.Action, v.Team, v.Opponent, v.Origin, p, string(v.Status), v.EventDate}, "|")
}
func (e *Engine) Extract(a Article) (Features, error) {
	f := Features{Article: a, Events: []Event{}, Teams: []string{}}
	if !a.Competition.Valid() || a.PublishedAt.IsZero() || strings.TrimSpace(a.Title+a.Description+a.Content) == "" {
		return f, fmt.Errorf("competition, publication time and text are required")
	}
	if a.EventDate != "" {
		if _, err := time.Parse("2006-01-02", a.EventDate); err != nil {
			return f, fmt.Errorf("invalid event_date: %w", err)
		}
	}
	fields := []struct{ name, text string }{{"title", a.Title}, {"description", a.Description}, {"content", a.Content}}
	// Article-wide fallback is conservative: title must name exactly one team and no second title team.
	titleTeams := e.mentions(a.Title, a.Competition)
	defaultTeam := ""
	if len(titleTeams) == 1 {
		defaultTeam = titleTeams[0]
	}
	seen := map[string]int{}
	teamSet := map[string]bool{}
	for _, field := range fields {
		for ci, cl := range clauses(field.text) {
			if cl == "" {
				continue
			}
			primary := field.name != "content" || ci < 3
			if historyRE.MatchString(cl) {
				primary = false
			}
			for _, cr := range e.rules {
				r := cr.rule
				allowed := len(r.Competitions) == 0
				for _, l := range r.Competitions {
					if l == a.Competition {
						allowed = true
					}
				}
				if !allowed {
					continue
				}
				for _, re := range cr.patterns {
					for _, m := range re.FindAllStringSubmatch(cl, -1) {
						cap := map[string]string{}
						for i, n := range re.SubexpNames() {
							if i > 0 && n != "" {
								cap[n] = m[i]
							}
						}
						ps := e.people(cap["person"])
						if r.Kind == "person" && len(ps) == 0 {
							continue
						}
						team := e.resolve(cap["team"], a.Competition, r.CrossLeague)
						origin := e.resolve(cap["origin"], a.Competition, r.CrossLeague)
						opponent := e.resolve(cap["opponent"], a.Competition, false)
						if cap["team"] != "" && team == "" {
							continue
						}
						if cap["origin"] != "" && origin == "" {
							continue
						}
						if team == "" && r.Kind != "league" && r.ID != "draft_declared" { // Remove person spans before resolving context (Washington is not a team in Malik Washington).
							context := strings.ReplaceAll(cl, cap["person"], " ")
							ts := e.mentions(context, a.Competition)
							if len(ts) == 1 {
								team = ts[0]
							} else if len(ts) == 0 && primary {
								team = defaultTeam
							}
							if team == "" {
								continue
							}
						}
						if r.Kind == "team_pair" && (opponent == "" || team == opponent) {
							continue
						}
						league := a.Competition
						if team != "" {
							league = e.names[team].Competition
						}
						if r.ID == "draft_declared" {
							league = NFL
						}
						st := status(cl)
						if r.ID == "practice_absence" && strings.Contains(strings.ToLower(m[0]), "did not participate in") {
							st = status(strings.ReplaceAll(strings.ToLower(cl), "did not participate in", "missed"))
						}
						v := Event{Competition: league, ArticleCompetition: a.Competition, Category: r.Category, Action: r.ID, Team: team, Origin: origin, Opponent: opponent, Status: st, EventDate: a.EventDate, PublishedAt: a.PublishedAt, Evidence: []Evidence{{Field: field.name, Text: m[0], Rule: r.ID}}, CrossLeague: r.CrossLeague, Kind: r.Kind, Primary: primary}
						if historyRE.MatchString(cl) {
							v.EventDate = ""
						}
						if len(ps) == 0 {
							ps = []Person{{}}
						}
						for _, p := range ps {
							x := v
							if p.Key != "" {
								copyP := p
								x.Person = &copyP
							}
							k := eventKey(x)
							if i, ok := seen[k]; ok {
								f.Events[i].Evidence = append(f.Events[i].Evidence, x.Evidence...)
								f.Events[i].Primary = f.Events[i].Primary || x.Primary
								continue
							}
							seen[k] = len(f.Events)
							f.Events = append(f.Events, x)
							for _, t := range []string{team, origin, opponent} {
								if t != "" {
									teamSet[t] = true
								}
							}
						}
					}
				}
			}
		}
	}
	// Only event-linked teams are authoritative. For unmatched articles use title mentions as hints.
	if len(teamSet) == 0 {
		for _, t := range titleTeams {
			teamSet[t] = true
		}
	}
	f.Teams = keys(teamSet)
	if len(f.Events) == 0 {
		f.Warnings = append(f.Warnings, "no structured event extracted")
	}
	sort.Slice(f.Events, func(i, j int) bool { return eventKey(f.Events[i]) < eventKey(f.Events[j]) })
	return f, nil
}
