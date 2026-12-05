// Package observed implements the optional, caller-managed observed-person
// context index (ticket #17, ARCHITECTURE.md boundary B8).
//
// An observed-person context index is a bounded, in-memory store of
// *caller-supplied* observations about people seen in a competitive context
// (which team, which role, at which as-of time). Observations are hints only:
// they record what the caller saw and are never promoted to authoritative
// identity by the library. The index exists to let a consumer disambiguate
// short person mentions (a surname, initials, a surname+suffix) using
// contextual evidence the consumer has gathered across documents, where the
// library's own document-local resolution (ticket #15) cannot reach.
//
// The index is a value the consumer creates, owns and hands around explicitly;
// it is not a package-level global and it is not consulted by the runtime
// extraction core. Core extraction therefore functions with the index
// disabled and without any external storage: a consumer that never creates an
// index, or that uses Noop(), gets exactly the same extraction results as
// before the index existed.
//
// The bounded reference implementation (NewBounded) is deterministic for a
// fixed sequence of operations and fixed as-of / query times: observations
// are keyed by normalized person key within a competition, expire at an
// explicit TTL boundary, and are evicted deterministically (oldest as-of
// first, ties broken by competition then person key) when over capacity. It
// is safe for concurrent use by the owning consumer (guarded by a mutex); the
// library itself never spawns goroutines.
package observed

import (
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/normalization"
)

// Resolve outcome reasons for observation hints (ticket #17). These are the
// hint-level analogues of the ticket #15 document-local resolution reasons:
// an observation resolves to a single hint only when exactly one compatible,
// live observation remains; otherwise the index abstains with an explicit
// reason and never fabricates or guesses an identity.
const (
	// ResolveUniqueHint is returned when exactly one compatible, live
	// observation matches the query; it is returned together with that
	// observation as a hint (Resolved == true).
	ResolveUniqueHint = "unique_observation_hint"
	// ResolveNoObservations is returned when there is no live observation in
	// the queried competition at all (nothing to resolve against).
	ResolveNoObservations = "no_observation"
	// ResolveNoCompatible is returned when the competition holds live
	// observations but none is compatible with the mention and context
	// filters (team/role/mention).
	ResolveNoCompatible = "no_compatible_observation"
	// ResolveMultipleHints is returned when more than one compatible, live
	// observation matches; the mention is ambiguous and no identity is
	// returned. A surname observed with two teams or two people stays
	// unresolved for this reason.
	ResolveMultipleHints = "multiple_observation_hints"
)

// Index is the optional observed-person context index (ticket #17). It is a
// consumer-owned value that stores caller-supplied observations as hints and
// answers contextual queries against them. The contract is deliberately
// minimal so a consumer can substitute its own implementation (or Noop for a
// disabled index); the bounded in-memory reference implementation is
// NewBounded.
//
// All time-arguments are explicit (the consumer supplies the "now" it queries
// against), so behavior is deterministic for fixed inputs and fixed times —
// there is no hidden wall-clock dependency. Observations returned by
// Candidates or Resolve are hints only; a consumer decides whether to act on
// them, and the library never treats them as verified identity.
type Index interface {
	// Record adds or refreshes one observation. It is a no-op for an invalid
	// competition or empty person key, and for a disabled index (or a bounded
	// index with Capacity <= 0). Re-recording the same (Competition, Key)
	// replaces the stored observation with the caller's latest value, which is
	// how a player changing teams is represented.
	Record(obs domain.Observation)

	// Candidates returns the live observations in the queried competition that
	// are compatible with the optional context filters (team, role) and the
	// short mention, in a deterministic order (person key, then team, then
	// role). An empty mention applies no name constraint; an empty team or role
	// applies no filter for that field. Competition is mandatory. The result is
	// never nil (it may be empty). Observations are hints only.
	Candidates(now time.Time, competition domain.Competition, team, role, mention string) []domain.Observation

	// Resolve returns a single observation as a hint (ok == true) only when
	// exactly one compatible, live observation matches the query; otherwise it
	// returns a zero observation, ok == false and one of the Resolve* reasons.
	// It never fabricates an identity: the returned observation is always an
	// observation the caller recorded.
	Resolve(now time.Time, competition domain.Competition, team, role, mention string) (domain.Observation, bool, string)

	// Prune removes expired observations (at the documented TTL boundary) and
	// evicts the oldest observations deterministically until the index is back
	// within capacity. It is idempotent.
	Prune(now time.Time)

	// Size reports the number of observations currently stored (live or
	// expired, before a prune).
	Size() int
}

// Config bounds the reference implementation.
type Config struct {
	// TTL is the time-bounded lifetime of an observation relative to its
	// explicit AsOf timestamp. An observation is live at now iff
	// AsOf.Add(TTL).After(now) — it expires at exactly the boundary now ==
	// AsOf+TTL. A TTL <= 0 means no time-based expiry (observations only leave
	// the index through capacity eviction or an explicit Prune with capacity).
	TTL time.Duration
	// Capacity is the maximum number of observations the index holds across
	// all competitions. A Capacity <= 0 makes the index store nothing
	// (effectively disabled). When a new observation would exceed Capacity, the
	// stored observation with the oldest AsOf is evicted first (ties broken by
	// competition then person key, ascending).
	Capacity int
}

// NewBounded returns the bounded, in-memory reference implementation of
// Index. It is safe for concurrent use by the owning consumer.
func NewBounded(cfg Config) Index {
	return &bounded{ttl: cfg.TTL, cap: cfg.Capacity, m: make(map[string]domain.Observation)}
}

// Noop returns a disabled Index that stores nothing and always reports no
// observations. Using Noop (or never creating an index at all) leaves core
// extraction untouched — the disabled-mode parity guarantee of ticket #17.
func Noop() Index { return noop{} }

type noop struct{}

func (noop) Record(domain.Observation) {}
func (noop) Candidates(time.Time, domain.Competition, string, string, string) []domain.Observation {
	return []domain.Observation{}
}
func (noop) Resolve(time.Time, domain.Competition, string, string, string) (domain.Observation, bool, string) {
	return domain.Observation{}, false, ResolveNoObservations
}
func (noop) Prune(time.Time) {}
func (noop) Size() int       { return 0 }

// bounded is the bounded, in-memory reference implementation of Index.
// It owns all its state explicitly (no global mutable state) and guards it
// with a mutex so the owning consumer may share it across goroutines.
type bounded struct {
	mu  sync.Mutex
	ttl time.Duration
	cap int
	m   map[string]domain.Observation // slotKey(comp,key) -> observation
}

func (b *bounded) Record(o domain.Observation) {
	if !o.Competition.Valid() || o.Key == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.cap <= 0 {
		return
	}
	k := slotKey(o)
	if _, exists := b.m[k]; !exists && len(b.m) >= b.cap {
		b.evictOneLocked()
	}
	b.m[k] = o
}

func (b *bounded) Prune(now time.Time) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for k, o := range b.m {
		if !b.live(o, now) {
			delete(b.m, k)
		}
	}
	for len(b.m) > b.cap {
		b.evictOneLocked()
	}
}

func (b *bounded) Size() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.m)
}

// live reports whether observation o is live at now under the index TTL.
// TTL <= 0 means no time-based expiry.
func (b *bounded) live(o domain.Observation, now time.Time) bool {
	if b.ttl <= 0 {
		return true
	}
	return o.AsOf.Add(b.ttl).After(now)
}

// evictOneLocked removes the single stored observation with the oldest AsOf,
// breaking ties by slot key (competition then person key) ascending, so the
// eviction is deterministic for fixed stored state. The caller must hold mu.
func (b *bounded) evictOneLocked() {
	var bestKey string
	var best domain.Observation
	first := true
	for k, o := range b.m {
		if first || o.AsOf.Before(best.AsOf) || (o.AsOf.Equal(best.AsOf) && k < bestKey) {
			first = false
			bestKey = k
			best = o
		}
	}
	if !first {
		delete(b.m, bestKey)
	}
}

// slotKey is the identity of an observation slot: one slot per person key per
// competition. Team and role are contextual attributes of the slot (a player
// changing teams re-records the same slot), not part of the identity.
func slotKey(o domain.Observation) string {
	return string(o.Competition) + "\x00" + o.Key
}

func (b *bounded) Candidates(now time.Time, competition domain.Competition, team, role, mention string) []domain.Observation {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []domain.Observation{}
	for _, o := range b.m {
		if o.Competition != competition || !b.live(o, now) {
			continue
		}
		if team != "" && o.Team != team {
			continue
		}
		if role != "" && normRole(o.Role) != normRole(role) {
			continue
		}
		if !mentionCompatible(mention, o) {
			continue
		}
		out = append(out, o)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Key != out[j].Key {
			return out[i].Key < out[j].Key
		}
		if out[i].Team != out[j].Team {
			return out[i].Team < out[j].Team
		}
		return out[i].Role < out[j].Role
	})
	return out
}

func (b *bounded) Resolve(now time.Time, competition domain.Competition, team, role, mention string) (domain.Observation, bool, string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	var inComp int
	var compat []domain.Observation
	for _, o := range b.m {
		if o.Competition != competition || !b.live(o, now) {
			continue
		}
		inComp++
		if team != "" && o.Team != team {
			continue
		}
		if role != "" && normRole(o.Role) != normRole(role) {
			continue
		}
		if !mentionCompatible(mention, o) {
			continue
		}
		compat = append(compat, o)
	}
	switch {
	case inComp == 0:
		return domain.Observation{}, false, ResolveNoObservations
	case len(compat) == 0:
		return domain.Observation{}, false, ResolveNoCompatible
	case len(compat) == 1:
		return compat[0], true, ResolveUniqueHint
	default:
		return domain.Observation{}, false, ResolveMultipleHints
	}
}

// normRole normalizes a captured role for conflict comparison: case-folded,
// dots dropped, whitespace collapsed.
func normRole(role string) string {
	ws := strings.Fields(role)
	for i := range ws {
		ws[i] = strings.ToLower(strings.Trim(ws[i], "."))
	}
	return strings.Join(ws, " ")
}

// nameInfo is the deterministic decomposition of one person name into the
// identity-bearing parts used to test observation/mention compatibility
// (ticket #17), mirroring the ticket #15 reference semantics: surname (last
// real token), reference initials (initial-token letters only), candidate
// initials (initial tokens' letters plus each real token's first letter, in
// name order) and generation suffix.
type nameInfo struct {
	surname string
	initRef string
	initAll string
	suffix  string
	reals   int
}

// generationSuffixes are the identity-bearing generation suffixes recognized
// in person names; a mention carrying one matches only an observation
// carrying the same suffix, so "Harrison Jr." never matches "Harrison Sr.".
var generationSuffixes = map[string]bool{
	"jr": true, "sr": true, "ii": true, "iii": true, "iv": true,
	"2nd": true, "3rd": true, "4th": true,
}

// isInitialToken reports whether one display token is an initial or initial
// run: all-uppercase letters, optionally dotted ("J", "JJ", "J.J."). Digits
// are never initials and a lowercase token ("st", "jr") is not an initial.
func isInitialToken(display string) bool {
	core := strings.ReplaceAll(strings.Trim(display, "."), ".", "")
	if core == "" {
		return false
	}
	for _, r := range core {
		if !unicode.IsLetter(r) {
			return false
		}
	}
	return core == strings.ToUpper(core)
}

// nameInfoOf decomposes display as a person name using the shared
// normalization tokenizer (normalization.PersonNameSpan), reusing the
// library's tokenization rather than re-implementing it.
func nameInfoOf(display string) nameInfo {
	var ni nameInfo
	var reals []string
	span := normalization.PersonNameSpan(display)
	for _, t := range span.Tokens {
		key := strings.ToLower(t.Key)
		if key == "" {
			continue
		}
		if generationSuffixes[key] {
			if ni.suffix == "" {
				ni.suffix = key
			}
			continue
		}
		if isInitialToken(t.Display) {
			letters := strings.ToLower(strings.ReplaceAll(t.Display, ".", ""))
			ni.initRef += letters
			ni.initAll += letters
			continue
		}
		reals = append(reals, key)
		if r := []rune(key); len(r) > 0 {
			ni.initAll += string(r[0])
		}
	}
	ni.reals = len(reals)
	if n := len(reals); n > 0 {
		ni.surname = reals[n-1]
	}
	return ni
}

// mentionCompatible reports whether the short mention is compatible with the
// stored observation under surname, reference-initials (prefix) and
// generation-suffix evidence — the same compatibility rules ticket #15 uses
// for document-local resolution, applied to a caller-supplied hint. An empty
// mention applies no name constraint.
func mentionCompatible(mention string, o domain.Observation) bool {
	if mention == "" {
		return true
	}
	m := nameInfoOf(mention)
	c := nameInfoOf(o.Name)
	if m.suffix != "" && m.suffix != c.suffix {
		return false
	}
	if m.surname != "" && m.surname != c.surname {
		return false
	}
	if m.initRef != "" && !strings.HasPrefix(c.initAll, m.initRef) {
		return false
	}
	return true
}
