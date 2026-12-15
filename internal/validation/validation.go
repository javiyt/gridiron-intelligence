// Package validation enforces the public input and configuration contracts
// at the boundary between consumers and the core library (ARCHITECTURE.md,
// B1). Entry points never panic: every failure is a *ValidationError with a
// dotted Field path and a sentinel Cause checkable via errors.Is.
package validation

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/normalization"
	"github.com/javiyt/gridiron-intelligence/internal/taxonomy"
)

// Sentinel error classes returned, directly or wrapped, by the validation
// entry points. Use errors.Is to identify the failure class programmatically.
var (
	ErrInvalidCompetition   = errors.New("competition must be one of NFL, NCAA, CFL or UFL")
	ErrMissingText          = errors.New("title, description or content must contain text")
	ErrMissingPublishedAt   = errors.New("published_at is required and must not be zero")
	ErrInvalidEventDate     = errors.New("event_date must be a real date in YYYY-MM-DD format")
	ErrInvalidTimezone      = errors.New("timezone must be a resolvable IANA time zone name")
	ErrDuplicateID          = errors.New("duplicate article id in batch")
	ErrInvalidConfig        = errors.New("invalid configuration")
	ErrUnknownTaxonomy      = errors.New("unknown event taxonomy reference (event id, family, role or status)")
	ErrIncompatibleTaxonomy = errors.New("event taxonomy reference is incompatible with the canonical definition")
	// ErrLimitExceeded marks an input that is well formed but larger than the
	// engine's configured limit (ticket #36). The message states both the
	// observed size and the limit, and the input is never truncated.
	ErrLimitExceeded = errors.New("input exceeds a configured limit")
	// ErrUnsupportedConfigVersion marks a configuration whose declared shape
	// this build does not implement (ticket #36).
	ErrUnsupportedConfigVersion = errors.New("unsupported configuration version")
)

// ValidationError describes one rejected field of public input or
// configuration. Message states the violation and what is accepted; Cause
// is the sentinel error class checkable via errors.Is.
type ValidationError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
	Cause   error  `json:"-"`
}

func (e *ValidationError) Error() string {
	if e.Field == "" {
		return "validation: " + e.Message
	}
	return "validation: " + e.Field + ": " + e.Message
}
func (e *ValidationError) Unwrap() error { return e.Cause }

func validationError(field, message string, cause error) error {
	return &ValidationError{Field: field, Message: message, Cause: cause}
}

// LimitError reports that an input exceeded a configured limit (ticket #36).
// Field is the dotted path of the rejected input (for example "content",
// "events" or "batch"), limitName the name of the configured limit and the
// message states both the observed size and the bound; Cause is always
// ErrLimitExceeded. Exceeding a limit is a rejection, never a truncation:
// silently dropping text or events would make output depend on a limit the
// consumer cannot see.
func LimitError(field, limitName string, limit, observed int) error {
	return validationError(field, fmt.Sprintf("%d exceeds the configured %s limit of %d",
		observed, limitName, limit), ErrLimitExceeded)
}

// isSeasonYear reports whether s is a 4-digit season year (e.g. "2026").
func isSeasonYear(s string) bool {
	if len(s) != 4 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// ValidateArticle checks the public article contract: a valid competition,
// a non-zero publication timestamp, at least one non-empty text field and,
// when present, a real YYYY-MM-DD event date. Nothing is inferred; the
// supplied values are used as-is.
func ValidateArticle(a domain.Article) error {
	if !a.Competition.Valid() {
		return validationError("competition", "must be one of NFL, NCAA, CFL or UFL", ErrInvalidCompetition)
	}
	if a.PublishedAt.IsZero() {
		return validationError("published_at", "is required and must not be zero", ErrMissingPublishedAt)
	}
	if strings.TrimSpace(a.Title+a.Description+a.Content) == "" {
		return validationError("text", "title, description or content must contain text", ErrMissingText)
	}
	if a.EventDate != "" {
		if _, err := time.Parse("2006-01-02", a.EventDate); err != nil {
			return &ValidationError{Field: "event_date", Message: "must be a real date in YYYY-MM-DD format (" + err.Error() + ")", Cause: ErrInvalidEventDate}
		}
	}
	if a.Timezone != "" {
		if _, err := time.LoadLocation(a.Timezone); err != nil {
			return &ValidationError{Field: "timezone", Message: "must be a resolvable IANA time zone name (got " + a.Timezone + ")", Cause: ErrInvalidTimezone}
		}
	}
	return nil
}

// ValidateArticles validates a batch of articles and rejects duplicate
// non-empty ids. Unique ids are required by Cluster and by the match/cluster
// CLI modes, so batch inputs are checked before processing.
func ValidateArticles(articles []domain.Article) error {
	seen := map[string]bool{}
	for i, a := range articles {
		if err := ValidateArticle(a); err != nil {
			return err
		}
		if a.ID != "" {
			if seen[a.ID] {
				return validationError(fmt.Sprintf("articles[%d].id", i), "duplicate article id in batch; supply stable, unique ids", ErrDuplicateID)
			}
			seen[a.ID] = true
		}
	}
	return nil
}

// ValidateConfig checks the full configuration contract used by the engine
// constructor: required collections, usable team/rule identifiers, valid
// competition values, non-empty rule patterns and roles, and bounded
// numeric settings. On top of these checks every rule must reference the
// canonical event taxonomy (internal/taxonomy): the rule id must be a
// canonical event id, its category must be that event's family, its kind,
// cross-league flag and declared competitions must be compatible with the
// canonical definition, and every configured role must resolve to a
// canonical taxonomy role. Unknown or incompatible references are rejected
// with ErrUnknownTaxonomy / ErrIncompatibleTaxonomy. The rules package
// performs additional pattern compilation on top of these checks.
func ValidateConfig(c domain.Config) error {
	if c.WindowHours <= 0 {
		return validationError("window_hours", "must be greater than zero", ErrInvalidConfig)
	}
	// Configuration shape (ticket #36): an omitted version reads as the
	// supported one, and a version this build does not implement is rejected
	// instead of being guessed at.
	if v := c.EffectiveConfigVersion(); v != domain.SupportedConfigVersion {
		return validationError("config_version", fmt.Sprintf("%q is not supported by this build (supported: %q; empty means %q)",
			v, domain.SupportedConfigVersion, domain.SupportedConfigVersion), ErrUnsupportedConfigVersion)
	}
	if err := validateLimits(c.Limits); err != nil {
		return err
	}
	// Per-family windows (ticket #28): 0 means "fall back to window_hours";
	// negative overrides are configuration errors.
	for kind, w := range c.WindowHoursByKind {
		if w < 0 {
			return validationError("window_hours_by_kind["+kind+"]", "must not be negative (0 falls back to window_hours)", ErrInvalidConfig)
		}
	}
	if math.IsNaN(c.TextThreshold) || c.TextThreshold <= 0 || c.TextThreshold > 1 {
		return validationError("text_threshold", "must be a number in the range (0, 1]", ErrInvalidConfig)
	}
	if len(c.Teams) == 0 {
		return validationError("teams", "is required and must not be empty", ErrInvalidConfig)
	}
	if len(c.Rules) == 0 {
		return validationError("rules", "is required and must not be empty", ErrInvalidConfig)
	}
	if len(c.Roles) == 0 {
		return validationError("roles", "is required and must not be empty", ErrInvalidConfig)
	}
	teamIDs := map[string]bool{}
	for i, t := range c.Teams {
		f := fmt.Sprintf("teams[%d]", i)
		if strings.TrimSpace(t.ID) == "" {
			return validationError(f+".id", "is required and must not be empty", ErrInvalidConfig)
		}
		if teamIDs[t.ID] {
			return validationError(f+".id", "duplicate team id "+t.ID, ErrInvalidConfig)
		}
		teamIDs[t.ID] = true
		if strings.TrimSpace(t.Name) == "" {
			return validationError(f+".name", "is required and must not be empty", ErrInvalidConfig)
		}
		if !t.Competition.Valid() {
			return validationError(f+".competition", "must be one of NFL, NCAA, CFL or UFL", ErrInvalidCompetition)
		}
		if !strings.HasPrefix(t.ID, t.Competition.Prefix()+".") {
			return validationError(f+".id", "must be qualified with the competition prefix "+t.Competition.Prefix()+". (canonical id: "+t.Competition.Prefix()+".<nickname_slug>)", ErrInvalidConfig)
		}
		if strings.TrimSpace(t.City) == "" {
			return validationError(f+".city", "is required and must not be empty", ErrInvalidConfig)
		}
		if strings.TrimSpace(t.Nickname) == "" {
			return validationError(f+".nickname", "is required and must not be empty", ErrInvalidConfig)
		}
		base := t.City
		if t.School != "" {
			base = t.School
		}
		if normalization.Norm(t.Name) != normalization.Norm(base+" "+t.Nickname) {
			return validationError(f+".name", "must be the school (or city when no school is set) and nickname joined by a space (got "+t.Name+", want "+base+" "+t.Nickname+")", ErrInvalidConfig)
		}
		if !isSeasonYear(t.Season) {
			return validationError(f+".season", "is required and must be a documented 4-digit season year", ErrInvalidConfig)
		}
		if t.Competition == domain.NCAA {
			if strings.TrimSpace(t.Conference) == "" {
				return validationError(f+".conference", "is required for NCAA teams (primary conference for the documented season)", ErrInvalidConfig)
			}
			if t.Division != "FBS" && t.Division != "FCS" {
				return validationError(f+".division", "must be FBS or FCS for NCAA teams (got "+t.Division+")", ErrInvalidConfig)
			}
		} else if t.Division != "" {
			return validationError(f+".division", "must be empty for professional teams (FBS/FCS are NCAA-only subdivisions; got "+t.Division+")", ErrInvalidConfig)
		}
		seenAlias := map[string]bool{normalization.Norm(t.Name): true}
		for j, a := range t.Aliases {
			k := normalization.Norm(a)
			if k == "" {
				return validationError(fmt.Sprintf("%s.aliases[%d]", f, j), "must not be empty", ErrInvalidConfig)
			}
			if seenAlias[k] {
				return validationError(fmt.Sprintf("%s.aliases[%d]", f, j), "duplicate alias "+a+" (same team)", ErrInvalidConfig)
			}
			seenAlias[k] = true
		}
		for j, a := range t.Abbreviations {
			k := normalization.Norm(a)
			if k == "" {
				return validationError(fmt.Sprintf("%s.abbreviations[%d]", f, j), "must not be empty", ErrInvalidConfig)
			}
			if seenAlias[k] {
				return validationError(fmt.Sprintf("%s.abbreviations[%d]", f, j), "duplicate of the team name or an alias", ErrInvalidConfig)
			}
			seenAlias[k] = true
		}
		for j, h := range t.HistoricalNames {
			hf := fmt.Sprintf("%s.historical_names[%d]", f, j)
			if strings.TrimSpace(h.Name) == "" {
				return validationError(hf+".name", "is required and must not be empty", ErrInvalidConfig)
			}
			if !isSeasonYear(h.From) {
				return validationError(hf+".from", "is required and must be a 4-digit season year", ErrInvalidConfig)
			}
			if h.To != "" && !isSeasonYear(h.To) {
				return validationError(hf+".to", "must be empty or a 4-digit season year", ErrInvalidConfig)
			}
			if h.To != "" && h.From > h.To {
				return validationError(hf+".to", "must not be before from ("+h.From+")", ErrInvalidConfig)
			}
		}
	}
	ruleIDs := map[string]bool{}
	for i, r := range c.Rules {
		f := fmt.Sprintf("rules[%d]", i)
		if strings.TrimSpace(r.ID) == "" {
			return validationError(f+".id", "is required and must not be empty", ErrInvalidConfig)
		}
		if ruleIDs[r.ID] {
			return validationError(f+".id", "duplicate rule id "+r.ID, ErrInvalidConfig)
		}
		ruleIDs[r.ID] = true
		if strings.TrimSpace(r.Category) == "" {
			return validationError(f+".category", "is required and must not be empty", ErrInvalidConfig)
		}
		if len(r.Patterns) == 0 {
			return validationError(f+".patterns", "at least one pattern is required", ErrInvalidConfig)
		}
		for j, p := range r.Patterns {
			if strings.TrimSpace(p) == "" {
				return validationError(fmt.Sprintf("%s.patterns[%d]", f, j), "must not be empty", ErrInvalidConfig)
			}
		}
		if r.Kind != "" && r.Kind != "person" && r.Kind != "team_pair" && r.Kind != "team" && r.Kind != "league" {
			return validationError(f+".kind", "must be one of person, team_pair, team or league", ErrInvalidConfig)
		}
		for j, l := range r.Competitions {
			if !l.Valid() {
				return validationError(fmt.Sprintf("%s.competitions[%d]", f, j), "must be one of NFL, NCAA, CFL or UFL", ErrInvalidCompetition)
			}
		}
		// Taxonomy reference checks: the rule must name a canonical event and
		// be compatible with its definition (ticket #10).
		ev, ok := taxonomy.LookupEvent(r.ID)
		if !ok {
			return validationError(f+".id", "unknown canonical event id "+r.ID+" (event taxonomy v"+taxonomy.Version+"); rules must reference canonical event ids", ErrUnknownTaxonomy)
		}
		if r.Category != ev.Family {
			return validationError(f+".category", "must be the canonical family "+ev.Family+" for event "+r.ID+" (got "+r.Category+")", ErrIncompatibleTaxonomy)
		}
		kind := r.Kind
		if kind == "" {
			kind = taxonomy.KindPerson
		}
		if kind != ev.Kind {
			return validationError(f+".kind", "must be "+ev.Kind+" for canonical event "+r.ID+" (got "+kind+")", ErrIncompatibleTaxonomy)
		}
		if r.CrossLeague && !ev.CrossLeague {
			return validationError(f+".cross_league", "event "+r.ID+" is not defined as a cross-league event", ErrIncompatibleTaxonomy)
		}
		for j, l := range r.Competitions {
			if len(ev.Competitions) == 0 {
				continue
			}
			allowed := false
			for _, e := range ev.Competitions {
				if e == l {
					allowed = true
					break
				}
			}
			if !allowed {
				return validationError(fmt.Sprintf("%s.competitions[%d]", f, j), "event "+r.ID+" is not defined for competition "+string(l)+" (defined for "+joinCompetitions(ev.Competitions)+")", ErrIncompatibleTaxonomy)
			}
		}
	}
	for i, role := range c.Roles {
		if strings.TrimSpace(role) == "" {
			return validationError(fmt.Sprintf("roles[%d]", i), "must not be empty or whitespace-only", ErrInvalidConfig)
		}
		if _, ok := taxonomy.LookupRole(role); !ok {
			return validationError(fmt.Sprintf("roles[%d]", i), "not a canonical taxonomy role: "+role+" (event taxonomy v"+taxonomy.Version+")", ErrUnknownTaxonomy)
		}
	}
	return nil
}

func joinCompetitions(cs []domain.Competition) string {
	parts := make([]string, 0, len(cs))
	for _, c := range cs {
		parts = append(parts, string(c))
	}
	return strings.Join(parts, ", ")
}

// ValidateEvent checks one structured event against the event taxonomy
// (ticket #10): the competition, status and action must be canonical, the
// category and kind must match the canonical event, the article
// competition must be one the event is defined for (cross-league events are
// the only ones allowed to carry a different article competition), and the
// event's required identity attributes must be present.
func ValidateEvent(v domain.Event) error {
	if !v.Competition.Valid() {
		return validationError("competition", "must be one of NFL, NCAA, CFL or UFL", ErrInvalidCompetition)
	}
	if !v.Status.Valid() {
		return validationError("status", "must be one of asserted, planned, rumored, negated, denied, canceled or corrected (got "+string(v.Status)+")", ErrUnknownTaxonomy)
	}
	ev, ok := taxonomy.LookupEvent(v.Action)
	if !ok {
		return validationError("action", "unknown canonical event id "+v.Action+" (event taxonomy v"+taxonomy.Version+")", ErrUnknownTaxonomy)
	}
	if v.Category != "" && v.Category != ev.Family {
		return validationError("category", "must be the canonical family "+ev.Family+" for event "+v.Action+" (got "+v.Category+")", ErrIncompatibleTaxonomy)
	}
	kind := v.Kind
	if kind == "" {
		kind = taxonomy.KindPerson
	}
	if kind != ev.Kind {
		return validationError("kind", "must be "+ev.Kind+" for canonical event "+v.Action+" (got "+kind+")", ErrIncompatibleTaxonomy)
	}
	if v.ArticleCompetition != "" {
		if !v.ArticleCompetition.Valid() {
			return validationError("article_competition", "must be one of NFL, NCAA, CFL or UFL", ErrInvalidCompetition)
		}
		if len(ev.Competitions) > 0 && !containsCompetition(ev.Competitions, v.ArticleCompetition) {
			return validationError("article_competition", "event "+v.Action+" is not defined for competition "+string(v.ArticleCompetition), ErrIncompatibleTaxonomy)
		}
		if !ev.CrossLeague && v.ArticleCompetition != v.Competition {
			return validationError("article_competition", "event "+v.Action+" is not a cross-league event and must carry the action competition", ErrIncompatibleTaxonomy)
		}
	}
	for _, a := range ev.Required {
		switch a {
		case taxonomy.AttrTeam:
			if v.Team == "" {
				return validationError("team", "is required for event "+v.Action, ErrInvalidConfig)
			}
		case taxonomy.AttrOrigin:
			if v.Origin == "" {
				return validationError("origin", "is required for event "+v.Action, ErrInvalidConfig)
			}
		case taxonomy.AttrOpponent:
			if v.Opponent == "" {
				return validationError("opponent", "is required for event "+v.Action, ErrInvalidConfig)
			}
		case taxonomy.AttrPerson:
			if v.Person == nil || v.Person.Key == "" {
				return validationError("person", "is required for event "+v.Action, ErrInvalidConfig)
			}
		case taxonomy.AttrEventDate:
			if v.EventDate == "" {
				return validationError("event_date", "is required for event "+v.Action, ErrInvalidConfig)
			}
		case taxonomy.AttrSeason:
			if v.Season == "" {
				return validationError("season", "is required for event "+v.Action, ErrInvalidConfig)
			}
		case taxonomy.AttrGameID:
			if v.GameID == "" {
				return validationError("game_id", "is required for event "+v.Action, ErrInvalidConfig)
			}
		case taxonomy.AttrDraftYear:
			if v.DraftYear == "" {
				return validationError("draft_year", "is required for event "+v.Action, ErrInvalidConfig)
			}
		case taxonomy.AttrDraftRound:
			if v.DraftRound == 0 {
				return validationError("draft_round", "is required for event "+v.Action, ErrInvalidConfig)
			}
		case taxonomy.AttrDraftPick:
			if v.DraftPick == 0 {
				return validationError("draft_pick", "is required for event "+v.Action, ErrInvalidConfig)
			}
		case taxonomy.AttrAward:
			if v.Award == "" {
				return validationError("award", "is required for event "+v.Action, ErrInvalidConfig)
			}
		case taxonomy.AttrSanction:
			if v.Sanction == "" {
				return validationError("sanction", "is required for event "+v.Action, ErrInvalidConfig)
			}
		case taxonomy.AttrRuleID:
			if v.RuleID == "" {
				return validationError("rule_id", "is required for event "+v.Action, ErrInvalidConfig)
			}
		}
	}
	return nil
}

func containsCompetition(cs []domain.Competition, c domain.Competition) bool {
	for _, e := range cs {
		if e == c {
			return true
		}
	}
	return false
}

// AliasConflict names one alias that resolves to more than one team inside
// the same competition: a mention of that alias in an article of that
// competition is ambiguous, so the extractor resolves it to nothing rather
// than guessing. Cross-competition collisions (e.g. "Lions" in NFL, CFL and
// NCAA) are not conflicts: the article's declared competition disambiguates.
type AliasConflict struct {
	Alias       string             `json:"alias"`
	Competition domain.Competition `json:"competition"`
	Teams       []string           `json:"teams"` // team ids, in catalogue order
}

// AmbiguousAliases reports the same-competition alias collisions in a team
// list, deterministically sorted by competition and alias. It is an audit
// function: callers may log or surface the report, while the extractor
// enforces the conservative resolution behavior at run time.
func AmbiguousAliases(teams []domain.Team) []AliasConflict {
	m := map[domain.Competition]map[string][]string{}
	for _, t := range teams {
		set := map[string]bool{}
		for _, a := range append([]string{t.Name}, t.Aliases...) {
			k := normalization.Norm(a)
			if k == "" {
				continue
			}
			if set[k] {
				continue
			}
			set[k] = true
			if m[t.Competition] == nil {
				m[t.Competition] = map[string][]string{}
			}
			m[t.Competition][k] = append(m[t.Competition][k], t.ID)
		}
	}
	var out []AliasConflict
	for _, comp := range []domain.Competition{domain.NFL, domain.NCAA, domain.CFL, domain.UFL} {
		keys := make([]string, 0, len(m[comp]))
		for k := range m[comp] {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if ids := m[comp][k]; len(ids) > 1 {
				out = append(out, AliasConflict{Alias: k, Competition: comp, Teams: ids})
			}
		}
	}
	return out
}

// validateLimits checks the declared work bounds (ticket #36). Zero means
// "use the shipped default" and is accepted; a negative limit is a
// configuration error, because it would either disable the bound or be
// silently replaced by it.
func validateLimits(l domain.Limits) error {
	for _, f := range []struct {
		name  string
		value int
	}{
		{"max_field_bytes", l.MaxFieldBytes},
		{"max_article_bytes", l.MaxArticleBytes},
		{"max_events", l.MaxEvents},
		{"max_batch_articles", l.MaxBatchArticles},
		{"max_candidates", l.MaxCandidates},
		{"max_diagnostics", l.MaxDiagnostics},
	} {
		if f.value < 0 {
			return validationError("limits."+f.name,
				"must not be negative (0 uses the shipped default of the same policy)", ErrInvalidConfig)
		}
	}
	return nil
}
