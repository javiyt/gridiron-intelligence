// Package gridironintelligence extracts and matches American football news events.
package gridironintelligence

import "time"

type Competition string

const (
	NFL  Competition = "NFL"
	NCAA Competition = "NCAA"
	CFL  Competition = "CFL"
	UFL  Competition = "UFL"
)

func (c Competition) Valid() bool { return c == NFL || c == NCAA || c == CFL || c == UFL }

type Article struct {
	ID          string      `json:"id"`
	Competition Competition `json:"competition"`
	Source      string      `json:"source,omitempty"`
	URL         string      `json:"url,omitempty"`
	Title       string      `json:"title"`
	Description string      `json:"description,omitempty"`
	Content     string      `json:"content,omitempty"`
	PublishedAt time.Time   `json:"published_at"`
	EventDate   string      `json:"event_date,omitempty"` // Optional verified YYYY-MM-DD, not publication date.
}
type Team struct {
	ID          string      `json:"id"`
	Competition Competition `json:"competition"`
	Name        string      `json:"name"`
	Aliases     []string    `json:"aliases"`
}
type Rule struct {
	ID           string        `json:"id"`
	Category     string        `json:"category"`
	Competitions []Competition `json:"competitions,omitempty"`
	Patterns     []string      `json:"patterns"` // RE2; named captures team, person, opponent, origin, destination.
	CrossLeague  bool          `json:"cross_league,omitempty"`
	Kind         string        `json:"kind,omitempty"` // person, team_pair, league, team
}
type Config struct {
	Teams         []Team   `json:"teams"`
	Rules         []Rule   `json:"rules"`
	Roles         []string `json:"roles"`
	WindowHours   int      `json:"window_hours"`
	TextThreshold float64  `json:"text_threshold"`
}
type Status string

const (
	Asserted Status = "asserted" // Text reports the action as having occurred; not independent verification.
	Planned  Status = "planned"
	Rumored  Status = "rumored"
	Negated  Status = "negated"
)

type Evidence struct {
	Field string `json:"field"`
	Text  string `json:"text"`
	Rule  string `json:"rule"`
}
type Person struct {
	Name string `json:"name"`
	Key  string `json:"key"`
	Role string `json:"role,omitempty"`
}
type Event struct {
	Competition        Competition `json:"competition"` // Canonical action competition when known.
	ArticleCompetition Competition `json:"article_competition"`
	Category           string      `json:"category"`
	Action             string      `json:"action"`
	Team               string      `json:"team,omitempty"`
	Opponent           string      `json:"opponent,omitempty"`
	Origin             string      `json:"origin,omitempty"`
	Person             *Person     `json:"person,omitempty"`
	Status             Status      `json:"status"`
	EventDate          string      `json:"event_date,omitempty"`
	PublishedAt        time.Time   `json:"published_at"`
	Evidence           []Evidence  `json:"evidence"`
	CrossLeague        bool        `json:"cross_league,omitempty"`
	Kind               string      `json:"kind"`
	Primary            bool        `json:"primary"`
}
type Features struct {
	Article  Article  `json:"article"`
	Events   []Event  `json:"events"`
	Teams    []string `json:"teams"`
	Warnings []string `json:"warnings,omitempty"`
}
type Decision string

const (
	Duplicate Decision = "duplicate"
	SameStory Decision = "same_story"
	Related   Decision = "related"
	Candidate Decision = "candidate"
	Separate  Decision = "separate"
)

type EventPair struct {
	A      int    `json:"a"`
	B      int    `json:"b"`
	Reason string `json:"reason"`
}
type Match struct {
	Decision       Decision    `json:"decision"`
	Pairs          []EventPair `json:"pairs,omitempty"`
	Overlap        float64     `json:"overlap"`
	Jaccard        float64     `json:"jaccard"`
	TextSimilarity float64     `json:"text_similarity"`
	Reasons        []string    `json:"reasons"`
}
