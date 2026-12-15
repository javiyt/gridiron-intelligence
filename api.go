package gridironintelligence

import (
	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/engine"
	"github.com/javiyt/gridiron-intelligence/internal/matching"
	"github.com/javiyt/gridiron-intelligence/internal/observed"
	"github.com/javiyt/gridiron-intelligence/internal/reconcile"
	"github.com/javiyt/gridiron-intelligence/internal/retrieval"
	"github.com/javiyt/gridiron-intelligence/internal/taxonomy"
	"github.com/javiyt/gridiron-intelligence/internal/validation"
)

// Public value objects and entities. These are aliases of the internal
// domain types, so external consumers see a single flat API surface while
// the domain model stays inside the module boundary (internal/domain).
type (
	Competition = domain.Competition
	Article     = domain.Article
	Team        = domain.Team
	Rule        = domain.Rule
	Config      = domain.Config
	Status      = domain.Status
	Evidence    = domain.Evidence
	Person      = domain.Person
	Resolution  = domain.Resolution
	MentionRole = domain.MentionRole
	Event       = domain.Event
	Features    = domain.Features
	// Per-event date model (ticket #23): the resolved event date with its
	// provenance, precision, uncertainty, zone and retrospective flag.
	EventDateInfo   = domain.EventDateInfo
	DateProvenance  = domain.DateProvenance
	DatePrecision   = domain.DatePrecision
	DateUncertainty = domain.DateUncertainty
	Decision        = domain.Decision
	EventPair       = domain.EventPair
	UnmatchedEvent  = domain.UnmatchedEvent
	Match           = domain.Match

	// Conservative story grouping output (ticket #29, boundary B6).
	StoryGroup   = domain.GroupResult
	StoryCluster = domain.StoryCluster
	StoryMember  = domain.StoryMember
	StoryPartial = domain.StoryPartial

	// Caller-owned incremental story state and reconciliation (ticket #30,
	// boundary B9).
	StoryState          = reconcile.State
	StoryDelta          = reconcile.StoryDelta
	StoryMerge          = reconcile.StoryMerge
	StorySplit          = reconcile.StorySplit
	StoryRelationChange = reconcile.StoryRelationChange
	ValidationError     = validation.ValidationError
	AliasConflict       = validation.AliasConflict
	Provenance          = domain.Provenance
	ProvenanceSource    = domain.ProvenanceSource
	Taxonomy            = taxonomy.Taxonomy
	TaxonomyFamily      = taxonomy.Family
	TaxonomyEvent       = taxonomy.Event
	TaxonomyRole        = taxonomy.Role

	// Optional observed-person context index (ticket #17, boundary B8). The
	// index is a consumer-owned value of caller-supplied, time-bounded
	// observations used as hints only; it is not consulted by the runtime
	// extraction core, so extraction behaves identically with it disabled.
	Observation          = domain.Observation
	ObservedPersonIndex  = observed.Index
	ObservedPersonConfig = observed.Config

	// Optional bounded statistical candidate retrieval (ticket #27,
	// boundary B7). The corpus is an explicit immutable TF-IDF snapshot;
	// the candidate index is a pluggable, caller-owned, in-memory
	// component. Retrieved features are review candidates only: Match
	// remains the sole decision authority and text similarity never
	// produces an automatic event match.
	RetrievalCorpus         = retrieval.Corpus
	RetrievalCorpusDocument = retrieval.CorpusDocument
	RetrievalTermWeight     = retrieval.TermWeight
	CandidateIndex          = retrieval.CandidateIndex
	CandidateIndexConfig    = retrieval.Config
)

const (
	NFL  = domain.NFL
	NCAA = domain.NCAA
	CFL  = domain.CFL
	UFL  = domain.UFL

	ResolutionUniqueCandidate       = domain.ResolutionUniqueCandidate
	ResolutionNoFullNameCandidate   = domain.ResolutionNoFullNameCandidate
	ResolutionNoCompatibleCandidate = domain.ResolutionNoCompatibleCandidate
	ResolutionMultipleCandidates    = domain.ResolutionMultipleCandidates

	ObservationUniqueHint    = observed.ResolveUniqueHint
	ObservationNoObservation = observed.ResolveNoObservations
	ObservationNoCompatible  = observed.ResolveNoCompatible
	ObservationMultipleHints = observed.ResolveMultipleHints

	MentionParticipant = domain.MentionRoleParticipant
	MentionActor       = domain.MentionRoleActor
	MentionSource      = domain.MentionRoleSource
	MentionSpeaker     = domain.MentionRoleSpeaker
	MentionAuthor      = domain.MentionRoleAuthor
	MentionContextual  = domain.MentionRoleContextual

	Asserted  = domain.Asserted
	Planned   = domain.Planned
	Rumored   = domain.Rumored
	Negated   = domain.Negated
	Denied    = domain.Denied
	Canceled  = domain.Canceled
	Corrected = domain.Corrected

	// Per-event date model (ticket #23).
	DateProvenanceArticleEventDate = domain.DateProvenanceArticleEventDate
	DateProvenanceExplicitText     = domain.DateProvenanceExplicitText
	DateProvenanceRelativeText     = domain.DateProvenanceRelativeText
	DateProvenanceSeasonScope      = domain.DateProvenanceSeasonScope
	DateProvenanceNone             = domain.DateProvenanceNone
	DatePrecisionDay               = domain.DatePrecisionDay
	DatePrecisionWeek              = domain.DatePrecisionWeek
	DatePrecisionMonth             = domain.DatePrecisionMonth
	DatePrecisionSeason            = domain.DatePrecisionSeason
	DatePrecisionNone              = domain.DatePrecisionNone
	DateUncertaintyVerified        = domain.DateUncertaintyVerified
	DateUncertaintyLow             = domain.DateUncertaintyLow
	DateUncertaintyMedium          = domain.DateUncertaintyMedium
	DateUncertaintyHigh            = domain.DateUncertaintyHigh
	DateUncertaintyApprox          = domain.DateUncertaintyApprox

	Duplicate = domain.Duplicate
	SameStory = domain.SameStory
	Related   = domain.Related
	Candidate = domain.Candidate
	Separate  = domain.Separate
)

// Sentinel error classes returned, directly or wrapped, by the validation
// entry points. Use errors.Is to identify the failure class programmatically.
var (
	ErrInvalidCompetition   = validation.ErrInvalidCompetition
	ErrMissingText          = validation.ErrMissingText
	ErrMissingPublishedAt   = validation.ErrMissingPublishedAt
	ErrInvalidEventDate     = validation.ErrInvalidEventDate
	ErrInvalidTimezone      = validation.ErrInvalidTimezone
	ErrDuplicateID          = validation.ErrDuplicateID
	ErrInvalidConfig        = validation.ErrInvalidConfig
	ErrUnknownTaxonomy      = validation.ErrUnknownTaxonomy
	ErrIncompatibleTaxonomy = validation.ErrIncompatibleTaxonomy

	// Work-bound and configuration-shape sentinels (ticket #36).
	ErrLimitExceeded            = validation.ErrLimitExceeded
	ErrUnsupportedConfigVersion = validation.ErrUnsupportedConfigVersion

	// Retrieval sentinel (ticket #27).
	ErrDuplicateCorpusID = retrieval.ErrDuplicateCorpusID

	// Incremental story reconciliation sentinels (ticket #30).
	ErrEmptyArticleID = reconcile.ErrEmptyArticleID
	ErrUnknownArticle = reconcile.ErrUnknownArticle
)

// Limits bounds the work one engine call may perform (ticket #36). See
// DefaultLimits for the shipped policy and domain.Limits for each bound.
type Limits = domain.Limits

// DefaultLimits returns the shipped work-bound policy (ticket #36): text,
// per-article events, batch size and candidate pool. A zero-valued limit in a
// Config falls back to these values, so the runtime is always bounded; limits
// can be raised but never disabled.
func DefaultLimits() Limits { return domain.DefaultLimits() }

// SupportedConfigVersion is the configuration shape this build implements
// (ticket #36). A Config that omits ConfigVersion is read as this version;
// any other value is rejected with ErrUnsupportedConfigVersion.
const SupportedConfigVersion = domain.SupportedConfigVersion

// Engine is the deterministic processing engine (internal/engine).
type Engine = engine.Engine

// DefaultConfig returns the default configuration with the embedded seed
// team and rule catalogues and role dictionary. The embedded catalogue is
// static, generated and validated at build time; a load failure here is an
// internal invariant violation (corrupt embedded data) and panics with a
// descriptive message. Callers needing the error path can use
// ValidateConfig on a custom configuration.
func DefaultConfig() Config {
	c, err := catalog.DefaultConfig()
	if err != nil {
		panic("gridironintelligence: embedded catalogue failed to load: " + err.Error())
	}
	return c
}

// New validates the configuration and constructs the engine.
func New(c Config) (*Engine, error) { return engine.New(c) }

// NewBoundedObservedPersonIndex returns the bounded, in-memory reference
// implementation of the optional observed-person context index (ticket #17).
// It stores caller-supplied observations as hints only, keyed by normalized
// person key within a competition, with explicit as-of timestamps, a TTL
// lifetime and a capacity bound with deterministic eviction. It is safe for
// concurrent use by the owning consumer and never performs I/O or holds
// global state. Observations are hints, never verified identity.
func NewBoundedObservedPersonIndex(c ObservedPersonConfig) ObservedPersonIndex {
	return observed.NewBounded(c)
}

// NoopObservedPersonIndex returns a disabled observed-person context index
// that stores nothing and always reports no observations. Core extraction is
// unaffected by which index a consumer uses (or by using no index at all):
// the index is a separate, optional, consumer-owned component (boundary B8).
func NoopObservedPersonIndex() ObservedPersonIndex { return observed.Noop() }

// NewBoundedCandidateIndex returns the bounded reference implementation of
// the optional pluggable candidate index (ticket #27). It is caller-owned
// and in-memory (no database, no global state, no I/O), keyed on team,
// person, event-action and time features with deterministic TF-IDF scoring
// and a capped rare-phrase bonus. Unlike the engine and the observed-person
// index below, it is single-owner and is *not* safe for concurrent use: give
// each goroutine its own index. Retrieved features are review candidates
// only; the consumer must still run Match, which stays the sole decision
// authority. The runtime core is unaffected by which index a consumer uses
// (or by using none).
func NewBoundedCandidateIndex(c CandidateIndexConfig) CandidateIndex {
	return retrieval.NewBounded(c)
}

// NewRetrievalCorpus builds an explicit immutable TF-IDF corpus snapshot
// (ticket #27): deterministic uni/bi/trigram token weighting with
// idf(t) = ln(1 + N/df(t)); unseen terms carry zero weight.
func NewRetrievalCorpus(docs []RetrievalCorpusDocument) (RetrievalCorpus, error) {
	return retrieval.NewCorpus(docs)
}

// StoryAdd introduces or reprocesses articles into the caller-owned
// incremental story state (ticket #30). Reprocessing identical features is
// an idempotent no-op; a differing re-add of the same id is a correction
// (last write wins). It never mutates the receiver.
func StoryAdd(s StoryState, features ...Features) (StoryState, error) {
	return reconcile.Add(s, features...)
}

// StoryCorrect replaces one article's features in the story state;
// correcting an absent article returns ErrUnknownArticle.
func StoryCorrect(s StoryState, corrected Features) (StoryState, error) {
	return reconcile.Correct(s, corrected)
}

// StoryRemove drops one article; removing an absent id is an idempotent
// no-op.
func StoryRemove(s StoryState, articleID string) (StoryState, error) {
	return reconcile.Remove(s, articleID)
}

// StoryClusters derives the story structure of a story state with the
// conservative complete-link grouping; for the same article set it equals
// the batch Group result.
func StoryClusters(c Config, s StoryState) StoryGroup {
	return reconcile.Clusters(c, s)
}

// StoryReconcile compares the derived story structure of two states and
// reports merges, splits and related-story changes as a deterministic,
// non-destructive delta.
func StoryReconcile(c Config, prev, next StoryState) StoryDelta {
	return reconcile.Reconcile(c, prev, next)
}

// ValidateArticle checks the public article contract.
func ValidateArticle(a Article) error { return validation.ValidateArticle(a) }

// ValidateArticles validates a batch of articles and rejects duplicate ids.
func ValidateArticles(articles []Article) error { return validation.ValidateArticles(articles) }

// ValidateConfig checks the full configuration contract used by New.
func ValidateConfig(c Config) error { return validation.ValidateConfig(c) }

// ValidateEvent checks one structured event against the versioned event
// taxonomy: canonical competition, status and action, canonical family and
// kind, competition scope and required identity attributes.
func ValidateEvent(v Event) error { return validation.ValidateEvent(v) }

// EventTaxonomy returns the current versioned event taxonomy: the canonical
// event families, event ids, participant roles and valid statuses that
// configuration rules and structured events must reference.
func EventTaxonomy() Taxonomy { return taxonomy.Current() }

// CatalogProvenance returns the source provenance record of the default
// team catalogue: the documented season each entry was verified for, the
// authoritative sources and audit notes (internal/catalog/PROVENANCE.md).
func CatalogProvenance() (Provenance, error) { return catalog.Provenance() }

// AmbiguousAliases reports the same-competition alias collisions in a team
// list. A mention of a conflicting alias in an article of that competition
// is ambiguous and resolves to nothing; cross-competition collisions are
// // expected and resolved by the article's declared competition.
func AmbiguousAliases(teams []Team) []AliasConflict { return validation.AmbiguousAliases(teams) }

// EventKey is the stable deduplication and fingerprinting key of an event.
func EventKey(v Event) string { return domain.EventKey(v) }

// Fingerprint returns a strict event ID only when the actual event date is
// known and the event is asserted, primary and sufficiently structured.
func Fingerprint(v Event) (string, bool) { return matching.Fingerprint(v) }

// FingerprintVersion returns the version of the event fingerprint scheme:
// the first element of the SHA-256 preimage (ARCHITECTURE.md B5, "Fingerprint
// migration policy"). Consumers that store fingerprints must bind them to the
// version that produced them; fingerprints from different versions never
// compare equal by construction.
func FingerprintVersion() string { return matching.FingerprintVersion }
