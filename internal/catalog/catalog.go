// Package catalog embeds the seed team and rule catalogues in the build and
// provides the default configuration (ARCHITECTURE.md, B2). Catalogues are
// configuration, not state; they are static, validated and illustrative.
package catalog

import (
	"embed"
	"encoding/json"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

//go:embed teams.json rules.json
var data embed.FS

// DefaultConfig loads the embedded seed catalogues and role dictionary and
// sets the default numeric settings. Callers may extend or replace Teams,
// Rules and Roles before constructing an engine; if an embedded file is
// ever missing or malformed, the engine constructor rejects the incomplete
// configuration instead of panicking.
func DefaultConfig() domain.Config {
	var c domain.Config
	if b, err := data.ReadFile("teams.json"); err == nil {
		_ = json.Unmarshal(b, &c.Teams)
	}
	if b, err := data.ReadFile("rules.json"); err == nil {
		_ = json.Unmarshal(b, &c.Rules)
	}
	c.Roles = []string{"QB", "RB", "FB", "WR", "TE", "OL", "OT", "OG", "C", "G", "T", "DL", "DT", "DE", "EDGE", "LB", "ILB", "OLB", "CB", "DB", "S", "FS", "SS", "K", "P", "LS", "quarterback", "running back", "wide receiver", "safety", "cornerback", "linebacker", "defensive tackle", "defensive end", "offensive tackle", "offensive lineman", "head coach", "offensive coordinator", "defensive coordinator", "special teams coordinator", "general manager", "coach", "kicker", "punter", "center", "guard", "tight end"}
	c.WindowHours = 48
	c.TextThreshold = .45
	return c
}
