package domain

import (
	"time"
)

// Observation is one caller-supplied, time-bounded hint about a person seen
// in a competitive context (ticket #17). It is the unit of record for the
// optional observed-person context index. An observation is a *hint only*:
// it records what the caller saw (which team, role and display name) at a
// given as-of time, and it is never a verified identity record. The library
// may use observations to disambiguate short person mentions as candidate
// hints, but it never promotes an observation to authoritative identity,
// never stores a roster, and never infers identity across observations on
// its own (ARCHITECTURE.md, A2/A3/N7, boundary B8).
//
// Identity model: an observation belongs to exactly one Competition and one
// person Key (the normalized full-name key produced by normalization.PersonKey).
// Team and Role are contextual attributes of the observation, not part of
// the person identity: re-recording the same (Competition, Key) refreshes the
// observed team and role to the caller's latest value, which is how a player
// changing teams is represented. AsOf is the explicit as-of timestamp the
// caller asserts for the observation; it drives TTL expiry and deterministic
// eviction. Name is the display text the caller observed (kept verbatim as a
// hint); Key is its normalized person key (kept stable across the library).
type Observation struct {
	Competition Competition `json:"competition"`    // Mandatory league context of the observation (A1).
	Team        string      `json:"team,omitempty"` // Observed team id (contextual hint, not identity).
	Role        string      `json:"role,omitempty"` // Observed role text (contextual hint, not identity).
	Name        string      `json:"name"`           // Display name as observed (hint), e.g. "Ronnie Harrison Jr.".
	Key         string      `json:"key"`            // Normalized person key (normalization.PersonKey of Name), stable across the library.
	AsOf        time.Time   `json:"as_of"`          // Explicit as-of timestamp asserted by the caller; drives TTL and eviction.
}
