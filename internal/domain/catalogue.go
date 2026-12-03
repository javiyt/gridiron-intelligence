package domain

// Team is one entry of the static team catalogue. The catalogue is seed
// data, not a verified current roster; there is deliberately no player or
// coach catalogue (see ARCHITECTURE.md, decisions A2/A3).
type Team struct {
	ID          string      `json:"id"`
	Competition Competition `json:"competition"`
	Name        string      `json:"name"`
	Aliases     []string    `json:"aliases"`
}

// Rule is one deterministic extraction rule. Patterns are Go RE2
// expressions; {{team}}, {{origin}}, {{opponent}} and {{person}} expand to
// named capture groups at rule compilation time.
type Rule struct {
	ID           string        `json:"id"`
	Category     string        `json:"category"`
	Competitions []Competition `json:"competitions,omitempty"`
	Patterns     []string      `json:"patterns"` // RE2; named captures team, person, opponent, origin, destination.
	CrossLeague  bool          `json:"cross_league,omitempty"`
	Kind         string        `json:"kind,omitempty"` // person, team_pair, league, team
}

// Config is the full library configuration: static catalogues plus bounded
// numeric settings. The engine deep-copies it at construction so a live
// engine can never be mutated by a caller.
type Config struct {
	Teams         []Team   `json:"teams"`
	Rules         []Rule   `json:"rules"`
	Roles         []string `json:"roles"`
	WindowHours   int      `json:"window_hours"`
	TextThreshold float64  `json:"text_threshold"`
}
