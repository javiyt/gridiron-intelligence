package domain

import (
	"strconv"
	"strings"
	"time"

	"github.com/javiyt/gridiron-intelligence/internal/diagnostics"
)

// Status is the linguistic status of a reported action within its clause
// scope (ticket #22). Asserted is a property of the reporting language, not
// independent verification of the fact.
type Status string

const (
	Asserted  Status = "asserted"  // Text reports the action as having occurred; not independent verification.
	Planned   Status = "planned"   // Conditional or future: will/may/might/could, expected to, plans to.
	Rumored   Status = "rumored"   // Attributed report without verification: reportedly, allegedly, sources say, rumored.
	Negated   Status = "negated"   // The action itself is negated: "was not waived", "did not sign".
	Denied    Status = "denied"    // A subject denies the reported claim; the claim's own wording is not negated.
	Canceled  Status = "canceled"  // A claimed transaction is canceled or voided.
	Corrected Status = "corrected" // An earlier report of the claim is corrected or retracted.
)

// Valid reports whether the status is one of the canonical taxonomy
// statuses (asserted, planned, rumored, negated, denied, canceled,
// corrected; internal/taxonomy).
func (s Status) Valid() bool {
	switch s {
	case Asserted, Planned, Rumored, Negated, Denied, Canceled, Corrected:
		return true
	}
	return false
}

// Evidence records where an event was found: the article field
// (title/description/content), the exact matched text, the rule id and
// the byte span of the match within the field's clause text. Start and
// End are byte offsets (start-inclusive, end-exclusive) such that
// clause[Start:End] == Text, where clause is the clause of the field the
// rule matched (segments of coordinated clauses are folded into their
// clause offset); both are zero when the span is untracked — serialized
// as explicit 0/0, exactly like Person.Start/End.
type Evidence struct {
	Field string `json:"field"`
	Text  string `json:"text"`
	Rule  string `json:"rule"`
	Start int    `json:"start"`
	End   int    `json:"end"`
}

// Uncertainty grades how confidently a discovered person span is a name
// rather than a role phrase, location or title-case boilerplate (ticket
// #14). Low is a plain name captured by an action pattern; medium adds a
// recognized role prefix or suffix; high marks spans where descriptive
// lead-in words ("Rookie", "Veteran") had to be stripped from the capture.
type Uncertainty string

const (
	UncertaintyLow    Uncertainty = "low"
	UncertaintyMedium Uncertainty = "medium"
	UncertaintyHigh   Uncertainty = "high"
)

// MentionRole is the grammatical/event role of one person mention within
// its clause (ticket #16): it links people to individual actions rather
// than to document-level mention frequency. Participant and actor mentions
// are event participants (they carry event identity). Source, speaker and
// author mentions are the journalists and reporters who attribute, quote
// or byline the article: they are recognized separately and never become
// affected players or coaches. Contextual mentions are historical or
// background references: they keep their evidence but are excluded from
// primary event identity (their events are never primary).
type MentionRole string

const (
	MentionRoleParticipant MentionRole = "participant" // Affected participant of the extracted action (object of a team action or passive subject).
	MentionRoleActor       MentionRole = "actor"       // Grammatical subject of an active action ("X retired", "X declared for the NFL draft").
	MentionRoleSource      MentionRole = "source"      // Attributed source: "... Adam Schefter reports", "according to Adam Schefter", "Reporter Adam Schefter ...".
	MentionRoleSpeaker     MentionRole = "speaker"     // Quoted speaker: "Jane Doe said ...".
	MentionRoleAuthor      MentionRole = "author"      // Byline: "By John Smith".
	MentionRoleContextual  MentionRole = "contextual"  // Historical or background reference, not the subject of the current action.
)

// Valid reports whether the mention role is one of the canonical roles
// (ticket #16); the empty role is valid only for synthesized persons.
func (r MentionRole) Valid() bool {
	switch r {
	case "", MentionRoleParticipant, MentionRoleActor, MentionRoleSource, MentionRoleSpeaker, MentionRoleAuthor, MentionRoleContextual:
		return true
	}
	return false
}

// Resolution is the document-local outcome of resolving one short person
// reference (surname-only, initials-only or surname+generation-suffix
// mention) against the full-name candidates of the same article (ticket
// #15). It is attached only to short references; full-name mentions carry
// no resolution. The source mention (Name/Key/Start/End) is never modified:
// Key and Name hold the resolved candidate and stay empty when the
// reference abstained, so no full name is ever fabricated.
type Resolution struct {
	Resolved bool   `json:"resolved"`
	Key      string `json:"key,omitempty"`  // normalized key of the resolved full-name candidate
	Name     string `json:"name,omitempty"` // display name of the resolved full-name candidate
	Reason   string `json:"reason"`         // explicit outcome code (Resolution* constants)
}

// Resolution reason codes (ticket #15).
const (
	ResolutionUniqueCandidate       = "unique_full_name_candidate"
	ResolutionNoFullNameCandidate   = "no_full_name_candidate"
	ResolutionNoCompatibleCandidate = "no_compatible_candidate"
	ResolutionMultipleCandidates    = "multiple_compatible_candidates"
)

// Person is a discovered person mention: a name found in text, not a
// roster lookup. Name is the original display text as found; Key is the
// normalized form used for event keying and matching. Start and End are
// byte offsets (start-inclusive, end-exclusive) of Name in the clause text
// of the field the extraction rule matched (segments of coordinated
// clauses are folded into their clause offset), so clause[Start:End]
// reproduces Name exactly; both are zero when the span is untracked
// (synthesized persons).
// Uncertainty is always set for discovered persons (UncertaintyLow for a
// plain name capture, UncertaintyMedium with a role, UncertaintyHigh when
// descriptors were stripped or for short references); it is the empty
// string on synthesized persons. Resolution records the document-local
// resolution outcome for short references (ticket #15); it is nil on
// full-name mentions and synthesized persons. MentionRole carries the
// per-clause grammatical/event role (ticket #16): participant or actor on
// event participants, contextual on historical/background references; it is
// the empty string on synthesized persons. Mentions classified as source,
// speaker or author never produce event variants (they are excluded from
// extraction, not emitted with a non-participant role).
type Person struct {
	Name        string      `json:"name"`
	Key         string      `json:"key"`
	Role        string      `json:"role,omitempty"`
	Uncertainty Uncertainty `json:"uncertainty,omitempty"`
	MentionRole MentionRole `json:"mention_role,omitempty"`
	Start       int         `json:"start"`
	End         int         `json:"end"`
	Resolution  *Resolution `json:"resolution,omitempty"`
}

// Event is one atomic structured news event extracted from an article.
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
	// Date is the resolved per-event date model (ticket #23): provenance,
	// precision, uncertainty, zone and the retrospective flag. Nil when no
	// date could be resolved from the supplied publication context.
	// EventDate is the day-level projection of Date for backward
	// compatibility.
	Date *EventDateInfo `json:"date,omitempty"`
	// Family-specific identity attributes (ticket #21). Every field is empty
	// when the text or consumer did not supply it: identity fields are never
	// fabricated, and an event with a missing required identity field is
	// abstained from extraction or rejected by ValidateEvent instead.
	Season      string     `json:"season,omitempty"`      // Documented 4-digit season year identified in the text.
	GameID      string     `json:"game_id,omitempty"`     // League-issued game identifier; alternative to EventDate for game results.
	DraftYear   string     `json:"draft_year,omitempty"`  // 4-digit draft year.
	DraftRound  int        `json:"draft_round,omitempty"` // Draft round (1-8), normalized from ordinal words.
	DraftPick   int        `json:"draft_pick,omitempty"`  // Overall draft pick number.
	Award       string     `json:"award,omitempty"`       // Award name/edition identifier (e.g. "AP MVP", "Heisman Trophy").
	Sanction    string     `json:"sanction,omitempty"`    // Discipline rule/policy identifier (e.g. "personal conduct policy").
	RuleID      string     `json:"rule_id,omitempty"`     // Rule-change identifier (e.g. "Rule 12.3.1", "no-huddle rule").
	PublishedAt time.Time  `json:"published_at"`
	Evidence    []Evidence `json:"evidence"`
	CrossLeague bool       `json:"cross_league,omitempty"`
	Kind        string     `json:"kind"`
	Primary     bool       `json:"primary"`
}

// idNum renders one optional numeric identity attribute for the event key:
// zero means "not present" and renders as the empty component.
func idNum(n int) string {
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n)
}

// EventKey is the stable deduplication and fingerprinting key of an event.
// It depends only on the event's structured attributes, so identical events
// extracted from different articles compare equal. The key is the fixed
// 16-slot serialization of the identity components, joined with "|" in this
// exact order: competition, action, team, opponent, origin, person key,
// status, event_date, season, game_id, draft_year, draft_round, draft_pick,
// award, sanction, rule_id (zero-valued optional components render as empty
// slots; the layout, not the content, separates them). The key itself is
// unversioned: the version rides the fingerprint preimage (FingerprintVersion
// in internal/matching, ARCHITECTURE.md B5). The family-specific identity
// attributes (ticket #21) are part of the key: the same two opponents on
// different dates are distinct games, and a draft selection with and without
// round/pick identity are distinct (non-exact vs exact).
func EventKey(v Event) string {
	p := ""
	if v.Person != nil {
		p = v.Person.Key
	}
	return strings.Join([]string{string(v.Competition), v.Action, v.Team, v.Opponent, v.Origin, p, string(v.Status), v.EventDate, v.Season, v.GameID, v.DraftYear, idNum(v.DraftRound), idNum(v.DraftPick), v.Award, v.Sanction, v.RuleID}, "|")
}

// Features is the extraction output for one article.
type Features struct {
	Article  Article  `json:"article"`
	Events   []Event  `json:"events"`
	Teams    []string `json:"teams"`
	Warnings []string `json:"warnings,omitempty"`
	// Diagnostics are the structured, machine-readable observations about
	// this extraction (ticket #37): ambiguous team aliases, references the
	// engine refused to resolve, missing dates and attributes. They never
	// carry source article text and they never change the events: a
	// diagnostic is evidence for review, not a decision. Empty result sets
	// serialize away, keeping existing golden output byte-identical.
	Diagnostics []diagnostics.Diagnostic `json:"diagnostics,omitempty"`
	// DiagnosticsDropped counts observations refused because the configured
	// diagnostic bound was reached. A non-zero value means Diagnostics is
	// incomplete; the engine never drops evidence silently.
	DiagnosticsDropped int `json:"diagnostics_dropped,omitempty"`
}
