package observed

import (
	"sync"
	"testing"
	"time"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

var base = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

func obs(competition domain.Competition, key, name, team, role string, asOf time.Time) domain.Observation {
	return domain.Observation{Competition: competition, Team: team, Role: role, Name: name, Key: key, AsOf: asOf}
}

// TestDisabledIndex pins ticket #17 acceptance criterion "core extraction
// must function with the index disabled and without external storage": the
// disabled (Noop) index stores nothing and always reports no observations, so
// a consumer using it (or using no index at all) gets identical results.
func TestDisabledIndex(t *testing.T) {
	n := Noop()
	n.Record(obs(domain.NFL, "ronnie harrison jr", "Ronnie Harrison Jr.", "nfl.miami", "rb", base))
	if n.Size() != 0 {
		t.Fatalf("disabled index stored %d observations, want 0", n.Size())
	}
	if got := n.Candidates(base, domain.NFL, "", "", "Harrison"); len(got) != 0 {
		t.Fatalf("disabled index returned candidates: %+v", got)
	}
	if _, ok, reason := n.Resolve(base, domain.NFL, "", "", "Harrison"); ok || reason != ResolveNoObservations {
		t.Fatalf("disabled index resolved: ok=%v reason=%q", ok, reason)
	}
	// A bounded index with Capacity <= 0 is also effectively disabled.
	z := NewBounded(Config{Capacity: 0, TTL: time.Hour})
	z.Record(obs(domain.NFL, "ronnie harrison jr", "Ronnie Harrison Jr.", "nfl.miami", "rb", base))
	if z.Size() != 0 {
		t.Fatalf("capacity-0 index stored %d observations, want 0", z.Size())
	}
}

// TestBoundedRecordAndLookup pins the happy path: an observation recorded for a
// person key is retrievable by a short mention and by contextual team/role
// filters, deterministically ordered.
func TestBoundedRecordAndLookup(t *testing.T) {
	idx := NewBounded(Config{TTL: 24 * time.Hour, Capacity: 100})
	idx.Record(obs(domain.NFL, "ronnie harrison jr", "Ronnie Harrison Jr.", "nfl.miami", "RB", base))
	idx.Record(obs(domain.NFL, "jj mccarthy", "J.J. McCarthy", "nfl.dolphins", "QB", base.Add(time.Hour)))

	// Surname-only mention resolves to the single compatible observation.
	o, ok, reason := idx.Resolve(base.Add(2*time.Hour), domain.NFL, "", "", "Harrison")
	if !ok || reason != ResolveUniqueHint {
		t.Fatalf("Harrison not resolved uniquely: ok=%v reason=%q", ok, reason)
	}
	if o.Key != "ronnie harrison jr" || o.Name != "Ronnie Harrison Jr." || o.Team != "nfl.miami" {
		t.Fatalf("unexpected resolved observation: %+v", o)
	}

	// Team filter narrows to the matching team only.
	if got := idx.Candidates(base, domain.NFL, "nfl.dolphins", "", "McCarthy"); len(got) != 1 || got[0].Key != "jj mccarthy" {
		t.Fatalf("team filter candidates wrong: %+v", got)
	}
	// Role filter: "qb" matches "QB" after normalization; a conflicting role
	// vetoes the observation.
	if got := idx.Candidates(base, domain.NFL, "", "QB", "McCarthy"); len(got) != 1 {
		t.Fatalf("role filter (matching) candidates wrong: %+v", got)
	}
	if got := idx.Candidates(base, domain.NFL, "", "RB", "McCarthy"); len(got) != 0 {
		t.Fatalf("role filter (conflicting) should be empty: %+v", got)
	}
}

// TestAmbiguousSurname pins the ticket #17 examples: a surname observed with
// two teams (two distinct people) or two people remains unresolved — the index
// returns every compatible hint and never picks one.
func TestAmbiguousSurname(t *testing.T) {
	idx := NewBounded(Config{TTL: 24 * time.Hour, Capacity: 100})
	// Two distinct people share the surname "Smith" under two different teams.
	idx.Record(obs(domain.NFL, "john smith", "John Smith", "nfl.dolphins", "WR", base))
	idx.Record(obs(domain.NFL, "jane smith", "Jane Smith", "nfl.bucs", "QB", base.Add(time.Minute)))

	if _, ok, reason := idx.Resolve(base, domain.NFL, "", "", "Smith"); ok || reason != ResolveMultipleHints {
		t.Fatalf("shared surname must be ambiguous: ok=%v reason=%q", ok, reason)
	}
	if got := idx.Candidates(base, domain.NFL, "", "", "Smith"); len(got) != 2 {
		t.Fatalf("want 2 compatible hints, got %+v", got)
	}
	// A team filter disambiguates to exactly one.
	o, ok, reason := idx.Resolve(base, domain.NFL, "nfl.bucs", "", "Smith")
	if !ok || reason != ResolveUniqueHint || o.Key != "jane smith" {
		t.Fatalf("team disambiguation failed: ok=%v reason=%q obs=%+v", ok, reason, o)
	}
}

// TestTeamChange pins the ticket #17 example "a player changes team": re-
// recording the same (competition, person key) with a new team refreshes the
// observation to the new team — the person is not ambiguous because of their
// own move, and the stale team is no longer returned.
func TestTeamChange(t *testing.T) {
	idx := NewBounded(Config{TTL: 24 * time.Hour, Capacity: 100})
	idx.Record(obs(domain.NFL, "jjuju smith", "JuJu Smith", "nfl.dolphins", "WR", base))
	// The player is traded to a new team; the caller re-records the same key.
	idx.Record(obs(domain.NFL, "jjuju smith", "JuJu Smith", "nfl.bucs", "WR", base.Add(2*time.Hour)))

	if idx.Size() != 1 {
		t.Fatalf("team change must keep one slot per person key, got size %d", idx.Size())
	}
	o, ok, reason := idx.Resolve(base.Add(2*time.Hour), domain.NFL, "", "", "Smith")
	if !ok || reason != ResolveUniqueHint {
		t.Fatalf("player with a team change must not be ambiguous: ok=%v reason=%q", ok, reason)
	}
	if o.Team != "nfl.bucs" {
		t.Fatalf("team change not applied: got team %q, want nfl.bucs", o.Team)
	}
	// The stale team no longer yields a hint.
	if got := idx.Candidates(base, domain.NFL, "nfl.dolphins", "", "Smith"); len(got) != 0 {
		t.Fatalf("stale team observation must be superseded: %+v", got)
	}
}

// TestSuffixNeverCollapses pins that generation suffixes are identity-bearing:
// "Harrison Jr." matches only a "Jr." observation, never a "Sr." one.
func TestSuffixNeverCollapses(t *testing.T) {
	idx := NewBounded(Config{TTL: 24 * time.Hour, Capacity: 100})
	idx.Record(obs(domain.NFL, "ronnie harrison jr", "Ronnie Harrison Jr.", "nfl.lions", "S", base))
	if _, ok, reason := idx.Resolve(base, domain.NFL, "", "", "Harrison Sr."); ok || reason != ResolveNoCompatible {
		t.Fatalf("Sr. mention must not match a Jr. observation: ok=%v reason=%q", ok, reason)
	}
	if _, ok, reason := idx.Resolve(base, domain.NFL, "", "", "Harrison Jr."); !ok || reason != ResolveUniqueHint {
		t.Fatalf("Jr. mention must match the Jr. observation: ok=%v reason=%q", ok, reason)
	}
}

// TestInitialsCompatibility pins that an initials-only mention matches an
// initials+surname observation by prefix, and that a different-initial mention
// is not compatible.
func TestInitialsCompatibility(t *testing.T) {
	idx := NewBounded(Config{TTL: 24 * time.Hour, Capacity: 100})
	idx.Record(obs(domain.NFL, "jj mccarthy", "J.J. McCarthy", "nfl.dolphins", "QB", base))
	if _, ok, reason := idx.Resolve(base, domain.NFL, "", "", "J.J."); !ok || reason != ResolveUniqueHint {
		t.Fatalf("J.J. must match J.J. McCarthy: ok=%v reason=%q", ok, reason)
	}
	if _, ok, reason := idx.Resolve(base, domain.NFL, "", "", "K.K."); ok || reason != ResolveNoCompatible {
		t.Fatalf("K.K. must not match J.J. McCarthy: ok=%v reason=%q", ok, reason)
	}
	// An initial+surname mention matches by surname and initial prefix.
	idx.Record(obs(domain.NFL, "john smith", "John Smith", "nfl.dolphins", "WR", base))
	if _, ok, reason := idx.Resolve(base, domain.NFL, "nfl.dolphins", "", "J. Smith"); !ok || reason != ResolveUniqueHint {
		t.Fatalf("J. Smith must match John Smith: ok=%v reason=%q", ok, reason)
	}
}

// TestReasonCodes pins the four explicit Resolve outcome codes: no observation
// in the competition, no compatible observation, unique, and multiple.
func TestReasonCodes(t *testing.T) {
	idx := NewBounded(Config{TTL: 24 * time.Hour, Capacity: 100})
	// Empty index: no observation at all.
	if _, ok, reason := idx.Resolve(base, domain.NFL, "", "", "Smith"); ok || reason != ResolveNoObservations {
		t.Fatalf("empty index reason: ok=%v reason=%q", ok, reason)
	}
	// A non-empty competition with an incompatible mention: no compatible.
	idx.Record(obs(domain.NFL, "ronnie harrison jr", "Ronnie Harrison Jr.", "nfl.lions", "S", base))
	if _, ok, reason := idx.Resolve(base, domain.NFL, "", "", "Smith"); ok || reason != ResolveNoCompatible {
		t.Fatalf("incompatible mention reason: ok=%v reason=%q", ok, reason)
	}
	// A different competition has no observations even though another one does.
	if _, ok, reason := idx.Resolve(base, domain.NCAA, "", "", "Harrison"); ok || reason != ResolveNoObservations {
		t.Fatalf("other competition reason: ok=%v reason=%q", ok, reason)
	}
}

// TestTTLLBoundary pins the documented expiry boundary: an observation is live
// strictly before AsOf+TTL and expired at exactly the boundary.
func TestTTLLBoundary(t *testing.T) {
	const ttl = 3 * time.Hour
	idx := NewBounded(Config{TTL: ttl, Capacity: 100})
	idx.Record(obs(domain.NFL, "ronnie harrison jr", "Ronnie Harrison Jr.", "nfl.lions", "S", base))

	// Live just before the boundary.
	if got := idx.Candidates(base.Add(ttl-time.Second), domain.NFL, "", "", "Harrison"); len(got) != 1 {
		t.Fatalf("observation must be live just before the boundary: %+v", got)
	}
	// Expired exactly at the boundary.
	if got := idx.Candidates(base.Add(ttl), domain.NFL, "", "", "Harrison"); len(got) != 0 {
		t.Fatalf("observation must expire at exactly AsOf+TTL: %+v", got)
	}
	// Prune removes the expired observation (Size counts stored, not live).
	idx.Prune(base.Add(ttl))
	if idx.Size() != 0 {
		t.Fatalf("prune must remove expired observations, size=%d", idx.Size())
	}
	// TTL <= 0 means no time-based expiry.
	noTTL := NewBounded(Config{TTL: 0, Capacity: 100})
	noTTL.Record(obs(domain.NFL, "ann brown", "Ann Brown", "nfl.x", "", base))
	if got := noTTL.Candidates(base.Add(1000*time.Hour), domain.NFL, "", "", "Brown"); len(got) != 1 {
		t.Fatalf("TTL<=0 must not expire observations: %+v", got)
	}
}

// TestDeterministicEviction pins that over-capacity eviction removes the
// oldest observations first, with ties broken by (competition, person key), so
// the surviving set is deterministic for fixed inputs.
func TestDeterministicEviction(t *testing.T) {
	idx := NewBounded(Config{TTL: 0, Capacity: 3})
	// Insert in an order that would be non-deterministic if eviction depended
	// on insertion order; eviction must depend only on AsOf (then key).
	idx.Record(obs(domain.NFL, "d d", "D D", "nfl.x", "", base.Add(3*time.Hour)))
	idx.Record(obs(domain.NFL, "b b", "B B", "nfl.x", "", base.Add(1*time.Hour)))
	idx.Record(obs(domain.NFL, "c c", "C C", "nfl.x", "", base.Add(2*time.Hour)))
	// Adding D (new) would exceed capacity; the oldest (B, AsOf base+1h) evicts.
	idx.Record(obs(domain.NFL, "e e", "E E", "nfl.x", "", base.Add(4*time.Hour)))
	if idx.Size() != 3 {
		t.Fatalf("capacity not enforced, size=%d", idx.Size())
	}
	got := keys(idx.Candidates(base, domain.NFL, "", "", ""))
	want := []string{"c c", "d d", "e e"}
	if len(got) != len(want) {
		t.Fatalf("survivors %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("survivors %v, want %v", got, want)
		}
	}
}

// TestEvictionTieBreak pins the deterministic tie-break: two observations with
// the same AsOf evict the one with the smaller (competition, person key).
func TestEvictionTieBreak(t *testing.T) {
	idx := NewBounded(Config{TTL: 0, Capacity: 2})
	idx.Record(obs(domain.NFL, "bb bb", "B B", "nfl.x", "", base)) // older comp, same asof
	idx.Record(obs(domain.NFL, "aa aa", "A A", "nfl.x", "", base)) // same asof, smaller key
	// Insert a third (same AsOf) → must evict the smallest key among the tied
	// oldest ("aa aa").
	idx.Record(obs(domain.NFL, "cc cc", "C C", "nfl.x", "", base))
	got := keys(idx.Candidates(base, domain.NFL, "", "", ""))
	want := []string{"bb bb", "cc cc"}
	if len(got) != len(want) {
		t.Fatalf("survivors %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("tie-break survivors %v, want %v", got, want)
		}
	}
}

// TestDeterministicOrder pins that Candidates returns a stable, sorted order
// (person key, then team, then role) independent of insertion or map order.
func TestDeterministicOrder(t *testing.T) {
	mk := func() []domain.Observation {
		idx := NewBounded(Config{TTL: 0, Capacity: 100})
		// Insert in a scrambled order.
		idx.Record(obs(domain.NFL, "zz z", "Z Z", "nfl.x", "RB", base))
		idx.Record(obs(domain.NFL, "aa a", "A A", "nfl.y", "QB", base))
		idx.Record(obs(domain.NFL, "mm m", "M M", "nfl.x", "WR", base))
		return idx.Candidates(base, domain.NFL, "", "", "")
	}
	a := mk()
	b := mk()
	if len(a) != 3 {
		t.Fatalf("want 3 candidates, got %d", len(a))
	}
	for i := range a {
		if a[i].Key != b[i].Key || a[i].Team != b[i].Team {
			t.Fatalf("ordering not deterministic: %v vs %v", a, b)
		}
	}
	// Sorted by key first.
	if a[0].Key >= a[1].Key || a[1].Key >= a[2].Key {
		t.Fatalf("candidates not sorted by key: %v", a)
	}
}

// TestConcurrentUse is a race-detector smoke test: the reference implementation
// must be safe for concurrent use by the owning consumer (documented
// concurrency/state-ownership contract of ticket #17).
func TestConcurrentUse(t *testing.T) {
	idx := NewBounded(Config{TTL: time.Hour, Capacity: 1000})
	var wg sync.WaitGroup
	for g := 0; g < 16; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 200; i++ {
				k := "player " + string(rune('a'+g))
				idx.Record(obs(domain.NFL, k, k, "nfl.x", "RB", base.Add(time.Duration(i)*time.Minute)))
				_ = idx.Candidates(base, domain.NFL, "", "", k)
				_, _, _ = idx.Resolve(base, domain.NFL, "", "", k)
				if i%50 == 0 {
					idx.Prune(base)
					_ = idx.Size()
				}
			}
		}(g)
	}
	wg.Wait()
}

func keys(os []domain.Observation) []string {
	out := make([]string, 0, len(os))
	for _, o := range os {
		out = append(out, o.Key)
	}
	return out
}
