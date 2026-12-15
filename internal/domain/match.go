package domain

import "github.com/javiyt/gridiron-intelligence/internal/diagnostics"

// Decision is the pairwise matching outcome between two articles' features.
type Decision string

const (
	Duplicate Decision = "duplicate"
	SameStory Decision = "same_story"
	Related   Decision = "related"
	Candidate Decision = "candidate"
	Separate  Decision = "separate"
)

// EventPair links one matching event from each article of a match.
// A and B are the event indices within each Features.Events slice.
type EventPair struct {
	A      int    `json:"a"`
	B      int    `json:"b"`
	Reason string `json:"reason"`
}

// UnmatchedEvent records one primary event that received no one-to-one
// counterpart in the match, with the explicit hard-conflict tags (ticket
// #26). Article is "a" or "b"; Index is the event's position in that
// Features.Events slice. Reasons is the order-deduplicated union of the
// conflict tags found between this event and every event on the other side
// (fixed rule order), or the single tag "no_candidate_events" when the
// other side has no events at all.
type UnmatchedEvent struct {
	Article string   `json:"article"`
	Index   int      `json:"index"`
	Reasons []string `json:"reasons"`
}

// Match is the result of comparing two Features. Shared subsets are
// related, never a full story merge; text-only similarity yields review
// candidates only.
//
// Event pairing is one-to-one (ticket #26): each primary event is paired
// with at most one event on the other side, and the pairing maximizes the
// number of pairs. Overlap and Jaccard are computed over the matched pair
// count n as n/min(|A|,|B|) and n/(|A|+|B|-n) respectively, and are both
// bounded to [0,1] and symmetric; when no events pair (n == 0) both scores
// are exactly 0 (documented zero-set behavior). Unmatched lists every
// primary event without a counterpart, with its conflict reasons.
type Match struct {
	Decision       Decision         `json:"decision"`
	Pairs          []EventPair      `json:"pairs,omitempty"`
	Unmatched      []UnmatchedEvent `json:"unmatched,omitempty"`
	Overlap        float64          `json:"overlap"`
	Jaccard        float64          `json:"jaccard"`
	TextSimilarity float64          `json:"text_similarity"`
	Reasons        []string         `json:"reasons"`
	// Diagnostics are the structured, machine-readable form of the reasons
	// above (ticket #37): one coded entry per hard-conflict rule that fired
	// between the two sides, and one when a side had no events to pair.
	// They never carry source article text. Empty serializes away.
	Diagnostics []diagnostics.Diagnostic `json:"diagnostics,omitempty"`
}
