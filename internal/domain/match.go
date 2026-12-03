package domain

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
type EventPair struct {
	A      int    `json:"a"`
	B      int    `json:"b"`
	Reason string `json:"reason"`
}

// Match is the result of comparing two Features. Shared subsets are
// related, never a full story merge; text-only similarity yields review
// candidates only.
type Match struct {
	Decision       Decision    `json:"decision"`
	Pairs          []EventPair `json:"pairs,omitempty"`
	Overlap        float64     `json:"overlap"`
	Jaccard        float64     `json:"jaccard"`
	TextSimilarity float64     `json:"text_similarity"`
	Reasons        []string    `json:"reasons"`
}
