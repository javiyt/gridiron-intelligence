// Package taxonomy defines the versioned American football event taxonomy
// (ticket #10, ARCHITECTURE.md, A5): the canonical event families, the
// canonical event ids, the participant roles, the required and optional
// identity attributes and the valid linguistic statuses. The taxonomy data
// is the embedded JSON catalogue taxonomy.json (the same convention as
// internal/catalog: static configuration shipped in the build through the
// Go embed directive, loaded once at init and validated fail-closed). Configuration
// rules and structured events must reference the taxonomy; unknown or
// incompatible references are rejected at the validation boundary.
package taxonomy

import (
	"embed"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

//go:embed taxonomy.json
var data embed.FS

// Rule and event kinds: the structure of the participants an event carries.
const (
	KindPerson   = "person"    // one or more discovered person mentions
	KindTeamPair = "team_pair" // an actor team against an opponent team
	KindTeam     = "team"      // a single team
	KindLeague   = "league"    // competition-wide, no team
)

// Identity attribute names that an event can carry. Required and Optional
// lists on Event reference these constants. The first five are the
// participant/team attributes; the rest are the family-specific identity
// fields of ticket #21 (games, draft picks, awards, discipline and rule
// changes).
const (
	AttrTeam       = "team"
	AttrOrigin     = "origin"
	AttrOpponent   = "opponent"
	AttrPerson     = "person"
	AttrEventDate  = "event_date"
	AttrSeason     = "season"
	AttrGameID     = "game_id"
	AttrDraftYear  = "draft_year"
	AttrDraftRound = "draft_round"
	AttrDraftPick  = "draft_pick"
	AttrAward      = "award"
	AttrSanction   = "sanction"
	AttrRuleID     = "rule_id"
)

// Family is one event family (category) of the taxonomy. A family groups
// related canonical events; every event belongs to exactly one family.
type Family struct {
	ID          string `json:"id"` // canonical snake_case family id (Event.Category / Rule.Category)
	Name        string `json:"name"`
	Description string `json:"description"`
}

// Role is one canonical participant role. ID is the canonical snake_case
// identifier; Aliases are the text forms recognized in article spans
// (case-insensitive, punctuation-insensitive).
type Role struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Aliases []string `json:"aliases,omitempty"`
}

// Event is one canonical event of the taxonomy. ID is the canonical event
// id (Rule.ID / Event.Action). Competitions lists the article competitions
// the event is defined for (empty means all supported competitions);
// CrossLeague marks events whose canonical action competition may differ
// from the article competition (e.g. an NFL draft declaration reported in
// an NCAA article).
type Event struct {
	ID           string               `json:"id"`
	Family       string               `json:"family"`
	Kind         string               `json:"kind"`
	Roles        []string             `json:"roles,omitempty"` // participant role ids; empty for team/league events
	Required     []string             `json:"required"`        // attribute names that must be present
	Optional     []string             `json:"optional"`        // attribute names that may be present
	Competitions []domain.Competition `json:"competitions,omitempty"`
	CrossLeague  bool                 `json:"cross_league,omitempty"`
}

// Taxonomy is one versioned snapshot of the taxonomy: version, families,
// canonical events, roles and valid statuses.
type Taxonomy struct {
	Version  string          `json:"version"`
	Statuses []domain.Status `json:"statuses"`
	Families []Family        `json:"families"`
	Roles    []Role          `json:"roles"`
	Events   []Event         `json:"events"`
}

var tax Taxonomy

// Version is the semantic version of the event taxonomy shipped in this
// build. Bump the minor component in taxonomy.json when canonical events,
// families or roles are added, and the major component when a definition
// changes meaning.
var Version string

func init() {
	b, err := data.ReadFile("taxonomy.json")
	if err != nil {
		panic("taxonomy: embedded taxonomy.json is missing: " + err.Error())
	}
	parsed, err := Load(b)
	if err != nil {
		panic("taxonomy: embedded taxonomy.json is invalid: " + err.Error())
	}
	tax = parsed
	Version = parsed.Version
}

// Load parses and validates one taxonomy document. The validation is
// fail-closed: a malformed document, a duplicate id, an unknown family,
// role or attribute reference, an invalid kind or competition, or a
// non-canonical status is an error, never a silent skip.
func Load(b []byte) (Taxonomy, error) {
	var t Taxonomy
	if err := json.Unmarshal(b, &t); err != nil {
		return Taxonomy{}, fmt.Errorf("malformed JSON: %w", err)
	}
	if !strings.Contains(t.Version, ".") {
		return Taxonomy{}, fmt.Errorf("version is required (semver)")
	}
	want := []domain.Status{domain.Asserted, domain.Planned, domain.Rumored, domain.Negated, domain.Denied, domain.Canceled, domain.Corrected}
	if len(t.Statuses) != len(want) {
		return Taxonomy{}, fmt.Errorf("statuses must be exactly %v", want)
	}
	for i, s := range t.Statuses {
		found := false
		for _, w := range want {
			if s == w {
				found = true
				break
			}
		}
		if !found {
			return Taxonomy{}, fmt.Errorf("statuses[%d]: %q is not a canonical status", i, s)
		}
	}
	if len(t.Families) == 0 {
		return Taxonomy{}, fmt.Errorf("families is required and must not be empty")
	}
	famIDs := map[string]bool{}
	for i, f := range t.Families {
		fld := fmt.Sprintf("families[%d]", i)
		if strings.TrimSpace(f.ID) == "" {
			return Taxonomy{}, fmt.Errorf("%s.id: is required", fld)
		}
		if strings.TrimSpace(f.Name) == "" {
			return Taxonomy{}, fmt.Errorf("%s.name: is required", fld)
		}
		if famIDs[f.ID] {
			return Taxonomy{}, fmt.Errorf("%s.id: duplicate family id %s", fld, f.ID)
		}
		famIDs[f.ID] = true
	}
	if len(t.Roles) == 0 {
		return Taxonomy{}, fmt.Errorf("roles is required and must not be empty")
	}
	roleIDs := map[string]bool{}
	for i, r := range t.Roles {
		fld := fmt.Sprintf("roles[%d]", i)
		if strings.TrimSpace(r.ID) == "" {
			return Taxonomy{}, fmt.Errorf("%s.id: is required", fld)
		}
		if roleIDs[r.ID] {
			return Taxonomy{}, fmt.Errorf("%s.id: duplicate role id %s", fld, r.ID)
		}
		roleIDs[r.ID] = true
		seen := map[string]bool{normRole(r.ID): true}
		for j, a := range r.Aliases {
			k := normRole(a)
			if k == "" {
				return Taxonomy{}, fmt.Errorf("%s.aliases[%d]: must not be empty", fld, j)
			}
			if seen[k] {
				return Taxonomy{}, fmt.Errorf("%s.aliases[%d]: duplicate of the role id or another alias", fld, j)
			}
			seen[k] = true
		}
	}
	if len(t.Events) == 0 {
		return Taxonomy{}, fmt.Errorf("events is required and must not be empty")
	}
	eventIDs := map[string]bool{}
	for i, e := range t.Events {
		fld := fmt.Sprintf("events[%d]", i)
		if strings.TrimSpace(e.ID) == "" {
			return Taxonomy{}, fmt.Errorf("%s.id: is required", fld)
		}
		if eventIDs[e.ID] {
			return Taxonomy{}, fmt.Errorf("%s.id: duplicate event id %s", fld, e.ID)
		}
		eventIDs[e.ID] = true
		if !famIDs[e.Family] {
			return Taxonomy{}, fmt.Errorf("%s.family: unknown family %s", fld, e.Family)
		}
		switch e.Kind {
		case KindPerson, KindTeamPair, KindTeam, KindLeague:
		default:
			return Taxonomy{}, fmt.Errorf("%s.kind: must be one of person, team_pair, team or league (got %q)", fld, e.Kind)
		}
		seenAttr := map[string]bool{}
		for _, a := range append(append([]string(nil), e.Required...), e.Optional...) {
			switch a {
			case AttrTeam, AttrOrigin, AttrOpponent, AttrPerson, AttrEventDate,
				AttrSeason, AttrGameID, AttrDraftYear, AttrDraftRound, AttrDraftPick,
				AttrAward, AttrSanction, AttrRuleID:
			default:
				return Taxonomy{}, fmt.Errorf("%s: unknown attribute %q", fld, a)
			}
			if seenAttr[a] {
				return Taxonomy{}, fmt.Errorf("%s: attribute %q listed in both required and optional", fld, a)
			}
			seenAttr[a] = true
		}
		seenRole := map[string]bool{}
		for _, r := range e.Roles {
			if !roleIDs[r] {
				return Taxonomy{}, fmt.Errorf("%s.roles: unknown role id %s", fld, r)
			}
			if seenRole[r] {
				return Taxonomy{}, fmt.Errorf("%s.roles: role %s listed twice", fld, r)
			}
			seenRole[r] = true
		}
		seenComp := map[domain.Competition]bool{}
		for _, c := range e.Competitions {
			if !c.Valid() {
				return Taxonomy{}, fmt.Errorf("%s.competitions: %q is not a supported competition", fld, c)
			}
			if seenComp[c] {
				return Taxonomy{}, fmt.Errorf("%s.competitions: %s listed twice", fld, c)
			}
			seenComp[c] = true
		}
	}
	return t, nil
}

// Current returns a fresh snapshot of the shipped taxonomy. Slices are
// copies; treat the values as read-only.
func Current() Taxonomy {
	t := Taxonomy{Version: tax.Version}
	t.Families = make([]Family, len(tax.Families))
	copy(t.Families, tax.Families)
	t.Events = make([]Event, len(tax.Events))
	for i, e := range tax.Events {
		e.Roles = append([]string(nil), e.Roles...)
		e.Required = append([]string(nil), e.Required...)
		e.Optional = append([]string(nil), e.Optional...)
		e.Competitions = append([]domain.Competition(nil), e.Competitions...)
		t.Events[i] = e
	}
	t.Roles = make([]Role, len(tax.Roles))
	for i, r := range tax.Roles {
		r.Aliases = append([]string(nil), r.Aliases...)
		t.Roles[i] = r
	}
	t.Statuses = append([]domain.Status(nil), tax.Statuses...)
	return t
}

// LookupEvent looks up one canonical event by id.
func LookupEvent(id string) (Event, bool) {
	for _, e := range tax.Events {
		if e.ID == id {
			return e, true
		}
	}
	return Event{}, false
}

// LookupFamily looks up one family by id.
func LookupFamily(id string) (Family, bool) {
	for _, f := range tax.Families {
		if f.ID == id {
			return f, true
		}
	}
	return Family{}, false
}

// normRole case-folds and strips non-alphanumerics so that "Head Coach",
// "head-coach" and "headcoach" all match the same canonical role.
func normRole(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// LookupRole resolves a configured or observed role form to its canonical
// role, matching the canonical id or any alias case-insensitively and
// ignoring punctuation ("QB" -> quarterback, "running back" -> running_back).
func LookupRole(form string) (Role, bool) {
	k := normRole(form)
	for _, r := range tax.Roles {
		if normRole(r.ID) == k {
			return r, true
		}
		for _, a := range r.Aliases {
			if normRole(a) == k {
				return r, true
			}
		}
	}
	return Role{}, false
}

// Status reports whether the status is one of the canonical taxonomy
// statuses (asserted, planned, rumored, negated, denied, canceled,
// corrected).
func Status(s domain.Status) bool {
	for _, v := range tax.Statuses {
		if v == s {
			return true
		}
	}
	return false
}
