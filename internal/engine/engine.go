// Package engine is the application service of the core: it owns the
// compiled rulebook and configuration, deep-copies its configuration at
// construction (a live engine can never be mutated by a caller) and
// delegates the pipeline steps to the extraction and matching packages.
package engine

import (
	"encoding/json"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/extraction"
	"github.com/javiyt/gridiron-intelligence/internal/matching"
	"github.com/javiyt/gridiron-intelligence/internal/rules"
	"github.com/javiyt/gridiron-intelligence/internal/validation"
)

// Engine is the deterministic processing engine: validate → extract →
// match → cluster. Stateless across calls, pure function of its inputs.
type Engine struct {
	config domain.Config
	book   *rules.Rulebook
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
	return &Engine{config: deep, book: book}, nil
}

// Extract validates one article and returns its deterministic features.
func (e *Engine) Extract(a domain.Article) (domain.Features, error) {
	return extraction.Extract(e.config, e.book, a)
}

// Match decides the relationship between two articles' features.
func (e *Engine) Match(a, b domain.Features) domain.Match {
	return matching.Match(e.config, a, b)
}

// Cluster groups features by complete-link story matching.
func (e *Engine) Cluster(features []domain.Features) [][]domain.Features {
	return matching.Cluster(e.config, features)
}

// Group performs conservative story grouping with stable cluster ids,
// deterministic per-article join/separate reasons and recorded partial
// relationships (ticket #29). Pure function of the bounded batch.
func (e *Engine) Group(features []domain.Features) domain.GroupResult {
	return matching.Group(e.config, features)
}

// Candidates retrieves recent same-league and cross-league compatible
// articles from a consumer-supplied pool.
func (e *Engine) Candidates(f domain.Features, pool []domain.Features) []domain.Features {
	return matching.Candidates(e.config, f, pool)
}
