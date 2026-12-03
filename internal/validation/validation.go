// Package validation enforces the public input and configuration contracts
// at the boundary between consumers and the core library (ARCHITECTURE.md,
// B1). Entry points never panic: every failure is a *ValidationError with a
// dotted Field path and a sentinel Cause checkable via errors.Is.
package validation

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

// Sentinel error classes returned, directly or wrapped, by the validation
// entry points. Use errors.Is to identify the failure class programmatically.
var (
	ErrInvalidCompetition = errors.New("competition must be one of NFL, NCAA, CFL or UFL")
	ErrMissingText        = errors.New("title, description or content must contain text")
	ErrMissingPublishedAt = errors.New("published_at is required and must not be zero")
	ErrInvalidEventDate   = errors.New("event_date must be a real date in YYYY-MM-DD format")
	ErrDuplicateID        = errors.New("duplicate article id in batch")
	ErrInvalidConfig      = errors.New("invalid configuration")
)

// ValidationError describes one rejected field of public input or
// configuration. Message states the violation and what is accepted; Cause
// is the sentinel error class checkable via errors.Is.
type ValidationError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
	Cause   error  `json:"-"`
}

func (e *ValidationError) Error() string {
	if e.Field == "" {
		return "validation: " + e.Message
	}
	return "validation: " + e.Field + ": " + e.Message
}
func (e *ValidationError) Unwrap() error { return e.Cause }

func validationError(field, message string, cause error) error {
	return &ValidationError{Field: field, Message: message, Cause: cause}
}

// ValidateArticle checks the public article contract: a valid competition,
// a non-zero publication timestamp, at least one non-empty text field and,
// when present, a real YYYY-MM-DD event date. Nothing is inferred; the
// supplied values are used as-is.
func ValidateArticle(a domain.Article) error {
	if !a.Competition.Valid() {
		return validationError("competition", "must be one of NFL, NCAA, CFL or UFL", ErrInvalidCompetition)
	}
	if a.PublishedAt.IsZero() {
		return validationError("published_at", "is required and must not be zero", ErrMissingPublishedAt)
	}
	if strings.TrimSpace(a.Title+a.Description+a.Content) == "" {
		return validationError("text", "title, description or content must contain text", ErrMissingText)
	}
	if a.EventDate != "" {
		if _, err := time.Parse("2006-01-02", a.EventDate); err != nil {
			return &ValidationError{Field: "event_date", Message: "must be a real date in YYYY-MM-DD format (" + err.Error() + ")", Cause: ErrInvalidEventDate}
		}
	}
	return nil
}

// ValidateArticles validates a batch of articles and rejects duplicate
// non-empty ids. Unique ids are required by Cluster and by the match/cluster
// CLI modes, so batch inputs are checked before processing.
func ValidateArticles(articles []domain.Article) error {
	seen := map[string]bool{}
	for i, a := range articles {
		if err := ValidateArticle(a); err != nil {
			return err
		}
		if a.ID != "" {
			if seen[a.ID] {
				return validationError(fmt.Sprintf("articles[%d].id", i), "duplicate article id in batch; supply stable, unique ids", ErrDuplicateID)
			}
			seen[a.ID] = true
		}
	}
	return nil
}

// ValidateConfig checks the full configuration contract used by the engine
// constructor: required collections, usable team/rule identifiers, valid
// competition values, non-empty rule patterns and roles, and bounded
// numeric settings. The rules package performs additional pattern
// compilation on top of these checks.
func ValidateConfig(c domain.Config) error {
	if c.WindowHours <= 0 {
		return validationError("window_hours", "must be greater than zero", ErrInvalidConfig)
	}
	if math.IsNaN(c.TextThreshold) || c.TextThreshold <= 0 || c.TextThreshold > 1 {
		return validationError("text_threshold", "must be a number in the range (0, 1]", ErrInvalidConfig)
	}
	if len(c.Teams) == 0 {
		return validationError("teams", "is required and must not be empty", ErrInvalidConfig)
	}
	if len(c.Rules) == 0 {
		return validationError("rules", "is required and must not be empty", ErrInvalidConfig)
	}
	if len(c.Roles) == 0 {
		return validationError("roles", "is required and must not be empty", ErrInvalidConfig)
	}
	teamIDs := map[string]bool{}
	for i, t := range c.Teams {
		f := fmt.Sprintf("teams[%d]", i)
		if strings.TrimSpace(t.ID) == "" {
			return validationError(f+".id", "is required and must not be empty", ErrInvalidConfig)
		}
		if teamIDs[t.ID] {
			return validationError(f+".id", "duplicate team id "+t.ID, ErrInvalidConfig)
		}
		teamIDs[t.ID] = true
		if strings.TrimSpace(t.Name) == "" {
			return validationError(f+".name", "is required and must not be empty", ErrInvalidConfig)
		}
		if !t.Competition.Valid() {
			return validationError(f+".competition", "must be one of NFL, NCAA, CFL or UFL", ErrInvalidCompetition)
		}
	}
	ruleIDs := map[string]bool{}
	for i, r := range c.Rules {
		f := fmt.Sprintf("rules[%d]", i)
		if strings.TrimSpace(r.ID) == "" {
			return validationError(f+".id", "is required and must not be empty", ErrInvalidConfig)
		}
		if ruleIDs[r.ID] {
			return validationError(f+".id", "duplicate rule id "+r.ID, ErrInvalidConfig)
		}
		ruleIDs[r.ID] = true
		if strings.TrimSpace(r.Category) == "" {
			return validationError(f+".category", "is required and must not be empty", ErrInvalidConfig)
		}
		if len(r.Patterns) == 0 {
			return validationError(f+".patterns", "at least one pattern is required", ErrInvalidConfig)
		}
		for j, p := range r.Patterns {
			if strings.TrimSpace(p) == "" {
				return validationError(fmt.Sprintf("%s.patterns[%d]", f, j), "must not be empty", ErrInvalidConfig)
			}
		}
		if r.Kind != "" && r.Kind != "person" && r.Kind != "team_pair" && r.Kind != "team" && r.Kind != "league" {
			return validationError(f+".kind", "must be one of person, team_pair, team or league", ErrInvalidConfig)
		}
		for j, l := range r.Competitions {
			if !l.Valid() {
				return validationError(fmt.Sprintf("%s.competitions[%d]", f, j), "must be one of NFL, NCAA, CFL or UFL", ErrInvalidCompetition)
			}
		}
	}
	for i, role := range c.Roles {
		if strings.TrimSpace(role) == "" {
			return validationError(fmt.Sprintf("roles[%d]", i), "must not be empty or whitespace-only", ErrInvalidConfig)
		}
	}
	return nil
}
