package domain

import "github.com/javiyt/gridiron-intelligence/internal/diagnostics"

// Story grouping output types (ticket #29). Grouping is conservative:
// stories merge only under complete-link duplicate/same_story agreement;
// shared event subsets and transitive bridges never fuse stories, and
// partial relationships are recorded, not merged.

// StoryMember is one article of a story cluster with the reason it joined
// or remained separate (deterministic, documented strings).
type StoryMember struct {
	ArticleID string `json:"article_id"`
	Reason    string `json:"reason"`
}

// StoryCluster is one conservative story cluster. ID is stable and
// reproducible: "c:" plus the lowest article id among the members
// (clusters are disjoint, so it is unique per batch). Members are sorted
// by (PublishedAt, ArticleID) so output never depends on input order.
type StoryCluster struct {
	ID      string        `json:"id"`
	Members []StoryMember `json:"members"`
}

// StoryPartial records a partial relationship between two clusters that
// complete-link deliberately kept separate: a related (shared event
// subset) or candidate (text similarity only) decision. Partial
// relationships are evidence for review; they never merge stories.
type StoryPartial struct {
	A        string   `json:"a"` // cluster id
	B        string   `json:"b"` // cluster id
	Decision Decision `json:"decision"`
	Reason   string   `json:"reason"`
}

// GroupResult is the deterministic, reproducible output of story grouping
// over a bounded batch: clusters in order of first appearance in the
// canonically sorted input, plus the recorded partial relationships
// between clusters (ordered by cluster id pair, then decision strength).
type GroupResult struct {
	Clusters []StoryCluster `json:"clusters"`
	Partials []StoryPartial `json:"partials,omitempty"`
	// Diagnostics are the structured, machine-readable clustering evidence
	// (ticket #37): one entry per cluster that merged more than one
	// article (the entry point for investigating a false merge) and one per
	// partial relationship complete-link deliberately kept separate. They
	// never carry source article text. Empty serializes away.
	Diagnostics []diagnostics.Diagnostic `json:"diagnostics,omitempty"`
}
