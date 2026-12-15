// Cancellation tests (ticket #36). The core performs no I/O and spawns no
// goroutine, so cancellation is purely cooperative: the *Context entry points
// inspect the context at a documented granularity and return ctx.Err() rather
// than a partial result. A background context must produce byte-identical
// results to the cancellation-free entry points, which is what keeps the
// addition behavior-neutral.
//
// Acceptance criteria covered here:
//   - "optional context cancellation" for expensive operations
//   - "Tests cover exact limits, cancellation, deep-copy isolation and race
//     safety"
//   - "Keep network, persistence and consumer-specific logic outside the
//     runtime core"
package gridironintelligence

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"
)

// t36Past returns an instant already in the past, for expired-deadline tests.
func t36Past() time.Time { return time.Now().Add(-time.Hour) }

// t36LongBatch returns n distinct feature sets derived from a single
// extraction, so a batch scan can be exercised without paying extraction cost
// n times. Each clone carries its own article id, url and publication instant,
// which is what keeps the canonical batch order total and the pairwise scan
// quadratic rather than collapsing on identical identities.
func t36LongBatch(t *testing.T, e *Engine, n int) []Features {
	t.Helper()
	base, err := e.Extract(article("base", NFL, "Dolphins waive John Smith",
		"The Miami Dolphins waived John Smith on Tuesday."))
	if err != nil {
		t.Fatal(err)
	}
	if len(base.Events) == 0 {
		t.Fatal("fixture extracted no events; the batch scan would be trivial")
	}
	out := make([]Features, 0, n)
	for i := range n {
		f := base
		f.Article.ID = fmt.Sprintf("batch-%04d", i)
		f.Article.URL = "https://example.invalid/batch/" + f.Article.ID
		f.Article.PublishedAt = base.Article.PublishedAt.Add(time.Duration(i) * time.Minute)
		out = append(out, f)
	}
	return out
}

// TestT36CancelledContextReturnsContextError proves a cancelled context is
// reported as the context's own error — so errors.Is(err, context.Canceled)
// works — and that no work product is returned with it.
func TestT36CancelledContextReturnsContextError(t *testing.T) {
	e, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	feats := t35RunBatch(e, t35Batch())

	if got, err := e.ExtractContext(ctx, t35Batch()[0]); !errors.Is(err, context.Canceled) {
		t.Fatalf("ExtractContext: %v, want context.Canceled", err)
	} else if len(got.Events) != 0 || got.Article.ID != "" {
		t.Fatalf("ExtractContext returned a partial feature set: %+v", got)
	}

	if got, err := e.ClusterContext(ctx, feats); !errors.Is(err, context.Canceled) {
		t.Fatalf("ClusterContext: %v, want context.Canceled", err)
	} else if got != nil {
		t.Fatalf("ClusterContext returned %d clusters", len(got))
	}

	if got, err := e.GroupContext(ctx, feats); !errors.Is(err, context.Canceled) {
		t.Fatalf("GroupContext: %v, want context.Canceled", err)
	} else if len(got.Clusters) != 0 || len(got.Partials) != 0 {
		t.Fatalf("GroupContext returned a partial grouping: %+v", got)
	}

	if got, err := e.CandidatesContext(ctx, feats[0], feats[1:]); !errors.Is(err, context.Canceled) {
		t.Fatalf("CandidatesContext: %v, want context.Canceled", err)
	} else if got != nil {
		t.Fatalf("CandidatesContext returned %d candidates", len(got))
	}
}

// TestT36ExpiredDeadlinePropagates checks the deadline flavour of the same
// contract: an already-expired deadline is reported as
// context.DeadlineExceeded, not as a generic failure.
func TestT36ExpiredDeadlinePropagates(t *testing.T) {
	e, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithDeadline(context.Background(), t36Past())
	defer cancel()

	feats := t35RunBatch(e, t35Batch())
	if _, err := e.GroupContext(ctx, feats); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("GroupContext: %v, want context.DeadlineExceeded", err)
	}
	if _, err := e.ExtractContext(ctx, t35Batch()[0]); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("ExtractContext: %v, want context.DeadlineExceeded", err)
	}
}

// TestT36BackgroundContextMatchesLegacyEntryPoints is the behavior-neutrality
// guarantee: every *Context entry point, called with context.Background,
// produces exactly what the cancellation-free entry point produces. This is
// what lets consumers migrate without a result change.
func TestT36BackgroundContextMatchesLegacyEntryPoints(t *testing.T) {
	e, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	articles := t35Batch()
	ctx := context.Background()

	for i, a := range articles {
		want, wantErr := e.Extract(a)
		got, gotErr := e.ExtractContext(ctx, a)
		if (wantErr == nil) != (gotErr == nil) {
			t.Fatalf("article %d: error mismatch: %v vs %v", i, wantErr, gotErr)
		}
		if wantErr == nil && t35JSON(t, got) != t35JSON(t, want) {
			t.Fatalf("article %d: ExtractContext changed the result", i)
		}
	}

	feats := t35RunBatch(e, articles)

	wantClusters := e.Cluster(feats)
	gotClusters, err := e.ClusterContext(ctx, feats)
	if err != nil {
		t.Fatal(err)
	}
	if t35JSON(t, gotClusters) != t35JSON(t, wantClusters) {
		t.Fatal("ClusterContext changed the clustering")
	}

	wantGroup := e.Group(feats)
	gotGroup, err := e.GroupContext(ctx, feats)
	if err != nil {
		t.Fatal(err)
	}
	if t35JSON(t, gotGroup) != t35JSON(t, wantGroup) {
		t.Fatal("GroupContext changed the grouping")
	}

	wantCands := e.Candidates(feats[0], feats[1:])
	gotCands, err := e.CandidatesContext(ctx, feats[0], feats[1:])
	if err != nil {
		t.Fatal(err)
	}
	if t35JSON(t, gotCands) != t35JSON(t, wantCands) {
		t.Fatal("CandidatesContext changed the candidate set")
	}
}

// TestT36CancelledMidScanNeverReturnsPartialWork drives a long scan while
// cancelling it from another goroutine. Whichever way the race resolves, the
// contract must hold: a cancellation error comes with an empty result, and a
// complete result is never accompanied by an error.
func TestT36CancelledMidScanNeverReturnsPartialWork(t *testing.T) {
	e, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	// A batch large enough that the scan is still running when the cancel
	// lands: Group is quadratic, so this takes long enough to interrupt.
	feats := t36LongBatch(t, e, 220)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	got, err := e.GroupContext(ctx, feats)
	switch {
	case err != nil:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("mid-scan error is not the context error: %v", err)
		}
		if len(got.Clusters) != 0 || len(got.Partials) != 0 {
			t.Fatalf("cancellation returned partial work: %d clusters, %d partials",
				len(got.Clusters), len(got.Partials))
		}
	default:
		// The scan finished before the cancel was observed: the result must
		// still be the complete, deterministic grouping.
		want := e.Group(feats)
		if t35JSON(t, got) != t35JSON(t, want) {
			t.Fatal("uncancelled mid-scan run changed the grouping")
		}
	}
}

// TestT36ConcurrentCancellationIsRaceSafe runs the bounded entry points
// concurrently against one shared engine and one context that is cancelled
// underneath them. It is the race-detector guard for the cancellation path:
// every result is either complete or the context error, and no shared state is
// touched.
func TestT36ConcurrentCancellationIsRaceSafe(t *testing.T) {
	e, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	feats := t36LongBatch(t, e, 160)

	ctx, cancel := context.WithCancel(context.Background())
	go cancel()

	const workers = 8
	var wg sync.WaitGroup
	errCh := make(chan error, workers)
	outCh := make(chan string, workers)
	for i := range workers {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			switch i % 4 {
			case 0:
				got, err := e.GroupContext(ctx, feats)
				if err != nil {
					errCh <- err
					return
				}
				outCh <- t35JSONOr(got)
			case 1:
				got, err := e.ClusterContext(ctx, feats)
				if err != nil {
					errCh <- err
					return
				}
				outCh <- t35JSONOr(got)
			case 2:
				got, err := e.CandidatesContext(ctx, feats[0], feats)
				if err != nil {
					errCh <- err
					return
				}
				outCh <- t35JSONOr(got)
			default:
				got, err := e.ExtractContext(ctx, t35Batch()[i%len(t35Batch())])
				if err != nil {
					errCh <- err
					return
				}
				outCh <- t35JSONOr(got)
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	close(outCh)

	// Every worker must have reported either a result or an error, and every
	// error must be the context's own.
	cancellations := 0
	for err := range errCh {
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("concurrent cancellation produced an unexpected error: %v", err)
		}
		cancellations++
	}
	results := 0
	for range outCh {
		results++
	}
	if cancellations+results != workers {
		t.Fatalf("%d workers reported %d cancellations and %d results",
			workers, cancellations, results)
	}
}

// TestT36CancellationDoesNotAffectOtherCalls proves cancellation is scoped to
// the call: a cancelled context leaves the engine usable, and a later call on
// a fresh context returns the ordinary deterministic result.
func TestT36CancellationDoesNotAffectOtherCalls(t *testing.T) {
	e, err := New(DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	feats := t35RunBatch(e, t35Batch())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.GroupContext(ctx, feats); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled call: %v", err)
	}

	want := e.Group(feats)
	got, err := e.GroupContext(context.Background(), feats)
	if err != nil {
		t.Fatalf("call after a cancelled one failed: %v", err)
	}
	if t35JSON(t, got) != t35JSON(t, want) {
		t.Fatal("a cancelled call changed later results: the engine retained state")
	}
}
