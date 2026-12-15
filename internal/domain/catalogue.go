package domain

import "github.com/javiyt/gridiron-intelligence/internal/diagnostics"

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
// engine can never be mutated by a caller, and the copy is never shared with
// the caller (ticket #35).
type Config struct {
	Teams         []Team   `json:"teams"`
	Rules         []Rule   `json:"rules"`
	Roles         []string `json:"roles"`
	WindowHours   int      `json:"window_hours"`
	TextThreshold float64  `json:"text_threshold"`
	// ConfigVersion names the shape of this configuration document
	// (ticket #36). An empty value means SupportedConfigVersion, so
	// configurations written before versioning existed keep working; a value
	// this build does not understand is rejected with
	// validation.ErrUnsupportedConfigVersion rather than being guessed.
	ConfigVersion string `json:"config_version,omitempty"`
	// Limits bounds the work one engine call may perform (ticket #36). Zero
	// fields fall back to DefaultLimits; a limit can be raised but never
	// removed, so the runtime always stays bounded.
	Limits Limits `json:"limits"`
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

// Limits bounds the work a single engine call may perform (ticket #36). Every
// limit is enforced at the engine boundary and reported as a
// *validation.ValidationError whose Cause is validation.ErrLimitExceeded; an
// exceeded limit is never worked around by silently truncating input or
// output, because a silent bound would make results depend on a limit the
// consumer cannot see.
//
// The shipped defaults are far above anything the repository's fixtures and
// corpora produce (the largest fixture article is 316 bytes of text and the
// largest batch is 150 articles), so enabling them does not change existing
// behaviour. They exist to keep a hostile or accidentally enormous input from
// turning into unbounded CPU work: text bounds the regex pass, the event
// bound caps output size, and the batch and candidate bounds cap the
// quadratic pairing work in Cluster and Group, which measures roughly
// 122 ms at 100 features, 460 ms at 200, 1.56 s at 400 and 6.02 s at 800.
//
// A zero field means "use the shipped default"; a negative field is rejected
// by ValidateConfig. Limits can be raised, never disabled.
type Limits struct {
	// MaxFieldBytes is the largest accepted size, in bytes, of one text
	// field (title, description or content).
	MaxFieldBytes int `json:"max_field_bytes"`
	// MaxArticleBytes is the largest accepted combined size, in bytes, of the
	// three text fields of one article.
	MaxArticleBytes int `json:"max_article_bytes"`
	// MaxEvents is the largest number of events one article may extract.
	MaxEvents int `json:"max_events"`
	// MaxBatchArticles is the largest number of features accepted by one
	// Cluster, Group or Candidates call.
	MaxBatchArticles int `json:"max_batch_articles"`
	// MaxCandidates is the largest candidate pool one Candidates call may
	// inspect.
	MaxCandidates int `json:"max_candidates"`
	// MaxDiagnostics is the largest number of structured diagnostics one
	// engine call records (ticket #37). Diagnostics are bounded so a
	// pathological input cannot produce unbounded evidence; the number of
	// entries refused because of the bound stays observable
	// (Features.DiagnosticsDropped), so evidence is never dropped silently.
	MaxDiagnostics int `json:"max_diagnostics"`
}

// DefaultLimits returns the shipped limit policy (ticket #36).
func DefaultLimits() Limits {
	return Limits{
		MaxFieldBytes:    256 * 1024,
		MaxArticleBytes:  1024 * 1024,
		MaxEvents:        512,
		MaxBatchArticles: 1000,
		MaxCandidates:    5000,
		MaxDiagnostics:   diagnostics.DefaultLimit,
	}
}

// Resolve returns the effective limits: every non-positive field replaced by
// its shipped default. Resolve never lowers a positive limit, so the result is
// always at least as permissive as the configured value.
func (l Limits) Resolve() Limits {
	d := DefaultLimits()
	if l.MaxFieldBytes <= 0 {
		l.MaxFieldBytes = d.MaxFieldBytes
	}
	if l.MaxArticleBytes <= 0 {
		l.MaxArticleBytes = d.MaxArticleBytes
	}
	if l.MaxEvents <= 0 {
		l.MaxEvents = d.MaxEvents
	}
	if l.MaxBatchArticles <= 0 {
		l.MaxBatchArticles = d.MaxBatchArticles
	}
	if l.MaxCandidates <= 0 {
		l.MaxCandidates = d.MaxCandidates
	}
	if l.MaxDiagnostics <= 0 {
		l.MaxDiagnostics = d.MaxDiagnostics
	}
	return l
}

// SupportedConfigVersion is the only Config shape this build accepts.
// Configurations that omit ConfigVersion are read as this version.
const SupportedConfigVersion = "1"

// EffectiveConfigVersion returns the version this Config declares, resolving
// the empty value to SupportedConfigVersion.
func (c Config) EffectiveConfigVersion() string {
	if c.ConfigVersion == "" {
		return SupportedConfigVersion
	}
	return c.ConfigVersion
}
