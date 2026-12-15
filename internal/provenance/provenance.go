// Package provenance computes the deterministic fingerprints that identify
// exactly which configuration and catalogues produced a result (ticket #37).
//
// A fingerprint is a pure function of its inputs: it reads no clock, performs
// no I/O and never changes between two runs over the same configuration. It
// is the answer to "which rules, teams, roles and settings produced this
// output?", and it is stable enough to pin in a golden file or a report.
//
// The digests cover the configuration as a whole and each catalogue part
// separately, so a consumer can tell not only that something changed but which
// part changed.
package provenance

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/matching"
	"github.com/javiyt/gridiron-intelligence/internal/taxonomy"
)

// Record is the deterministic fingerprint set of one engine configuration.
// Every field is a pure function of the configuration: two engines built from
// equal configurations report equal records, and any change to teams, rules,
// roles, versions, windows, thresholds or work bounds changes at least one
// digest.
type Record struct {
	// ConfigSHA256 is the SHA-256 of the canonical JSON of the whole
	// configuration. It is the single value to pin or compare.
	ConfigSHA256 string `json:"config_sha256"`
	// CatalogueSHA256 is the SHA-256 of the concatenated canonical JSON of
	// the three catalogues (teams, rules, roles).
	CatalogueSHA256 string `json:"catalogue_sha256"`
	// TeamsSHA256, RulesSHA256 and RolesSHA256 are the per-catalogue
	// digests, so a consumer can identify which part changed.
	TeamsSHA256 string `json:"teams_sha256"`
	RulesSHA256 string `json:"rules_sha256"`
	RolesSHA256 string `json:"roles_sha256"`

	// ConfigVersion is the configuration shape the engine accepts.
	ConfigVersion string `json:"config_version"`
	// TaxonomyVersion is the event taxonomy version the rules are validated
	// against.
	TaxonomyVersion string `json:"taxonomy_version"`
	// FingerprintVersion is the version of the event fingerprint scheme
	// (ARCHITECTURE.md B5).
	FingerprintVersion string `json:"fingerprint_version"`

	// Teams, Rules and Roles are the catalogue sizes, so a truncated or
	// empty catalogue is visible without hashing.
	Teams int `json:"teams"`
	Rules int `json:"rules"`
	Roles int `json:"roles"`

	// Seasons are the documented catalogue seasons, sorted and deduplicated.
	// They name the season the team catalogue was verified for; the library
	// never looks up live data.
	Seasons []string `json:"seasons,omitempty"`

	// Limits are the effective work bounds in force (ticket #36).
	Limits domain.Limits `json:"limits"`
}

// Compute returns the fingerprint record of a configuration. It is pure: it
// reads nothing, mutates nothing and returns the same record for equal
// configurations. A configuration that cannot be marshalled yields an empty
// record rather than a partially computed one.
func Compute(c domain.Config) Record {
	teamsJSON, err := json.Marshal(c.Teams)
	if err != nil {
		return Record{}
	}
	rulesJSON, err := json.Marshal(c.Rules)
	if err != nil {
		return Record{}
	}
	rolesJSON, err := json.Marshal(c.Roles)
	if err != nil {
		return Record{}
	}
	configJSON, err := json.Marshal(c)
	if err != nil {
		return Record{}
	}

	seasons := map[string]bool{}
	for _, t := range c.Teams {
		if t.Season != "" {
			seasons[t.Season] = true
		}
	}
	seasonList := make([]string, 0, len(seasons))
	for s := range seasons {
		seasonList = append(seasonList, s)
	}
	sort.Strings(seasonList)

	// The catalogue digest folds the three part digests together, so it
	// changes whenever any part changes and can never equal a part digest.
	teamsSum, rulesSum, rolesSum := digest(teamsJSON), digest(rulesJSON), digest(rolesJSON)

	return Record{
		ConfigSHA256:       digest(configJSON),
		CatalogueSHA256:    digest([]byte(teamsSum + "|" + rulesSum + "|" + rolesSum)),
		TeamsSHA256:        teamsSum,
		RulesSHA256:        rulesSum,
		RolesSHA256:        rolesSum,
		ConfigVersion:      c.EffectiveConfigVersion(),
		TaxonomyVersion:    taxonomy.Version,
		FingerprintVersion: matching.FingerprintVersion,
		Teams:              len(c.Teams),
		Rules:              len(c.Rules),
		Roles:              len(c.Roles),
		Seasons:            seasonList,
		Limits:             c.Limits.Resolve(),
	}
}

// digest returns the hex SHA-256 of b.
func digest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
