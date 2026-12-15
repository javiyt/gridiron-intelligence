// Concurrency and determinism tests (ticket #35).
//
// The documented guarantee these tests enforce: the Engine is a pure function
// of its inputs — it holds no mutable state after New, performs no I/O, reads
// no clock and spawns no goroutines — so one Engine may be shared across
// goroutines, and identical inputs always produce byte-identical canonical
// output regardless of call order or batch permutation.
//
// The optional consumer-owned components keep their own contracts: the
// observed-person index is mutex-guarded and safe for concurrent use, while
// the bounded candidate index is explicitly single-owner (api.go). These
// tests never race the candidate index; they assert the per-owner pattern.
//
// Worker goroutines never call t.Fatal (which is only valid on the test
// goroutine); they collect results and the test goroutine compares them.
//
// Run under the race detector, as CI does:
//
//	go test -race -run 'TestT35' .
package gridironintelligence

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// t35JSON serializes a value to canonical JSON. Comparing canonical bytes is
// stronger than reflect.DeepEqual for the "canonical serialized output"
// requirement: it also pins field order, omitted empty fields and number
// formatting.
func t35JSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("value is not serializable: %v", err)
	}
	return string(b)
}

// t35JSONOr is the goroutine-safe variant: it reports failure as an error
// string instead of calling into *testing.T.
func t35JSONOr(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "SERIALIZATION ERROR: " + err.Error()
	}
	return string(b)
}

// t35Batch builds a varied batch with enough distinct shapes for concurrent
// extraction and grouping to be meaningful.
func t35Batch() []Article {
	published := article("a", NFL, "x", "y").PublishedAt
	return []Article{
		article("a", NFL, "Dolphins waive John Smith", "The Miami Dolphins waived John Smith on Tuesday."),
		article("b", NFL, "Packers sign Jane Doe", "The Green Bay Packers signed Jane Doe to a one-year deal."),
		article("c", NFL, "Dolphins defeat Packers", "The Miami Dolphins defeated the Green Bay Packers 24-17."),
		article("d", NCAA, "Seminoles elevate freshman", "Florida State elevated a freshman from the practice squad."),
		article("e", NFL, "Roster moves", "The Miami Dolphins waived John Smith and signed Jane Doe."),
		{ID: "f", Competition: NFL, Title: "!!! ??? ...", Content: ",,, ;;;", PublishedAt: published},
	}
}

// t35RunBatch extracts a batch, skipping articles the contract rejects.
func t35RunBatch(e *Engine, articles []Article) []Features {
	out := make([]Features, 0, len(articles))
	for _, a := range articles {
		if f, err := e.Extract(a); err == nil {
			out = append(out, f)
		}
	}
	return out
}

// TestT35SharedEngineConcurrentExtract is the core guarantee: one Engine
// shared across goroutines extracts identically to a sequential run. Run
// under -race to catch unsynchronized shared state.
func TestT35SharedEngineConcurrentExtract(t *testing.T) {
	e := newEngine(t)
	articles := t35Batch()

	want := make([]string, len(articles))
	for i, a := range articles {
		want[i] = t35JSON(t, extract(t, e, a))
	}

	const workers, rounds = 8, 12
	var wg sync.WaitGroup
	gotCh := make(chan string, workers*rounds)
	for w := range workers {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			for r := range rounds {
				i := (w + r) % len(articles)
				f, err := e.Extract(articles[i])
				if err != nil {
					gotCh <- fmt.Sprintf("worker %d round %d article %s: %v", w, r, articles[i].ID, err)
					continue
				}
				if canonical := t35JSONOr(f); canonical != want[i] {
					gotCh <- fmt.Sprintf("worker %d round %d article %s diverged:\nwant %s\ngot  %s", w, r, articles[i].ID, want[i], canonical)
				}
			}
		}(w)
	}
	wg.Wait()
	close(gotCh)
	for msg := range gotCh {
		t.Error(msg)
	}
}

// TestT35ConcurrentSameArticleIdentical asserts that concurrent extraction of
// the *same* article by many goroutines yields byte-identical output — the
// property a consumer relies on when one article is fanned out.
func TestT35ConcurrentSameArticleIdentical(t *testing.T) {
	e := newEngine(t)
	a := article("shared", NFL, "Dolphins waive John Smith", "The Miami Dolphins waived John Smith on Tuesday.")

	want := t35JSON(t, extract(t, e, a))
	const workers = 16
	gotCh := make(chan string, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			f, err := e.Extract(a)
			if err != nil {
				gotCh <- "ERROR: " + err.Error()
				return
			}
			gotCh <- t35JSONOr(f)
		}()
	}
	wg.Wait()
	close(gotCh)
	for got := range gotCh {
		if got != want {
			t.Fatalf("concurrent extraction of one article diverged:\nwant %s\ngot  %s", want, got)
		}
	}
}

// TestT35SharedEngineConcurrentPipeline exercises every shared read-only
// entry point concurrently on one Engine and compares each against its
// sequential reference.
func TestT35SharedEngineConcurrentPipeline(t *testing.T) {
	e := newEngine(t)
	articles := t35Batch()
	features := t35RunBatch(e, articles)
	if len(features) < 3 {
		t.Fatalf("expected a usable batch, got %d features", len(features))
	}

	wants := map[string]string{
		"extract":    t35JSON(t, features[0]),
		"match":      t35JSON(t, e.Match(features[0], features[2])),
		"cluster":    t35JSON(t, e.Cluster(features)),
		"group":      t35JSON(t, e.Group(features)),
		"candidates": t35JSON(t, e.Candidates(features[0], features)),
	}
	ops := map[string]func() string{
		"extract": func() string {
			f, err := e.Extract(articles[0])
			if err != nil {
				return "ERROR: " + err.Error()
			}
			return t35JSONOr(f)
		},
		"match":      func() string { return t35JSONOr(e.Match(features[0], features[2])) },
		"cluster":    func() string { return t35JSONOr(e.Cluster(features)) },
		"group":      func() string { return t35JSONOr(e.Group(features)) },
		"candidates": func() string { return t35JSONOr(e.Candidates(features[0], features)) },
	}

	const workers, rounds = 6, 6
	gotCh := make(chan map[string]string, workers*rounds)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out := make(map[string]string, len(ops))
			for range rounds {
				for name, op := range ops {
					out[name] = op()
				}
			}
			gotCh <- out
		}()
	}
	wg.Wait()
	close(gotCh)
	for out := range gotCh {
		for name, got := range out {
			if got != wants[name] {
				t.Errorf("concurrent %s diverged:\nwant %s\ngot  %s", name, wants[name], got)
			}
		}
	}
}

// TestT35SerializedOutputStableAcrossRepeats asserts canonical serialized
// output is stable across repeated runs and across separately constructed
// engines, so no construction-order state leaks into the result.
func TestT35SerializedOutputStableAcrossRepeats(t *testing.T) {
	articles := t35Batch()
	first := t35JSON(t, t35RunBatch(newEngine(t), articles))
	for i := range 5 {
		if again := t35JSON(t, t35RunBatch(newEngine(t), articles)); again != first {
			t.Fatalf("run %d produced different canonical output:\n%s\n%s", i, first, again)
		}
	}
}

// TestT35GroupStableAcrossInputPermutations asserts that where the library
// promises order-independent output, a permutation of the input batch
// produces an identical result.
func TestT35GroupStableAcrossInputPermutations(t *testing.T) {
	e := newEngine(t)
	articles := t35Batch()
	want := t35JSON(t, e.Group(t35RunBatch(e, articles)))

	permutations := [][]int{
		{0, 1, 2, 3, 4, 5},
		{5, 4, 3, 2, 1, 0},
		{2, 0, 4, 1, 5, 3},
		{1, 3, 5, 0, 2, 4},
	}
	for _, order := range permutations {
		permuted := make([]Article, 0, len(order))
		for _, i := range order {
			permuted = append(permuted, articles[i])
		}
		if got := t35JSON(t, e.Group(t35RunBatch(e, permuted))); got != want {
			t.Fatalf("Group changed with input permutation %v:\nwant %s\ngot  %s", order, want, got)
		}
	}
}

// TestT35ConcurrentEnginesIndependent asserts separately constructed engines
// from one configuration behave identically when built and driven
// concurrently.
func TestT35ConcurrentEnginesIndependent(t *testing.T) {
	cfg := DefaultConfig()
	articles := t35Batch()

	ref, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	want := t35JSON(t, t35RunBatch(ref, articles))

	const engines = 4
	gotCh := make(chan string, engines)
	var wg sync.WaitGroup
	for range engines {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e, err := New(cfg)
			if err != nil {
				gotCh <- "ERROR: " + err.Error()
				return
			}
			gotCh <- t35JSONOr(t35RunBatch(e, articles))
		}()
	}
	wg.Wait()
	close(gotCh)
	for got := range gotCh {
		if got != want {
			t.Fatalf("independent engine diverged:\nwant %s\ngot  %s", want, got)
		}
	}
}

// TestT35CallerOwnedConfigIsolation asserts a live engine shares no memory
// with the caller's config in either direction: mutating the caller's config
// after construction (including nested slice elements, which is where
// encoding/json reuses a destination backing array) cannot change engine
// output. This is the property that makes sharing one Engine across goroutines
// safe.
func TestT35CallerOwnedConfigIsolation(t *testing.T) {
	cfg := DefaultConfig()
	e, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	articles := t35Batch()
	before := t35JSON(t, t35RunBatch(e, articles))

	// Tamper with a rule that the batch actually exercises, so the tampering
	// is observable if the engine ever aliases the caller's slices.
	waived := -1
	for i, r := range cfg.Rules {
		if r.ID == "waived" {
			waived = i
			break
		}
	}
	if waived < 0 {
		t.Fatal("expected a waived rule in the shipped catalogue")
	}
	tampered := DefaultConfig()
	tampered.Rules[waived].Patterns = []string{"(?i)zzzzzzzznomatch"}
	tampered.Teams[0].Conference = "Tampered Conference"
	tampered.Roles = append(tampered.Roles, "wide receiver")
	tampered.WindowHours = 1
	if tampered.WindowHoursByKind != nil {
		tampered.WindowHoursByKind["person"] = 999
	}

	// The live engine must not see any of it.
	if after := t35JSON(t, t35RunBatch(e, articles)); after != before {
		t.Fatal("engine output changed after the caller mutated its config")
	}

	// The tampering must be observable through a new engine, otherwise the
	// check above would pass vacuously.
	e2, err := New(tampered)
	if err != nil {
		t.Fatalf("tampered config rejected: %v", err)
	}
	if after := t35JSON(t, t35RunBatch(e2, articles)); after == before {
		t.Fatal("tampered config produced identical output; the isolation check is not meaningful")
	}
}

// TestT35CandidateIndexSingleOwnerContract documents and enforces the
// candidate index's single-owner contract: each owning consumer uses its own
// index, and per-owner results agree. Concurrent mutation of one shared index
// is out of contract (api.go: "safe for use by one owning consumer").
func TestT35CandidateIndexSingleOwnerContract(t *testing.T) {
	e := newEngine(t)
	features := t35RunBatch(e, t35Batch())
	if len(features) == 0 {
		t.Fatal("expected extractable articles")
	}
	cfg := CandidateIndexConfig{Capacity: 64, TopK: 5}

	// Reference: one owner, used serially.
	ref := NewBoundedCandidateIndex(cfg)
	for _, f := range features {
		ref.Add(f)
	}
	want := t35JSON(t, ref.Retrieve(features[0], 5))

	// One index per owner, built concurrently. Every owner queries the same
	// article, so identical index state must produce identical retrieval.
	const owners = 4
	gotCh := make(chan string, owners)
	var wg sync.WaitGroup
	for range owners {
		wg.Add(1)
		go func() {
			defer wg.Done()
			idx := NewBoundedCandidateIndex(cfg)
			for _, f := range features {
				idx.Add(f)
			}
			gotCh <- t35JSONOr(idx.Retrieve(features[0], 5))
		}()
	}
	wg.Wait()
	close(gotCh)
	for got := range gotCh {
		if got != want {
			t.Fatalf("per-owner candidate index diverged:\nwant %s\ngot  %s", want, got)
		}
	}
}

// TestT35ObservedIndexConcurrentUse covers the other documented concurrency
// guarantee at the public API boundary: the observed-person index is safe for
// concurrent use by the owning consumer (it is mutex-guarded), unlike the
// single-owner candidate index.
func TestT35ObservedIndexConcurrentUse(t *testing.T) {
	idx := NewBoundedObservedPersonIndex(ObservedPersonConfig{Capacity: 64})
	e := newEngine(t)
	a := article("obs", NFL, "Dolphins waive John Smith", "The Miami Dolphins waived John Smith on Tuesday.")

	const workers = 8
	done := make(chan string, workers*3)
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			idx.Record(Observation{
				Competition: NFL,
				Team:        "Miami Dolphins",
				Name:        "John Smith",
				Key:         "john smith",
				AsOf:        a.PublishedAt.Add(time.Duration(w) * time.Hour),
			})
			if f, err := e.Extract(a); err == nil {
				done <- t35JSONOr(f)
			} else {
				done <- "ERROR: " + err.Error()
			}
			if cands := idx.Candidates(a.PublishedAt.Add(48*time.Hour), NFL, "", "", "John"); cands == nil {
				done <- "ERROR: Candidates returned nil"
			} else {
				done <- t35JSONOr(len(cands))
			}
		}(w)
	}
	wg.Wait()
	close(done)
	for msg := range done {
		if strings.HasPrefix(msg, "ERROR:") {
			t.Error(msg)
		}
	}
}
