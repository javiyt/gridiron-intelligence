// Package catalog holds the static, embedded seed catalogues: one JSON file
// per professional league (nfl.json, cfl.json, ufl.json), one JSON file per
// NCAA subdivision and conference (ncaa_fbs_*.json, ncaa_fcs_*.json), the
// versioned rule catalogue (rules.json), the versioned role dictionary
// (roles.json) and the source provenance record (provenance.json).
// Catalogues are configuration, not state: they are static, validated and
// shipped in the build via go:embed so the library works with no file I/O
// (ARCHITECTURE.md, A1/B2). Every catalogue document follows a
// machine-readable schema in schemas/ (ticket #12, versioned by $id) and a
// canonical byte form enforced offline by internal/catalogcheck
// (ARCHITECTURE.md, A6).
//
// The NCAA team files are produced by the deterministic generator tool
// (cmd/gencatalog) from official NCAA FBS/FCS standings snapshots
// (internal/catalog/snapshots) plus verified team metadata
// (internal/cataloggen/enrichment.go). Regenerating the tool with the same
// inputs must produce byte-identical files.
package catalog

import (
	"embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

//go:embed nfl.json cfl.json ufl.json ncaa_*.json rules.json roles.json provenance.json
var data embed.FS

//go:embed snapshots/*.html
var snapshots embed.FS

// TeamFileSpec describes one team catalogue file: the competition it must
// contain, the NCAA subdivision it encodes ("" for professional leagues)
// and the normalized conference id it encodes ("" for professional leagues
// and independent programs).
type TeamFileSpec struct {
	Name        string // file name, for error messages
	Competition domain.Competition
	Division    string
	Conference  string
}

// TeamFileSpecFor maps a catalogue file name to its team file spec. It
// recognizes the professional files (nfl.json, cfl.json, ufl.json) and the
// NCAA files of the form ncaa_fbs_<conference>.json / ncaa_fcs_<conference>.json;
// ok is false for any other name.
func TeamFileSpecFor(name string) (TeamFileSpec, bool) {
	pro := map[string]domain.Competition{"nfl.json": domain.NFL, "cfl.json": domain.CFL, "ufl.json": domain.UFL}
	if comp, ok := pro[name]; ok {
		return TeamFileSpec{Name: name, Competition: comp}, true
	}
	const fbsPrefix, fcsPrefix = "ncaa_fbs_", "ncaa_fcs_"
	var spec TeamFileSpec
	switch {
	case strings.HasPrefix(name, fbsPrefix) && strings.HasSuffix(name, ".json"):
		spec = TeamFileSpec{Name: name, Competition: domain.NCAA, Division: "FBS"}
		spec.Conference = strings.TrimSuffix(strings.TrimPrefix(name, fbsPrefix), ".json")
	case strings.HasPrefix(name, fcsPrefix) && strings.HasSuffix(name, ".json"):
		spec = TeamFileSpec{Name: name, Competition: domain.NCAA, Division: "FCS"}
		spec.Conference = strings.TrimSuffix(strings.TrimPrefix(name, fcsPrefix), ".json")
	default:
		return TeamFileSpec{}, false
	}
	if spec.Conference == "" || strings.Contains(spec.Conference, ".") {
		return TeamFileSpec{}, false
	}
	return spec, true
}

// teamFiles lists the embedded team files in the deterministic load order:
// professional leagues first (nfl, cfl, ufl), then NCAA FBS files and NCAA
// FCS files in sorted name order.
func teamFiles() ([]TeamFileSpec, error) {
	pro := []TeamFileSpec{
		{Name: "nfl.json", Competition: domain.NFL},
		{Name: "cfl.json", Competition: domain.CFL},
		{Name: "ufl.json", Competition: domain.UFL},
	}
	var fbs, fcs []string
	entries, err := data.ReadDir(".")
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		if spec, ok := TeamFileSpecFor(e.Name()); ok && spec.Competition == domain.NCAA {
			if spec.Division == "FBS" {
				fbs = append(fbs, e.Name())
			} else {
				fcs = append(fcs, e.Name())
			}
		}
	}
	// Verify the professional files are actually embedded.
	for _, spec := range pro {
		if _, err := data.ReadFile(spec.Name); err != nil {
			return nil, fmt.Errorf("catalog: required team file %s is missing: %w", spec.Name, err)
		}
	}
	if len(fbs) == 0 {
		return nil, fmt.Errorf("catalog: no NCAA FBS team files (ncaa_fbs_*.json) embedded")
	}
	if len(fcs) == 0 {
		return nil, fmt.Errorf("catalog: no NCAA FCS team files (ncaa_fcs_*.json) embedded")
	}
	sort.Strings(fbs)
	sort.Strings(fcs)
	out := pro
	for _, n := range fbs {
		out = append(out, mustSpec(n))
	}
	for _, n := range fcs {
		out = append(out, mustSpec(n))
	}
	return out, nil
}

func mustSpec(name string) TeamFileSpec {
	spec, ok := TeamFileSpecFor(name)
	if !ok {
		panic("unreachable: " + name)
	}
	return spec
}

// confID normalizes a conference display name to its file-segment id:
// lowercase, non-alphanumerics collapsed to single underscores
// ("Big 12" -> "big_12", "Pac-12" -> "pac_12", "CUSA" -> "cusa").
func confID(conference string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(conference) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			continue
		}
		if b.Len() > 0 && b.String()[b.Len()-1] != '_' {
			b.WriteByte('_')
		}
	}
	id := strings.Trim(b.String(), "_")
	return id
}

// ValidateTeam checks one team record against its file spec and the shared
// field contract, returning a descriptive error on violation. It is the
// per-record half of the team catalogue schema (schemas/v1/team.schema.json);
// record ordering, cross-file uniqueness and the canonical byte form are
// enforced by internal/catalogcheck (ARCHITECTURE.md, A6).
func ValidateTeam(spec TeamFileSpec, t domain.Team, idx int) error {
	f := fmt.Sprintf("%s: teams[%d]", spec.Name, idx)
	if strings.TrimSpace(t.ID) == "" {
		return fmt.Errorf("%s.id: is required and must not be empty", f)
	}
	if t.Competition != spec.Competition {
		return fmt.Errorf("%s.competition: %s does not match file competition %s", f, t.Competition, spec.Competition)
	}
	if !strings.HasPrefix(t.ID, t.Competition.Prefix()+".") {
		return fmt.Errorf("%s.id: must be qualified with the competition prefix %s", f, t.Competition.Prefix())
	}
	if strings.TrimSpace(t.City) == "" {
		return fmt.Errorf("%s.city: is required and must not be empty", f)
	}
	if strings.TrimSpace(t.Nickname) == "" {
		return fmt.Errorf("%s.nickname: is required and must not be empty", f)
	}
	if strings.TrimSpace(t.Name) == "" {
		return fmt.Errorf("%s.name: is required and must not be empty", f)
	}
	base := t.City
	if t.School != "" {
		base = t.School
	}
	if normSpace(t.Name) != normSpace(base+" "+t.Nickname) {
		return fmt.Errorf("%s.name: %q must be %q and %q joined by a space", f, t.Name, base, t.Nickname)
	}
	if t.Season == "" {
		return fmt.Errorf("%s.season: is required (4-digit season year)", f)
	}
	seen := map[string]bool{}
	for _, a := range append([]string{t.Name}, t.Aliases...) {
		k := strings.ToLower(a)
		if k == "" {
			return fmt.Errorf("%s.aliases: must not contain empty aliases", f)
		}
		if seen[k] {
			return fmt.Errorf("%s.aliases: duplicate alias %q", f, a)
		}
		seen[k] = true
	}
	if spec.Competition == domain.NCAA {
		if strings.TrimSpace(t.School) == "" {
			return fmt.Errorf("%s.school: is required for NCAA teams", f)
		}
		if t.Division != spec.Division {
			return fmt.Errorf("%s.division: %q does not match file subdivision %s", f, t.Division, spec.Division)
		}
		if strings.TrimSpace(t.Conference) == "" {
			return fmt.Errorf("%s.conference: is required for NCAA teams", f)
		}
		if spec.Conference != "" && confID(t.Conference) != spec.Conference {
			return fmt.Errorf("%s.conference: %q does not match file conference %q", f, t.Conference, spec.Conference)
		}
	} else {
		if t.School != "" {
			return fmt.Errorf("%s.school: must be empty for %s teams", f, spec.Competition)
		}
		if t.Division != "" {
			return fmt.Errorf("%s.division: must be empty for %s teams (FBS/FCS are NCAA subdivisions)", f, spec.Competition)
		}
	}
	return nil
}

// normSpace case-folds and collapses whitespace for name comparison.
func normSpace(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// loadTeams reads every embedded team file in deterministic order,
// validates each record against its file and returns the merged team list
// (files in load order, records in file order). Any missing required file,
// empty file, malformed JSON, invalid record, subdivision/conference
// mismatch or duplicate canonical id is a load error, never a silent skip.
func loadTeams() ([]domain.Team, error) {
	specs, err := teamFiles()
	if err != nil {
		return nil, err
	}
	teams := make([]domain.Team, 0, 300)
	ids := map[string]string{} // id -> file
	for _, spec := range specs {
		b, err := data.ReadFile(spec.Name)
		if err != nil {
			return nil, fmt.Errorf("catalog: %w", err)
		}
		var fileTeams []domain.Team
		if err := json.Unmarshal(b, &fileTeams); err != nil {
			return nil, fmt.Errorf("catalog: %s: malformed JSON: %w", spec.Name, err)
		}
		if len(fileTeams) == 0 {
			return nil, fmt.Errorf("catalog: %s: file is empty", spec.Name)
		}
		for i, t := range fileTeams {
			if err := ValidateTeam(spec, t, i); err != nil {
				return nil, fmt.Errorf("catalog: %v", err)
			}
			if prev, dup := ids[t.ID]; dup {
				return nil, fmt.Errorf("catalog: duplicate team id %s (in %s and %s)", t.ID, prev, spec.Name)
			}
			ids[t.ID] = spec.Name
			teams = append(teams, t)
		}
	}
	return teams, nil
}

// DefaultConfig loads the embedded seed catalogues and role dictionary and
// sets the default numeric settings. It loads the per-league team files
// (nfl.json, cfl.json, ufl.json) and the per-conference NCAA files
// (ncaa_fbs_*.json, ncaa_fcs_*.json), the versioned rule catalogue
// (rules.json) and the versioned role dictionary (roles.json, ticket #12),
// and applies the documented structural validation. A missing required
// file, empty file, malformed JSON or invalid team record is a load error
// so the library never initializes an engine with a partially loaded or
// invalid default catalogue. Callers may extend or replace Teams, Rules and
// Roles before constructing an engine; New re-validates the full
// configuration. There is no player or coach catalogue by design (A2/A3).
func DefaultConfig() (domain.Config, error) {
	var c domain.Config

	teams, err := loadTeams()
	if err != nil {
		return c, err
	}
	c.Teams = teams

	// Versioned rule catalogue (rules.json; schemas/v1/rules.schema.json).
	if b, err := data.ReadFile("rules.json"); err != nil {
		return c, fmt.Errorf("catalog: rules.json: %w", err)
	} else {
		var doc domain.RulesCatalogue
		if err := json.Unmarshal(b, &doc); err != nil {
			return c, fmt.Errorf("catalog: rules.json: malformed JSON: %w", err)
		}
		if strings.TrimSpace(doc.Version) == "" {
			return c, fmt.Errorf("catalog: rules.json: version is required (semver)")
		}
		if len(doc.Rules) == 0 {
			return c, fmt.Errorf("catalog: rules.json: rules is required and must not be empty")
		}
		c.Rules = doc.Rules
	}

	// Versioned role dictionary (roles.json; schemas/v1/roles.schema.json):
	// position abbreviations and full position names, coaching and
	// front-office titles, roster designations and competition-specific
	// terminology (e.g. the CFL designated player). Every entry must resolve
	// to a canonical taxonomy role; that resolution is enforced by
	// ValidateConfig (B1), so a hand-edited file is rejected at engine
	// construction while the load itself fails closed only on
	// missing/malformed/empty documents.
	if b, err := data.ReadFile("roles.json"); err != nil {
		return c, fmt.Errorf("catalog: roles.json: %w", err)
	} else {
		var doc domain.RolesCatalogue
		if err := json.Unmarshal(b, &doc); err != nil {
			return c, fmt.Errorf("catalog: roles.json: malformed JSON: %w", err)
		}
		if strings.TrimSpace(doc.Version) == "" {
			return c, fmt.Errorf("catalog: roles.json: version is required (semver)")
		}
		if len(doc.Roles) == 0 {
			return c, fmt.Errorf("catalog: roles.json: roles is required and must not be empty")
		}
		c.Roles = doc.Roles
	}

	c.WindowHours = 48
	c.TextThreshold = .45

	return c, nil
}

// Provenance returns the source provenance record for the embedded team
// catalogue: the documented season each entry was verified for, the
// authoritative sources it was checked against, and audit notes
// (internal/catalog/PROVENANCE.md; schemas/v1/provenance.schema.json).
func Provenance() (domain.Provenance, error) {
	var p domain.Provenance
	b, err := data.ReadFile("provenance.json")
	if err != nil {
		return p, err
	}
	if err := json.Unmarshal(b, &p); err != nil {
		return p, err
	}
	return p, err
}
