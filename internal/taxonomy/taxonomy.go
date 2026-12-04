// Package taxonomy defines the versioned American football event taxonomy
// (ticket #10, ARCHITECTURE.md, A4): the canonical event families, the
// canonical event ids, the participant roles, the required and optional
// identity attributes and the valid linguistic statuses. The taxonomy is a
// static, deterministic registry versioned with the build; configuration
// rules and structured events must reference it, and unknown or
// incompatible references are rejected at the validation boundary.
package taxonomy

import (
	"strings"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

// Version is the semantic version of the event taxonomy shipped in this
// build. Bump the minor component when canonical events, families or roles
// are added, and the major component when a definition changes meaning.
const Version = "1.0.0"

// Rule and event kinds: the structure of the participants an event carries.
const (
	KindPerson   = "person"    // one or more discovered person mentions
	KindTeamPair = "team_pair" // an actor team against an opponent team
	KindTeam     = "team"      // a single team
	KindLeague   = "league"    // competition-wide, no team
)

// Identity attribute names that an event can carry. Required and Optional
// lists on Event reference these constants.
const (
	AttrTeam      = "team"
	AttrOrigin    = "origin"
	AttrOpponent  = "opponent"
	AttrPerson    = "person"
	AttrEventDate = "event_date"
)

// Family is one event family (category) of the taxonomy. A family groups
// related canonical events; every event belongs to exactly one family.
type Family struct {
	ID          string // canonical snake_case family id (Event.Category / Rule.Category)
	Name        string // human display name
	Description string
}

// Role is one canonical participant role. ID is the canonical snake_case
// identifier; Aliases are the text forms recognized in article spans
// (case-insensitive, punctuation-insensitive).
type Role struct {
	ID      string
	Name    string
	Aliases []string
}

// Event is one canonical event of the taxonomy. ID is the canonical event
// id (Rule.ID / Event.Action). Competitions lists the article competitions
// the event is defined for (empty means all supported competitions);
// CrossLeague marks events whose canonical action competition may differ
// from the article competition (e.g. an NFL draft declaration reported in
// an NCAA article).
type Event struct {
	ID           string
	Family       string
	Kind         string
	Roles        []string // participant role ids; empty for team/league events
	Required     []string // attribute names that must be present
	Optional     []string // attribute names that may be present
	Competitions []domain.Competition
	CrossLeague  bool
}

// Taxonomy is one versioned snapshot of the taxonomy: families, canonical
// events, roles and valid statuses. Current returns a fresh copy; treat
// the returned values as read-only.
type Taxonomy struct {
	Version  string
	Families []Family
	Events   []Event
	Roles    []Role
	Statuses []domain.Status
}

var families = []Family{
	{ID: "roster_transaction", Name: "Roster transactions", Description: "Roster moves: signing, releasing, waiving, claiming, elevating and cutting players."},
	{ID: "injury", Name: "Injuries", Description: "Injury availability rulings: ruled out or in and returns from injury."},
	{ID: "injury_transaction", Name: "Injury designations", Description: "Injury roster designations: placement on and activation from injured reserve or PUP lists."},
	{ID: "contract", Name: "Contracts", Description: "Contract transactions: extensions, tenders and reported terms."},
	{ID: "trade", Name: "Trades", Description: "Player trades between teams, including cross-league moves."},
	{ID: "coaching", Name: "Coaching", Description: "Coaching and staff transactions: hires, firings, resignations and promotions."},
	{ID: "game", Name: "Games", Description: "Game results between two teams."},
	{ID: "draft", Name: "Draft", Description: "Draft declarations, selections and undrafted free-agent signings."},
	{ID: "tryout", Name: "Tryouts", Description: "Player tryout and workout sessions."},
	{ID: "practice", Name: "Practice", Description: "Practice participation and return to practice."},
	{ID: "discipline", Name: "Discipline", Description: "Disciplinary actions: suspensions, fines and bans."},
	{ID: "recruiting", Name: "Recruiting", Description: "NCAA recruiting commitments and de-commitments."},
	{ID: "transfer_portal", Name: "Transfer portal", Description: "NCAA transfer portal entries and exits."},
	{ID: "retirement", Name: "Retirement", Description: "Player retirement announcements."},
	{ID: "league_transaction", Name: "League transactions", Description: "League-specific administrative transactions such as negotiation lists and roster exemptions."},
}

var roles = []Role{
	{ID: "quarterback", Name: "Quarterback", Aliases: []string{"QB", "Q"}},
	{ID: "running_back", Name: "Running back", Aliases: []string{"RB"}},
	{ID: "fullback", Name: "Fullback", Aliases: []string{"FB"}},
	{ID: "wide_receiver", Name: "Wide receiver", Aliases: []string{"WR"}},
	{ID: "tight_end", Name: "Tight end", Aliases: []string{"TE"}},
	{ID: "offensive_lineman", Name: "Offensive lineman", Aliases: []string{"OL", "offensive lineman"}},
	{ID: "offensive_tackle", Name: "Offensive tackle", Aliases: []string{"T", "OT", "offensive tackle"}},
	{ID: "offensive_guard", Name: "Offensive guard", Aliases: []string{"G", "OG", "guard"}},
	{ID: "center", Name: "Center", Aliases: []string{"C", "center"}},
	{ID: "defensive_lineman", Name: "Defensive lineman", Aliases: []string{"DL"}},
	{ID: "defensive_tackle", Name: "Defensive tackle", Aliases: []string{"DT", "defensive tackle"}},
	{ID: "defensive_end", Name: "Defensive end", Aliases: []string{"DE", "defensive end"}},
	{ID: "edge_rusher", Name: "Edge rusher", Aliases: []string{"EDGE"}},
	{ID: "linebacker", Name: "Linebacker", Aliases: []string{"LB", "linebacker"}},
	{ID: "inside_linebacker", Name: "Inside linebacker", Aliases: []string{"ILB"}},
	{ID: "outside_linebacker", Name: "Outside linebacker", Aliases: []string{"OLB"}},
	{ID: "cornerback", Name: "Cornerback", Aliases: []string{"CB", "cornerback"}},
	{ID: "defensive_back", Name: "Defensive back", Aliases: []string{"DB"}},
	{ID: "safety", Name: "Safety", Aliases: []string{"S", "safety"}},
	{ID: "free_safety", Name: "Free safety", Aliases: []string{"FS"}},
	{ID: "strong_safety", Name: "Strong safety", Aliases: []string{"SS"}},
	{ID: "kicker", Name: "Kicker", Aliases: []string{"K", "kicker"}},
	{ID: "punter", Name: "Punter", Aliases: []string{"P", "punter"}},
	{ID: "long_snapper", Name: "Long snapper", Aliases: []string{"LS"}},
	{ID: "head_coach", Name: "Head coach", Aliases: []string{"head coach"}},
	{ID: "offensive_coordinator", Name: "Offensive coordinator", Aliases: []string{"offensive coordinator"}},
	{ID: "defensive_coordinator", Name: "Defensive coordinator", Aliases: []string{"defensive coordinator"}},
	{ID: "special_teams_coordinator", Name: "Special teams coordinator", Aliases: []string{"special teams coordinator"}},
	{ID: "general_manager", Name: "General manager", Aliases: []string{"general manager"}},
	{ID: "coach", Name: "Coach", Aliases: []string{"coach"}},
}

var playerRoleIDs = []string{
	"quarterback", "running_back", "fullback", "wide_receiver", "tight_end",
	"offensive_lineman", "offensive_tackle", "offensive_guard", "center",
	"defensive_lineman", "defensive_tackle", "defensive_end", "edge_rusher",
	"linebacker", "inside_linebacker", "outside_linebacker", "cornerback",
	"defensive_back", "safety", "free_safety", "strong_safety",
	"kicker", "punter", "long_snapper",
}

var staffRoleIDs = []string{
	"head_coach", "offensive_coordinator", "defensive_coordinator",
	"special_teams_coordinator", "general_manager", "coach",
}

func allRoleIDs() []string {
	out := make([]string, 0, len(playerRoleIDs)+len(staffRoleIDs))
	out = append(out, playerRoleIDs...)
	out = append(out, staffRoleIDs...)
	return out
}

var events = []Event{
	// roster_transaction
	{ID: "signed", Family: "roster_transaction", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrOrigin, AttrOpponent, AttrEventDate}, CrossLeague: true},
	{ID: "released", Family: "roster_transaction", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}},
	{ID: "waived", Family: "roster_transaction", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}},
	{ID: "claimed", Family: "roster_transaction", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrOrigin, AttrEventDate}},
	{ID: "elevated", Family: "roster_transaction", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrOrigin, AttrEventDate}},
	{ID: "cut", Family: "roster_transaction", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}},

	// injury
	{ID: "ruled_out", Family: "injury", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}},
	{ID: "ruled_in", Family: "injury", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}},
	{ID: "return_from_injury", Family: "injury", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}},

	// injury_transaction
	{ID: "placed_on_ir", Family: "injury_transaction", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}},
	{ID: "activated_from_ir", Family: "injury_transaction", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrOrigin, AttrEventDate}},
	{ID: "placed_on_pup", Family: "injury_transaction", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}, Competitions: []domain.Competition{domain.NFL}},

	// contract
	{ID: "contract_extension", Family: "contract", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}},
	{ID: "contract_tender", Family: "contract", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}, Competitions: []domain.Competition{domain.NFL}},

	// trade
	{ID: "traded", Family: "trade", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrOrigin, AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}, CrossLeague: true},

	// coaching
	{ID: "hired", Family: "coaching", Kind: KindPerson, Roles: allRoleIDs(), Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrOrigin, AttrEventDate}, CrossLeague: true},
	{ID: "fired", Family: "coaching", Kind: KindPerson, Roles: staffRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}},
	{ID: "resigned", Family: "coaching", Kind: KindPerson, Roles: staffRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}},
	{ID: "promoted", Family: "coaching", Kind: KindPerson, Roles: staffRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrOrigin, AttrEventDate}},

	// game
	{ID: "game_win", Family: "game", Kind: KindTeamPair, Required: []string{AttrTeam, AttrOpponent}, Optional: []string{AttrEventDate}},
	{ID: "game_loss", Family: "game", Kind: KindTeamPair, Required: []string{AttrTeam, AttrOpponent}, Optional: []string{AttrEventDate}},

	// draft
	{ID: "draft_declared", Family: "draft", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrPerson}, Optional: []string{AttrTeam, AttrEventDate}, CrossLeague: true},
	{ID: "draft_selected", Family: "draft", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}, CrossLeague: true},
	{ID: "undrafted_free_agent", Family: "draft", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrPerson}, Optional: []string{AttrTeam, AttrEventDate}},

	// tryout
	{ID: "tryout", Family: "tryout", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}},

	// practice
	{ID: "practice_absence", Family: "practice", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}},
	{ID: "practice_return", Family: "practice", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}},

	// discipline
	{ID: "suspended", Family: "discipline", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}},
	{ID: "fined", Family: "discipline", Kind: KindPerson, Roles: allRoleIDs(), Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}},
	{ID: "banned", Family: "discipline", Kind: KindPerson, Roles: allRoleIDs(), Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}},

	// recruiting
	{ID: "committed", Family: "recruiting", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}, Competitions: []domain.Competition{domain.NCAA}},
	{ID: "decommitted", Family: "recruiting", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}, Competitions: []domain.Competition{domain.NCAA}},

	// transfer_portal
	{ID: "transfer_portal_entered", Family: "transfer_portal", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrPerson}, Optional: []string{AttrTeam, AttrEventDate}, Competitions: []domain.Competition{domain.NCAA}},
	{ID: "transfer_portal_exited", Family: "transfer_portal", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrPerson}, Optional: []string{AttrTeam, AttrEventDate}, Competitions: []domain.Competition{domain.NCAA}},

	// retirement
	{ID: "retired", Family: "retirement", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrPerson}, Optional: []string{AttrTeam, AttrEventDate}},

	// league_transaction
	{ID: "negotiation_list_added", Family: "league_transaction", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}, Competitions: []domain.Competition{domain.CFL}},
	{ID: "roster_exempted", Family: "league_transaction", Kind: KindPerson, Roles: playerRoleIDs, Required: []string{AttrTeam, AttrPerson}, Optional: []string{AttrEventDate}, Competitions: []domain.Competition{domain.NFL}},
}

var statuses = []domain.Status{domain.Asserted, domain.Planned, domain.Rumored, domain.Negated}

// Current returns a fresh snapshot of the shipped taxonomy. Slices are
// copies; treat the values as read-only.
func Current() Taxonomy {
	t := Taxonomy{Version: Version}
	t.Families = make([]Family, len(families))
	copy(t.Families, families)
	t.Events = make([]Event, len(events))
	for i, e := range events {
		e.Roles = append([]string(nil), e.Roles...)
		e.Required = append([]string(nil), e.Required...)
		e.Optional = append([]string(nil), e.Optional...)
		e.Competitions = append([]domain.Competition(nil), e.Competitions...)
		t.Events[i] = e
	}
	t.Roles = make([]Role, len(roles))
	for i, r := range roles {
		r.Aliases = append([]string(nil), r.Aliases...)
		t.Roles[i] = r
	}
	t.Statuses = append([]domain.Status(nil), statuses...)
	return t
}

// LookupEvent looks up one canonical event by id.
func LookupEvent(id string) (Event, bool) {
	for _, e := range events {
		if e.ID == id {
			return e, true
		}
	}
	return Event{}, false
}

// LookupFamily looks up one family by id.
func LookupFamily(id string) (Family, bool) {
	for _, f := range families {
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

// LookupRole resolves a configured or observed role form to its canonical role,
// matching the canonical id or any alias case-insensitively and ignoring
// punctuation ("QB" -> quarterback, "running back" -> running_back).
func LookupRole(form string) (Role, bool) {
	k := normRole(form)
	for _, r := range roles {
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
// statuses (asserted, planned, rumored, negated).
func Status(s domain.Status) bool {
	for _, v := range statuses {
		if v == s {
			return true
		}
	}
	return false
}
