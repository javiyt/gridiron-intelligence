// Work-bound, configuration-version and deep-copy isolation tests
// (ticket #36). Every test states the exact configured limit and the exact
// expected outcome, and the limit boundary is probed on both sides: a value at
// the limit succeeds and a value one over it is rejected with a typed error.
//
// Acceptance criteria covered here:
//   - "Define thread-safety, bounded article size, candidate limits ... and
//     configuration versioning."
//   - "return useful errors for exceeded limits" / "return typed errors
//     without silent truncation"
//   - "Tests cover exact limits ... and deep-copy isolation"
//   - "document defaults and extension interfaces"
package gridironintelligence

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// t36Engine builds an engine from the shipped catalogue with the given limits.
func t36Engine(t *testing.T, limits Limits) *Engine {
	t.Helper()
	c := DefaultConfig()
	c.Limits = limits
	e, err := New(c)
	if err != nil {
		t.Fatalf("engine from custom limits: %v", err)
	}
	return e
}

// t36LimitCause asserts err is the typed work-bound rejection it claims to be
// and reports the offending field, so a message change cannot pass silently.
func t36LimitCause(t *testing.T, err error, wantField string) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected a limit rejection for field %q, got nil", wantField)
	}
	if !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("error is not ErrLimitExceeded: %v", err)
	}
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("error is not a *ValidationError: %v", err)
	}
	if ve.Field != wantField {
		t.Fatalf("field = %q, want %q (message: %s)", ve.Field, wantField, ve.Message)
	}
	// The message must state the bound and the observed size, otherwise the
	// consumer cannot tell which limit to raise.
	if !strings.Contains(ve.Message, "limit of") {
		t.Fatalf("message does not state the configured limit: %q", ve.Message)
	}
}

// TestT36ShippedLimitPolicy is the documented default policy: a configuration
// that sets no limits runs with DefaultLimits, and those defaults sit far
// above anything the repository's fixtures produce.
func TestT36ShippedLimitPolicy(t *testing.T) {
	e, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	want := DefaultLimits()
	if got := e.Limits(); got != want {
		t.Fatalf("engine limits = %+v, want the shipped policy %+v", got, want)
	}
	// The defaults must be permissive enough for real input and still bounded.
	if want.MaxFieldBytes != 256*1024 || want.MaxArticleBytes != 1024*1024 {
		t.Fatalf("text bounds changed: %+v", want)
	}
	if want.MaxEvents != 512 || want.MaxBatchArticles != 1000 || want.MaxCandidates != 5000 {
		t.Fatalf("count bounds changed: %+v", want)
	}
	if want.MaxDiagnostics != DefaultLimits().MaxDiagnostics || want.MaxDiagnostics <= 0 {
		t.Fatalf("diagnostic bound changed: %+v", want)
	}
}

// TestT36LimitsCannotDisableBounds proves a limit can be raised but never
// removed: the zero value means "shipped default", never "unbounded".
func TestT36LimitsCannotDisableBounds(t *testing.T) {
	e := t36Engine(t, Limits{})
	if e.Limits() != DefaultLimits() {
		t.Fatalf("zero limits did not resolve to the shipped policy: %+v", e.Limits())
	}

	raised := Limits{MaxEvents: DefaultLimits().MaxEvents * 4}
	e2 := t36Engine(t, raised)
	got := e2.Limits()
	if got.MaxEvents != DefaultLimits().MaxEvents*4 {
		t.Fatalf("raised limit not honoured: %+v", got)
	}
	// Every unspecified bound keeps its shipped value.
	for _, k := range []struct {
		name      string
		got, want int
	}{
		{"max_field_bytes", got.MaxFieldBytes, DefaultLimits().MaxFieldBytes},
		{"max_article_bytes", got.MaxArticleBytes, DefaultLimits().MaxArticleBytes},
		{"max_batch_articles", got.MaxBatchArticles, DefaultLimits().MaxBatchArticles},
		{"max_candidates", got.MaxCandidates, DefaultLimits().MaxCandidates},
		{"max_diagnostics", got.MaxDiagnostics, DefaultLimits().MaxDiagnostics},
	} {
		if k.got != k.want {
			t.Fatalf("%s = %d, want the shipped %d", k.name, k.got, k.want)
		}
	}
}

// TestT36NegativeLimitsRejected checks the boundary validation: 0 means
// "default" and is accepted, a negative bound is a configuration error naming
// the offending field.
func TestT36NegativeLimitsRejected(t *testing.T) {
	for _, tc := range []struct {
		name  string
		apply func(*Limits)
		field string
	}{
		{"max_field_bytes", func(l *Limits) { l.MaxFieldBytes = -1 }, "limits.max_field_bytes"},
		{"max_article_bytes", func(l *Limits) { l.MaxArticleBytes = -1 }, "limits.max_article_bytes"},
		{"max_events", func(l *Limits) { l.MaxEvents = -1 }, "limits.max_events"},
		{"max_batch_articles", func(l *Limits) { l.MaxBatchArticles = -1 }, "limits.max_batch_articles"},
		{"max_candidates", func(l *Limits) { l.MaxCandidates = -1 }, "limits.max_candidates"},
		{"max_diagnostics", func(l *Limits) { l.MaxDiagnostics = -1 }, "limits.max_diagnostics"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := DefaultConfig()
			tc.apply(&c.Limits)
			err := ValidateConfig(c)
			if err == nil {
				t.Fatalf("negative %s accepted", tc.name)
			}
			var ve *ValidationError
			if !errors.As(err, &ve) {
				t.Fatalf("not a *ValidationError: %v", err)
			}
			if ve.Field != tc.field {
				t.Fatalf("field = %q, want %q", ve.Field, tc.field)
			}
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("cause is not ErrInvalidConfig: %v", err)
			}
			// The same configuration must not construct an engine.
			if _, err := New(c); err == nil {
				t.Fatal("New accepted a negative limit")
			}
		})
	}
}

// TestT36FieldByteLimitBoundary probes the per-field text bound on both
// sides. The limit is set small so the test stays fast; the shipped value is
// asserted separately by TestT36ShippedLimitPolicy.
func TestT36FieldByteLimitBoundary(t *testing.T) {
	const limit = 64
	e := t36Engine(t, Limits{MaxFieldBytes: limit})

	atLimit := article("at", NFL, "Dolphins waive John Smith", strings.Repeat("x", limit))
	f, err := e.Extract(atLimit)
	if err != nil {
		t.Fatalf("article with a %d-byte field rejected: %v", limit, err)
	}
	if len(f.Events) == 0 {
		t.Fatal("expected the at-limit article to extract")
	}

	overLimit := article("over", NFL, "Dolphins waive John Smith", strings.Repeat("x", limit+1))
	got, err := e.Extract(overLimit)
	t36LimitCause(t, err, "content")
	if !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("errors.Is(ErrLimitExceeded) = false")
	}
	if len(got.Events) != 0 {
		t.Fatalf("oversized article returned %d events; a rejection must return nothing", len(got.Events))
	}

	// The title is bounded by the same rule.
	titleOver := article("t", NFL, strings.Repeat("y", limit+1), "The Miami Dolphins waived John Smith.")
	_, err = e.Extract(titleOver)
	t36LimitCause(t, err, "title")
}

// TestT36ArticleByteLimitBoundary probes the combined text bound: three
// fields that are each within MaxFieldBytes but together exceed
// MaxArticleBytes are rejected as an article, not as a field.
func TestT36ArticleByteLimitBoundary(t *testing.T) {
	const limit = 100
	e := t36Engine(t, Limits{MaxArticleBytes: limit})

	within := article("in", NFL, strings.Repeat("a", 40), strings.Repeat("b", 55))
	if _, err := e.Extract(within); err != nil {
		t.Fatalf("95-byte article rejected: %v", err)
	}

	over := article("out", NFL, strings.Repeat("a", 60), strings.Repeat("b", 55))
	_, err := e.Extract(over)
	t36LimitCause(t, err, "title+description+content")
}

// TestT36EventLimitRejectsRatherThanTruncates is the no-silent-truncation
// guarantee for output: an article whose events exceed the bound is rejected
// outright, and the same article under a looser bound yields the full set.
func TestT36EventLimitRejectsRatherThanTruncates(t *testing.T) {
	a := article("multi", NFL, "Dolphins roster moves",
		"The Miami Dolphins waived John Smith and signed Jane Doe.")

	tight := t36Engine(t, Limits{MaxEvents: 1})
	full := t36Engine(t, Limits{MaxEvents: 64})

	unlimited, err := full.Extract(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(unlimited.Events) < 2 {
		t.Fatalf("fixture produced %d events; the test needs more than the tight bound", len(unlimited.Events))
	}

	got, err := tight.Extract(a)
	t36LimitCause(t, err, "events")
	if len(got.Events) != 0 || got.Article.ID != "" {
		t.Fatalf("exceeded event limit returned a partial feature set: %+v", got)
	}

	// Raising the bound above the real count restores the complete result,
	// proving the rejection came from the bound and not from the fixture.
	loose, err := full.Extract(a)
	if err != nil {
		t.Fatal(err)
	}
	if len(loose.Events) != len(unlimited.Events) {
		t.Fatalf("event count varies between identical runs: %d vs %d", len(loose.Events), len(unlimited.Events))
	}
}

// TestT36BatchLimitBoundary probes the batch bound on both sides. The bounded
// entry point reports the rejection; the compatibility entry point keeps its
// previous behavior because it cannot return an error.
func TestT36BatchLimitBoundary(t *testing.T) {
	const limit = 3
	e := t36Engine(t, Limits{MaxBatchArticles: limit})
	feats := t35RunBatch(e, t35Batch())
	if len(feats) < limit+1 {
		t.Fatalf("fixture produced %d feature sets; the test needs %d", len(feats), limit+1)
	}

	atLimit := feats[:limit]
	if got, err := e.GroupContext(context.Background(), atLimit); err != nil {
		t.Fatalf("batch at the limit rejected: %v", err)
	} else if len(got.Clusters) == 0 {
		t.Fatal("expected clusters for the at-limit batch")
	}
	if got, err := e.ClusterContext(context.Background(), atLimit); err != nil {
		t.Fatalf("cluster at the limit rejected: %v", err)
	} else if len(got) == 0 {
		t.Fatal("expected clusters for the at-limit batch")
	}

	over := feats[:limit+1]
	if _, err := e.GroupContext(context.Background(), over); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("GroupContext over the limit: %v", err)
	}
	var ve *ValidationError
	_, err := e.GroupContext(context.Background(), over)
	if errors.As(err, &ve) && ve.Field != "batch" {
		t.Fatalf("batch field = %q, want %q", ve.Field, "batch")
	}
	if _, err := e.ClusterContext(context.Background(), over); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("ClusterContext over the limit: %v", err)
	}

	// The compatibility entry points keep their documented behavior: they
	// cannot report an error, so they neither bound nor cancel.
	if got := e.Group(over); len(got.Clusters) == 0 {
		t.Fatal("compatibility Group stopped grouping the oversized batch")
	}
}

// TestT36CandidateLimitBoundary probes the candidate-pool bound.
func TestT36CandidateLimitBoundary(t *testing.T) {
	const limit = 2
	e := t36Engine(t, Limits{MaxCandidates: limit})
	feats := t35RunBatch(e, t35Batch())
	if len(feats) < limit+2 {
		t.Fatalf("fixture produced %d feature sets; the test needs %d", len(feats), limit+2)
	}
	query, pool := feats[0], feats[1:]

	if got, err := e.CandidatesContext(context.Background(), query, pool[:limit]); err != nil {
		t.Fatalf("pool at the limit rejected: %v", err)
	} else if len(got) > limit {
		t.Fatalf("returned %d candidates for a %d-entry pool", len(got), limit)
	}

	_, err := e.CandidatesContext(context.Background(), query, pool[:limit+1])
	t36LimitCause(t, err, "pool")
}

// TestT36ConfigVersionAcceptedOmittedAndDeclared covers configuration
// versioning: an omitted version reads as the supported one, the declared
// supported version is accepted, and any other version is rejected rather
// than guessed at.
func TestT36ConfigVersionAcceptedOmittedAndDeclared(t *testing.T) {
	omitted := DefaultConfig()
	if omitted.ConfigVersion != "" {
		t.Fatalf("shipped config declares version %q; it must omit it for compatibility", omitted.ConfigVersion)
	}
	e, err := New(omitted)
	if err != nil {
		t.Fatalf("config without a version rejected: %v", err)
	}
	if e.ConfigVersion() != SupportedConfigVersion {
		t.Fatalf("ConfigVersion() = %q, want %q", e.ConfigVersion(), SupportedConfigVersion)
	}

	declared := DefaultConfig()
	declared.ConfigVersion = SupportedConfigVersion
	if _, err := New(declared); err != nil {
		t.Fatalf("config declaring the supported version rejected: %v", err)
	}

	for _, v := range []string{"0", "2", "1.0", "latest", " v1"} {
		c := DefaultConfig()
		c.ConfigVersion = v
		err := ValidateConfig(c)
		if err == nil {
			t.Fatalf("version %q accepted", v)
		}
		if !errors.Is(err, ErrUnsupportedConfigVersion) {
			t.Fatalf("version %q: cause is not ErrUnsupportedConfigVersion: %v", v, err)
		}
		var ve *ValidationError
		if !errors.As(err, &ve) || ve.Field != "config_version" {
			t.Fatalf("version %q: unexpected error shape: %v", v, err)
		}
		if !strings.Contains(ve.Message, SupportedConfigVersion) {
			t.Fatalf("version %q: message does not name the supported version: %q", v, ve.Message)
		}
		if _, err := New(c); err == nil {
			t.Fatalf("New accepted unsupported version %q", v)
		}
	}
}

// TestT36LimitsIsolatedFromCallerConfig is the deep-copy guarantee for the new
// configuration surface: neither the limits nor the declared version can be
// changed through the caller's config after construction, and the value
// returned by Limits() is a copy the caller may mutate harmlessly.
func TestT36LimitsIsolatedFromCallerConfig(t *testing.T) {
	c := DefaultConfig()
	c.Limits = Limits{MaxEvents: 8}
	e, err := New(c)
	if err != nil {
		t.Fatal(err)
	}
	before := e.Limits()

	// Mutate the caller's config after construction.
	c.Limits = Limits{MaxEvents: 1}
	c.Limits.MaxBatchArticles = 1
	c.ConfigVersion = "99"
	c.Teams = c.Teams[:1]

	if after := e.Limits(); after != before {
		t.Fatalf("engine limits changed with the caller's config: %+v -> %+v", before, after)
	}
	if e.ConfigVersion() != SupportedConfigVersion {
		t.Fatalf("ConfigVersion() = %q after the caller rewrote it", e.ConfigVersion())
	}

	// Limits() hands back a copy.
	mutated := e.Limits()
	mutated.MaxEvents = 1
	mutated.MaxBatchArticles = 1
	if again := e.Limits(); again != before {
		t.Fatalf("mutating the returned limits changed the engine: %+v -> %+v", before, again)
	}
}

// TestT36LimitsDoNotAccumulateAcrossCalls backs the "no implicit persistent
// state" criterion: the bound and the results are a function of the inputs,
// not of how many times the engine has been used.
func TestT36LimitsDoNotAccumulateAcrossCalls(t *testing.T) {
	e, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	a := article("multi", NFL, "Dolphins roster moves",
		"The Miami Dolphins waived John Smith and signed Jane Doe.")

	first, err := e.Extract(a)
	if err != nil {
		t.Fatal(err)
	}
	limits := e.Limits()
	for range 5 {
		again, err := e.Extract(a)
		if err != nil {
			t.Fatal(err)
		}
		if t35JSON(t, again) != t35JSON(t, first) {
			t.Fatal("repeated extraction of the same article changed")
		}
	}
	if e.Limits() != limits {
		t.Fatal("engine limits drifted across calls")
	}
}
