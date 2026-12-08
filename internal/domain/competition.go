// Package domain holds the value objects and entities of the gridiron
// intelligence core: articles, teams, rules, configuration, events and
// match results. It has no dependencies on the other internal packages and
// carries no behavior beyond value validation; all processing lives in the
// extraction, matching and rules packages.
package domain

import (
	"strings"
	"time"
)

// Competition is the mandatory league context of an article or team.
type Competition string

const (
	NFL  Competition = "NFL"
	NCAA Competition = "NCAA"
	CFL  Competition = "CFL"
	UFL  Competition = "UFL"
)

// Valid reports whether the competition is one of the supported leagues.
// The library never infers a competition; it is supplied by the consumer.
func (c Competition) Valid() bool { return c == NFL || c == NCAA || c == CFL || c == UFL }

// Prefix is the lowercase competition qualifier that every team id must be
// prefixed with ("nfl.", "ncaa.", "cfl.", "ufl."), so ids are unique across
// leagues even when nicknames collide (decision A2).
func (c Competition) Prefix() string { return strings.ToLower(string(c)) }

// Article is one news article supplied by the consumer. Text must be clean
// English (not HTML) and the competition must be declared.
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
	// Timezone is the optional IANA time zone name (e.g. "America/New_York")
	// governing relative-day resolution for this article (ticket #23);
	// empty means UTC. It must be a resolvable IANA zone name.
	Timezone string `json:"timezone,omitempty"`
}
