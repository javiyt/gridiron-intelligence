// Package engine is the application service of the core: it owns the
// compiled rulebook and configuration, deep-copies its configuration at
// construction (a live engine can never be mutated by a caller) and
// delegates the pipeline steps to the extraction and matching packages.
package engine

import (
	"context"
	"encoding/json"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/extraction"
	"github.com/javiyt/gridiron-intelligence/internal/matching"
	"github.com/javiyt/gridiron-intelligence/internal/provenance"
	"github.com/javiyt/gridiron-intelligence/internal/rules"
	"github.com/javiyt/gridiron-intelligence/internal/validation"
)

// Engine is the deterministic processing engine: validate → extract →
// match → cluster. It is immutable after New and safe for concurrent use
// (ARCHITECTURE.md A7): it holds no mutable state, performs no I/O, reads no
// clock and spawns no goroutine, so any method may be called from any
// goroutine. Its work is bounded by the configured Limits, which are resolved
// once at construction and never mutated afterwards.
type Engine struct {
	config     domain.Config
	limits     domain.Limits
	book       *rules.Rulebook
	provenance provenance.Record
}

// New validates the configuration and compiles the rulebook. It owns a deep
// copy of the config, so a caller can neither mutate a live engine nor have
// the engine share memory with the caller's config.
//
// The copy unmarshals into a fresh zero value, never into the by-value
// parameter: encoding/json reuses a destination slice's backing array when it
// is large enough, so unmarshalling into the parameter would write through the
// caller's own arrays. Two goroutines calling New with one shared Config would
// then race on that memory (found by the ticket #35 concurrency tests).
func New(c domain.Config) (*Engine, error) {
	b, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	var deep domain.Config
	if err = json.Unmarshal(b, &deep); err != nil {
		return nil, err
	}
	if err := validation.ValidateConfig(deep); err != nil {
		return nil, err
	}
	book, err := rules.NewBook(deep)
	if err != nil {
		return nil, err
	}
	return &Engine{
		config:     deep,
		limits:     deep.Limits.Resolve(),
		book:       book,
		provenance: provenance.Compute(deep),
	}, nil
}

// Provenance returns the deterministic fingerprint record of the
// configuration and catalogues this engine was built from (ticket #37):
// SHA-256 digests of the whole configuration and of each catalogue part, the
// configuration/taxonomy/fingerprint versions, the catalogue sizes and seasons
// and the effective work bounds.
//
// It is a pure function of the configuration: it reads no clock, performs no
// I/O and is identical across runs, so it can be pinned in a report or
// compared across deployments to answer "which rules and catalogues produced
// this output?". The returned record is a copy.
func (e *Engine) Provenance() provenance.Record {
	return e.provenance
}

// Limits returns the effective work bounds this engine enforces: every
// configured limit, with zero-valued limits replaced by the shipped default
// (ticket #36). The returned value is a copy and the engine keeps its own,
// so a caller cannot widen or narrow a live engine's bounds.
func (e *Engine) Limits() domain.Limits {
	return e.limits
}

// ConfigVersion returns the configuration shape this engine was built for
// (ticket #36): the declared Config.ConfigVersion, or
// domain.SupportedConfigVersion when the configuration omits it.
func (e *Engine) ConfigVersion() string {
	return e.config.EffectiveConfigVersion()
}

// checkArticle enforces the text limits before any work is done, so an
// oversized article is rejected rather than partly processed (ticket #36).
func (e *Engine) checkArticle(a domain.Article) error {
	total := 0
	for _, f := range []struct{ name, text string }{
		{"title", a.Title}, {"description", a.Description}, {"content", a.Content},
	} {
		if len(f.text) > e.limits.MaxFieldBytes {
			return validation.LimitError(f.name, "max_field_bytes", e.limits.MaxFieldBytes, len(f.text))
		}
		total += len(f.text)
	}
	if total > e.limits.MaxArticleBytes {
		return validation.LimitError("title+description+content", "max_article_bytes", e.limits.MaxArticleBytes, total)
	}
	return nil
}

// checkBatch enforces the batch-size limit shared by Cluster, Group and
// Candidates (ticket #36).
func (e *Engine) checkBatch(n int) error {
	if n > e.limits.MaxBatchArticles {
		return validation.LimitError("batch", "max_batch_articles", e.limits.MaxBatchArticles, n)
	}
	return nil
}

// checkEvents enforces the per-article event limit after extraction. Exceeding
// it is a rejection: dropping events would silently change the result.
func (e *Engine) checkEvents(f domain.Features) error {
	if len(f.Events) > e.limits.MaxEvents {
		return validation.LimitError("events", "max_events", e.limits.MaxEvents, len(f.Events))
	}
	return nil
}

// Extract validates one article and returns its deterministic features. It
// enforces the configured text and event limits (ticket #36) and reports an
// exceeded limit as a *ValidationError whose Cause is
// validation.ErrLimitExceeded: oversized input is rejected, never truncated.
func (e *Engine) Extract(a domain.Article) (domain.Features, error) {
	if err := e.checkArticle(a); err != nil {
		return domain.Features{}, err
	}
	f, err := extraction.Extract(e.config, e.book, a)
	if err != nil {
		return domain.Features{}, err
	}
	if err := e.checkEvents(f); err != nil {
		return domain.Features{}, err
	}
	return f, nil
}

// ExtractContext is Extract with cooperative cancellation (ticket #36). The
// context is inspected once per clause, so a cancelled call returns ctx.Err()
// and no features rather than a partial extraction.
func (e *Engine) ExtractContext(ctx context.Context, a domain.Article) (domain.Features, error) {
	if err := ctx.Err(); err != nil {
		return domain.Features{}, err
	}
	if err := e.checkArticle(a); err != nil {
		return domain.Features{}, err
	}
	f, err := extraction.ExtractContext(ctx, e.config, e.book, a)
	if err != nil {
		return domain.Features{}, err
	}
	if err := e.checkEvents(f); err != nil {
		return domain.Features{}, err
	}
	return f, nil
}

// Match decides the relationship between two articles' features. It is pure
// and cheap: its cost is bounded by the text limits of the two feature sets it
// was handed, so it takes no context and has no work limit of its own
// (ticket #36).
func (e *Engine) Match(a, b domain.Features) domain.Match {
	return matching.Match(e.config, a, b)
}

// Cluster groups features by complete-link story matching.
//
// Cluster is the compatibility entry point: it cannot report an error, so it
// enforces neither the batch limit nor cancellation. Prefer ClusterContext,
// which is identical for inputs within limits and additionally enforces the
// configured batch limit and cooperative cancellation (ticket #36).
func (e *Engine) Cluster(features []domain.Features) [][]domain.Features {
	return matching.Cluster(e.config, features)
}

// ClusterContext is Cluster with the configured batch limit enforced and
// cooperative cancellation (ticket #36). The context is inspected once per
// article; a cancelled call returns ctx.Err() and no partial clustering.
func (e *Engine) ClusterContext(ctx context.Context, features []domain.Features) ([][]domain.Features, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := e.checkBatch(len(features)); err != nil {
		return nil, err
	}
	return matching.ClusterContext(ctx, e.config, features)
}

// Group performs conservative story grouping with stable cluster ids,
// deterministic per-article join/separate reasons and recorded partial
// relationships (ticket #29).
//
// Group is the compatibility entry point: it cannot report an error, so it
// enforces neither the batch limit nor cancellation. Prefer GroupContext,
// which is identical for inputs within limits and additionally enforces the
// configured batch limit and cooperative cancellation (ticket #36).
func (e *Engine) Group(features []domain.Features) domain.GroupResult {
	return matching.Group(e.config, features)
}

// GroupContext is Group with the configured batch limit enforced and
// cooperative cancellation (ticket #36). The context is inspected once per
// article, so a large batch can be abandoned mid-scan; a cancelled call
// returns ctx.Err() and no partial grouping.
func (e *Engine) GroupContext(ctx context.Context, features []domain.Features) (domain.GroupResult, error) {
	if err := ctx.Err(); err != nil {
		return domain.GroupResult{}, err
	}
	if err := e.checkBatch(len(features)); err != nil {
		return domain.GroupResult{}, err
	}
	return matching.GroupContext(ctx, e.config, features)
}

// Candidates retrieves recent same-league and cross-league compatible
// articles from a consumer-supplied pool.
//
// Candidates is the compatibility entry point: it cannot report an error, so
// it enforces neither the candidate limit nor cancellation. Prefer
// CandidatesContext, which is identical for inputs within limits and
// additionally enforces the configured candidate-pool limit and cooperative
// cancellation (ticket #36).
func (e *Engine) Candidates(f domain.Features, pool []domain.Features) []domain.Features {
	return matching.Candidates(e.config, f, pool)
}

// CandidatesContext is Candidates with the configured candidate-pool limit
// enforced and cooperative cancellation (ticket #36). The context is inspected
// once per pool entry, so a cancelled retrieval returns ctx.Err() and no
// partial candidate set.
func (e *Engine) CandidatesContext(ctx context.Context, f domain.Features, pool []domain.Features) ([]domain.Features, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(pool) > e.limits.MaxCandidates {
		return nil, validation.LimitError("pool", "max_candidates", e.limits.MaxCandidates, len(pool))
	}
	return matching.CandidatesContext(ctx, e.config, f, pool)
}
