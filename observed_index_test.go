package gridironintelligence

import (
	"reflect"
	"testing"
	"time"
)

var obsBase = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func obsOf(key, name, team, role string, asOf time.Time) Observation {
	return Observation{Competition: NFL, Team: team, Role: role, Name: name, Key: key, AsOf: asOf}
}

// TestObservedIndexDisabledParity pins ticket #17 acceptance criterion "core
// extraction must function with the index disabled and without external
// storage": the observed-person index is a separate, optional, consumer-owned
// component and is never consulted by Engine.Extract. Recording observations
// (or not) leaves extraction output byte-for-byte identical, and the disabled
// index reports no observations.
func TestObservedIndexDisabledParity(t *testing.T) {
	e := newEngine(t)
	a := article("a", NFL, "Dolphins sign John Smith and Jane Smith",
		"The Dolphins waived Smith. The Dolphins placed John Smith on injured reserve.")

	before := extract(t, e, a)

	// A consumer records many observations in a bounded index and a disabled
	// index; extraction is unaffected either way.
	bounded := NewBoundedObservedPersonIndex(ObservedPersonConfig{TTL: 24 * time.Hour, Capacity: 10})
	bounded.Record(obsOf("john smith", "John Smith", "nfl.dolphins", "WR", obsBase))
	bounded.Record(obsOf("jane smith", "Jane Smith", "nfl.bucs", "QB", obsBase.Add(time.Minute)))
	bounded.Record(obsOf("adam schefter", "Adam Schefter", "", "Reporter", obsBase.Add(2*time.Minute)))

	disabled := NoopObservedPersonIndex()
	disabled.Record(obsOf("john smith", "John Smith", "nfl.dolphins", "WR", obsBase))
	if disabled.Size() != 0 {
		t.Fatalf("disabled index stored %d observations, want 0", disabled.Size())
	}

	after := extract(t, e, a)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("extraction changed because an index was present:\nbefore: %+v\nafter:  %+v", before, after)
	}

	// The bounded index still answers as a hint store, independent of extraction.
	if _, ok, reason := bounded.Resolve(obsBase, NFL, "", "", "Smith"); ok || reason != ObservationMultipleHints {
		t.Fatalf("two Smiths must stay ambiguous in the index: ok=%v reason=%q", ok, reason)
	}
	if _, ok, reason := bounded.Resolve(obsBase, NFL, "nfl.bucs", "", "Smith"); !ok || reason != ObservationUniqueHint {
		t.Fatalf("team filter must disambiguate in the index: ok=%v reason=%q", ok, reason)
	}
}

// TestObservedIndexPublicSurface pins the public facade: the exported
// Observation value, the bounded constructor, the disabled constructor, and the
// hint-only Resolve/Candidates contract with explicit as-of/query times.
func TestObservedIndexPublicSurface(t *testing.T) {
	idx := NewBoundedObservedPersonIndex(ObservedPersonConfig{TTL: 2 * time.Hour, Capacity: 5})
	idx.Record(Observation{Competition: NFL, Team: "nfl.dolphins", Role: "QB", Name: "J.J. McCarthy", Key: "jj mccarthy", AsOf: obsBase})

	// Unique hint by initials + surname.
	o, ok, reason := idx.Resolve(obsBase, NFL, "", "", "McCarthy")
	if !ok || reason != ObservationUniqueHint || o.Key != "jj mccarthy" {
		t.Fatalf("McCarthy resolution: ok=%v reason=%q obs=%+v", ok, reason, o)
	}

	// Team filter mismatch → no compatible observation.
	if _, ok, reason := idx.Resolve(obsBase, NFL, "nfl.bucs", "", "McCarthy"); ok || reason != ObservationNoCompatible {
		t.Fatalf("team mismatch reason: ok=%v reason=%q", ok, reason)
	}

	// Exactly at the TTL boundary the observation has expired.
	if got := idx.Candidates(obsBase.Add(2*time.Hour), NFL, "", "", "McCarthy"); len(got) != 0 {
		t.Fatalf("observation must be expired at the TTL boundary: %+v", got)
	}

	// Invalid records are ignored: empty key or invalid competition.
	idx.Record(Observation{Competition: NFL, Key: "", Name: "No Key", AsOf: obsBase})
	idx.Record(Observation{Competition: "XXL", Key: "bad comp", Name: "Bad Comp", AsOf: obsBase})
	if _, ok, _ := idx.Resolve(obsBase, NFL, "", "", "Bad Comp"); ok {
		t.Fatalf("invalid observations must not be stored")
	}
}

// TestObservedIndexDeterministic pins that a fixed sequence of operations with
// fixed times yields identical, ordered results on repeated runs — the
// determinism guarantee for fixed inputs/configuration.
func TestObservedIndexDeterministic(t *testing.T) {
	build := func() []Observation {
		idx := NewBoundedObservedPersonIndex(ObservedPersonConfig{TTL: 24 * time.Hour, Capacity: 3})
		idx.Record(obsOf("c c", "C C", "nfl.x", "RB", obsBase.Add(2*time.Hour)))
		idx.Record(obsOf("a a", "A A", "nfl.x", "QB", obsBase))
		idx.Record(obsOf("b b", "B B", "nfl.x", "WR", obsBase.Add(time.Hour)))
		idx.Record(obsOf("d d", "D D", "nfl.x", "S", obsBase.Add(3*time.Hour)))
		return idx.Candidates(obsBase, NFL, "", "", "")
	}
	first := build()
	for i := 0; i < 5; i++ {
		if again := build(); !reflect.DeepEqual(first, again) {
			t.Fatalf("observed index not deterministic:\n%+v\nvs\n%+v", again, first)
		}
	}
}
