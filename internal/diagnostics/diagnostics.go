// Package diagnostics provides the structured, machine-readable diagnostics
// the engine returns alongside its results (ticket #37).
//
// Two invariants define this package:
//
//   - Every diagnostic carries a stable, documented Code. Codes are part of
//     the public contract: they are never renumbered, reused for a different
//     meaning, or removed without a major version. Consumers switch on codes,
//     never on message text.
//   - A diagnostic never carries source article text. It carries identifiers
//     (team ids, rule ids), structural positions (field name, event index,
//     byte offsets into the field) and generated messages built only from
//     those. The library performs no logging and no I/O, so exporting
//     diagnostics, computing metrics from them or dropping them is entirely
//     the consumer's decision (ARCHITECTURE.md A9).
//
// Diagnostics are bounded: a Set stops recording after a configured number of
// entries and reports how many it dropped, so a pathological input cannot
// turn into unbounded diagnostic output.
package diagnostics

import (
	"sort"
	"strconv"
)

// Code is a stable diagnostic identifier. Every code the engine can emit is
// listed in this package and enumerated by Known; a test asserts that every
// code actually produced is one of them.
type Code string

// Severity qualifies a diagnostic. It never changes a result: a warning is
// evidence for review, not a decision.
type Severity string

const (
	// SeverityInfo marks a diagnostic that records a decision the engine
	// took deliberately (a kept-separate cluster, a recorded partial).
	SeverityInfo Severity = "info"
	// SeverityWarning marks input the engine declined to interpret
	// (an ambiguous alias, a missing attribute). The result stays valid.
	SeverityWarning Severity = "warning"
)

// Diagnostic codes emitted by the extraction pass.
const (
	// CodeAmbiguousTeamAlias reports a team mention whose alias matches
	// more than one team inside the article's declared competition. The
	// engine never guesses: the mention stays unassigned and no team id is
	// attached to the event. Candidate team ids are listed so a consumer can
	// see exactly what was not decided.
	CodeAmbiguousTeamAlias Code = "ambiguous_team_alias"

	// CodeTeamAliasSuppressed reports an alias-shaped span the engine
	// refused to read as a team because it is part of a validated person
	// name. This is the false-alias guard: a surname that spells a team
	// ("Malik Washington") is a person, never a team mention.
	CodeTeamAliasSuppressed Code = "team_alias_suppressed"

	// CodeUnresolvedTeamReference reports a rule that matched but whose
	// captured team, origin or opponent could not be resolved to a team in
	// the article's competition. No event is emitted: the engine fabricates
	// nothing rather than guessing a participant.
	CodeUnresolvedTeamReference Code = "unresolved_team_reference"

	// CodeMissingPerson reports a person rule that matched but whose
	// discovered span did not survive validation. No event is emitted.
	CodeMissingPerson Code = "missing_person"

	// CodeMissingEventDate reports an extracted event with no resolved
	// event date. The event stays (it is real evidence) but it is excluded
	// from strict fingerprints and never auto-matches an undated counterpart.
	CodeMissingEventDate Code = "missing_event_date"

	// CodeNoStructuredEvent reports an article from which no rule produced
	// an event.
	CodeNoStructuredEvent Code = "no_structured_event"

	// CodeRuleNotActivated reports a rule whose pattern matches the text but
	// that is not activated for the article's competition (the rule's
	// "competitions" list excludes it). This is the "incompatible
	// activation" case: the text looks like a placement or activation the
	// catalogue does not define for this league, so no event is emitted
	// rather than one invented.
	CodeRuleNotActivated Code = "rule_not_activated"
)

// Diagnostic codes emitted by the matching pass.
const (
	// CodeEventConflict reports one hard-conflict rule that fired between
	// two events, preventing them from pairing. Tag names the conflict rule
	// (the stable strings of ARCHITECTURE.md B5: "action", "team",
	// "person", "event_date", "identity", "time_window", ...). Textual
	// similarity can never override a conflict.
	CodeEventConflict Code = "event_conflict"

	// CodeCandidateWindowRejected reports a conflict caused by the
	// publication-time window (Tag "time_window"): the two events may describe
	// the same thing, but they were published too far apart in time to be the
	// same story without other evidence. It is emitted alongside any other
	// conflict that fired, because the tag list is the union of all of them.
	CodeCandidateWindowRejected Code = "candidate_window_rejected"

	// CodeNoCandidateEvents reports one side of a comparison having no
	// events at all, so there was nothing to pair.
	CodeNoCandidateEvents Code = "no_candidate_events"
)

// Diagnostic codes emitted by the clustering pass.
const (
	// CodeClusterMerged reports a cluster that merged more than one article
	// and the evidence that allowed the merge. It is the entry point for
	// investigating a false merge: the consumer sees which articles joined
	// and why, without re-deriving the decision.
	CodeClusterMerged Code = "cluster_merged"

	// CodePartialRelationship reports a partial (related or candidate)
	// relationship complete-link grouping deliberately kept separate. The
	// pair is evidence for review; it never merges stories.
	CodePartialRelationship Code = "partial_relationship"
)

// Diagnostic is one structured observation about an input, a decision or a
// piece of missing evidence. It never contains source article text.
type Diagnostic struct {
	// Code is the stable identifier a consumer switches on.
	Code Code `json:"code"`
	// Severity qualifies the diagnostic; it never changes a result.
	Severity Severity `json:"severity"`
	// Message is a generated, human-readable sentence built only from
	// identifiers, positions and counts. It never embeds article text and
	// is not part of the machine-readable contract.
	Message string `json:"message"`

	// ArticleID is the article the diagnostic is about, when it is about
	// one article rather than a comparison.
	ArticleID string `json:"article_id,omitempty"`
	// Field is the dotted path of the input part involved ("title",
	// "content", "events[3]", "batch", ...).
	Field string `json:"field,omitempty"`
	// Rule is the rule id whose activation produced the diagnostic.
	Rule string `json:"rule,omitempty"`
	// EventIndex is the position of the event within Features.Events. It is
	// always present: -1 means the diagnostic is not about one event, and 0
	// is a valid index (so it is never omitted).
	EventIndex int `json:"event_index"`
	// Tag is the stable sub-classification of the diagnostic: a conflict
	// rule name for CodeEventConflict, a decision for CodePartialRelationship.
	Tag string `json:"tag,omitempty"`
	// TeamID is the team id involved, when one is identified.
	TeamID string `json:"team_id,omitempty"`
	// CandidateTeamIDs lists the teams an ambiguous alias could have
	// resolved to, sorted. It names candidates, never the alias text.
	CandidateTeamIDs []string `json:"candidate_team_ids,omitempty"`
	// MemberIDs lists the article ids that joined a cluster.
	MemberIDs []string `json:"member_ids,omitempty"`
	// Start and End are byte offsets into Field locating the span the
	// diagnostic refers to. They are always present: -1 means the
	// diagnostic is not span-scoped, and 0 is a valid offset (so it is never
	// omitted). Offsets locate text the consumer already has; they never
	// carry it.
	Start int `json:"start"`
	End   int `json:"end"`
}

// Key is the identity of a diagnostic for deduplication: two structurally
// identical observations are one diagnostic.
func (d Diagnostic) Key() string {
	key := string(d.Code) + "|" + d.ArticleID + "|" + d.Field + "|" + d.Rule + "|" +
		d.Tag + "|" + d.TeamID + "|" + d.Message + "|" +
		strconv.Itoa(d.EventIndex) + "|" + strconv.Itoa(d.Start) + "|" + strconv.Itoa(d.End)
	for _, c := range d.CandidateTeamIDs {
		key += "|" + c
	}
	for _, m := range d.MemberIDs {
		key += "|" + m
	}
	return key
}

// Set collects diagnostics for one engine call. It is bounded, deduplicates
// structurally identical observations and records in the order they were
// produced, which is deterministic because the pipeline is.
//
// A Set is not safe for concurrent use; each engine call owns its own.
type Set struct {
	limit   int
	items   []Diagnostic
	seen    map[string]bool
	dropped int
}

// NewSet returns a bounded diagnostic sink. A non-positive limit means the
// shipped default bound; the bound is a ceiling on recorded entries, and the
// number of dropped entries stays observable through Dropped.
func NewSet(limit int) *Set {
	if limit <= 0 {
		limit = DefaultLimit
	}
	return &Set{limit: limit, seen: map[string]bool{}}
}

// DefaultLimit is the shipped number of diagnostics one engine call records
// before it starts dropping. It is far above the number a realistic article
// produces, and it keeps a pathological input from producing unbounded output.
const DefaultLimit = 64

// Add records one diagnostic, unless an identical one is already recorded or
// the bound is reached. Recording never fails and never panics: diagnostics
// are evidence, never a control-flow signal.
func (s *Set) Add(d Diagnostic) {
	if d.Code == "" {
		return
	}
	key := d.Key()
	if s.seen[key] {
		return
	}
	if len(s.items) >= s.limit {
		s.dropped++
		return
	}
	s.seen[key] = true
	s.items = append(s.items, d)
}

// Items returns the recorded diagnostics in production order. The result is a
// copy; mutating it cannot affect the Set.
func (s *Set) Items() []Diagnostic {
	if len(s.items) == 0 {
		return nil
	}
	out := make([]Diagnostic, len(s.items))
	copy(out, s.items)
	for i := range out {
		if c := out[i].CandidateTeamIDs; c != nil {
			out[i].CandidateTeamIDs = append([]string(nil), c...)
		}
		if m := out[i].MemberIDs; m != nil {
			out[i].MemberIDs = append([]string(nil), m...)
		}
	}
	return out
}

// Dropped reports how many diagnostics were refused because the bound was
// reached. A non-zero value means the recorded list is incomplete, which the
// consumer can surface without the engine ever dropping evidence silently.
func (s *Set) Dropped() int { return s.dropped }

// Len reports the number of recorded diagnostics.
func (s *Set) Len() int { return len(s.items) }

// Codes returns every diagnostic code this package defines, sorted. It is the
// documented registry: a release that emits a code outside this list is a
// contract break, which a test enforces. A consumer validates its code mapping
// against this list and reports anything it does not recognise rather than
// dropping it silently.
func Codes() []Code {
	out := []Code{
		CodeAmbiguousTeamAlias,
		CodeCandidateWindowRejected,
		CodeClusterMerged,
		CodeEventConflict,
		CodeMissingEventDate,
		CodeMissingPerson,
		CodeNoCandidateEvents,
		CodeNoStructuredEvent,
		CodePartialRelationship,
		CodeRuleNotActivated,
		CodeTeamAliasSuppressed,
		CodeUnresolvedTeamReference,
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
