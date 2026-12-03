// Package catalog holds the static, embedded seed catalogues: the team
// catalogue (teams.json), the rule catalogue (rules.json) and the source
// provenance record (provenance.json). Catalogues are configuration, not
// state: they are static, validated and shipped in the build via go:embed
// so the library works with no file I/O (ARCHITECTURE.md, A1/B2).
package catalog

import (
	"embed"
	"encoding/json"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

//go:embed teams.json rules.json provenance.json
var data embed.FS

// DefaultConfig loads the embedded seed catalogues and role dictionary and
// sets the default numeric settings. It reads teams.json which contains
// complete team data across all competitions with conference and division
// information. Callers may extend or replace Teams, Rules and Roles before
// constructing an engine; if an embedded file is ever missing or malformed,
// the engine constructor rejects the incomplete configuration.
func DefaultConfig() domain.Config {
	var c domain.Config
	
	// Load team catalogue from teams.json (includes NFL, CFL, UFL, and NCAA)
	if b, err := data.ReadFile("teams.json"); err == nil {
		var teams []domain.Team
		if err := json.Unmarshal(b, &teams); err == nil {
			c.Teams = teams
		}
	}
	
	if b, err := data.ReadFile("rules.json"); err == nil {
		_ = json.Unmarshal(b, &c.Rules)
	}
	
	// Default role dictionary and settings
	c.Roles = []string{
		"QB", "RB", "FB", "WR", "TE", "OL", "OT", "OG", "C", "G", "T", "DL", "DT", "DE", "EDGE", "LB", "ILB", "OLB",
		"CB", "DB", "S", "FS", "SS", "K", "P", "LS", "quarterback", "running back", "wide receiver", "safety",
		"cornerback", "linebacker", "defensive tackle", "defensive end", "offensive tackle", "offensive lineman",
		"head coach", "offensive coordinator", "defensive coordinator", "special teams coordinator", "general manager",
		"coach", "kicker", "punter", "center", "guard", "tight end",
	}
	c.WindowHours = 48
	c.TextThreshold = .45
	
	return c
}

// Provenance returns the source provenance record for the embedded team
// catalogue: the documented season each entry was verified for, the
// authoritative sources it was checked against, and audit notes
// (internal/catalog/PROVENANCE.md).
func Provenance() (domain.Provenance, error) {
	var p domain.Provenance
	b, err := data.ReadFile("provenance.json")
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, err
	}
	return p, err
}
