package domain

// HistoricalName is an applicable former name of a team with validity
// metadata: the season range during which the name was used. Historical
// names are catalogue metadata — validated and provenance-tracked, but not
// indexed as live aliases. Articles about the documented season refer to
// the current name, and the extractor already downgrades clauses with
// historical markers to non-primary, so indexing expired names would only
// add ambiguity (ARCHITECTURE.md, A2/A4).
type HistoricalName struct {
	Name string `json:"name"`
	From string `json:"from"` // first season the name was used (4-digit year)
	To   string `json:"to"`   // last season the name was used (4-digit year); empty means open-ended
	Note string `json:"note,omitempty"`
}

// Team is one entry of the static team catalogue. Each entry carries the
// canonical competition-qualified id, the school (program) name, the city
// and the nickname, common abbreviations, aliases and applicable
// historical names with validity metadata. The entry's Season records the
// documented season it was verified against (internal/catalog/PROVENANCE.md).
// There is deliberately no player or coach catalogue (decisions A2/A3).
//
// Name composition: Name is School + " " + Nickname when School is set
// (the NCAA convention, e.g. "Alabama Crimson Tide"), otherwise
// City + " " + Nickname (the professional convention, e.g. "Arizona
// Cardinals"). City is the geographic city of the team's home; School is
// the program or institution name for collegiate teams.
//
// Abbreviations are catalogued for disambiguation and consumer use; they
// are not indexed as live team-resolution aliases, because short codes
// (e.g. NFL's "NO") collide with ordinary English words in free text.
// Conference is the primary conference affiliation for the documented
// season; teams may have secondary conferences or non-conference play but
// this field captures the primary league membership.
// Division is the football subdivision (FBS or FCS) for NCAA teams.
type Team struct {
	ID              string           `json:"id"`
	Competition     Competition      `json:"competition"`
	School          string           `json:"school,omitempty"` // Program or institution name (NCAA); empty for professional teams
	City            string           `json:"city"`
	Nickname        string           `json:"nickname"`
	Name            string           `json:"name"` // (School or City) + " " + Nickname
	Abbreviations   []string         `json:"abbreviations,omitempty"`
	Aliases         []string         `json:"aliases,omitempty"`
	Conference      string           `json:"conference,omitempty"` // Primary conference for the documented season
	Division        string           `json:"division,omitempty"`   // FBS or FCS for NCAA teams; empty for professional teams
	HistoricalNames []HistoricalName `json:"historical_names,omitempty"`
	Season          string           `json:"season"` // documented season the entry was verified for
}

// ProvenanceSource is one authoritative source the catalogue was verified
// against.
type ProvenanceSource struct {
	Name    string `json:"name"`
	URL     string `json:"url"`
	UsedFor string `json:"used_for"`
}

// Provenance records the authoritative sources and documented seasons a
// team catalogue was verified against. It is configuration metadata, not
// state; it ships embedded with the build (internal/catalog/provenance.json).
type Provenance struct {
	VerifiedOn string                 `json:"verified_on"` // RFC 3339 date of verification
	Seasons    map[Competition]string `json:"seasons"`     // documented season per competition
	Sources    []ProvenanceSource     `json:"sources"`
	Notes      []string               `json:"notes,omitempty"`
}

// Rule is one deterministic extraction rule. Patterns are Go RE2
// expressions; {{team}}, {{origin}}, {{opponent}}, {{person}}, {{season}},
// {{draft_year}}, {{draft_round}}, {{draft_pick}}, {{award}}, {{sanction}}
// and {{rule_id}} expand to named capture groups at rule compilation time.
type Rule struct {
	ID           string        `json:"id"`
	Category     string        `json:"category"`
	Competitions []Competition `json:"competitions,omitempty"`
	Patterns     []string      `json:"patterns"` // RE2; named captures team, origin, opponent, person, season, draft_year, draft_round, draft_pick, award, sanction, rule_id.
	CrossLeague  bool          `json:"cross_league,omitempty"`
	Kind         string        `json:"kind,omitempty"` // person, team_pair, league, team
}

// RulesCatalogue is the versioned rule catalogue document
// (internal/catalog/rules.json). Version is a semver string; Rules is the
// rule list in canonical (sorted by id) order. Machine-readable schema:
// schemas/v1/rules.schema.json.
type RulesCatalogue struct {
	Version string `json:"version"`
	Rules   []Rule `json:"rules"`
}

// RolesCatalogue is the versioned role dictionary document
// (internal/catalog/roles.json). Version is a semver string; Roles is the
// list of recognized role text forms in canonical (byte-sorted) order. Every
// entry must resolve to a canonical taxonomy role (internal/taxonomy).
// Machine-readable schema: schemas/v1/roles.schema.json.
type RolesCatalogue struct {
	Version string   `json:"version"`
	Roles   []string `json:"roles"`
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
	// WindowHoursByKind optionally narrows the publication time window per
	// event family (Rule.Kind: person, team_pair, league, team or ""). A
	// positive entry overrides WindowHours for that family; a missing or
	// non-positive entry falls back to the global WindowHours (documented
	// fallback, ticket #28). Windows apply to publication time only where
	// permitted: events carrying a verified EventDate are placeable by
	// their date and the publication window does not apply to them.
	WindowHoursByKind map[string]int `json:"window_hours_by_kind,omitempty"`
}

// WindowHoursFor returns the effective publication time window (hours)
// for one event family: the positive per-family override when configured,
// otherwise the global WindowHours (ticket #28).
func (c Config) WindowHoursFor(kind string) int {
	if w, ok := c.WindowHoursByKind[kind]; ok && w > 0 {
		return w
	}
	return c.WindowHours
}
