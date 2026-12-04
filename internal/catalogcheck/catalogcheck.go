// Package catalogcheck validates the catalogue documents on disk offline
// (ticket #12, ARCHITECTURE.md A6). It enforces the machine-readable
// schemas shipped in schemas/ without any network access: strict JSON
// (unknown fields rejected), the structural field contracts, the canonical
// byte form (2-space-indent JSON in struct field order with a trailing
// newline), the canonical ordering of catalogue arrays (team files sorted
// by team id, rules sorted by rule id, roles byte-sorted, taxonomy
// families/roles/events sorted by id) and cross-file consistency (unique
// team ids, roles resolvable to canonical taxonomy roles, the full
// ValidateConfig contract and RE2 rule compilation). cmd/gencatalog
// -validate runs it; CI runs it on every pull request.
package catalogcheck

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/rules"
	"github.com/javiyt/gridiron-intelligence/internal/taxonomy"
	"github.com/javiyt/gridiron-intelligence/internal/validation"
)

var semverRE = regexp.MustCompile(`^\d+\.\d+\.\d+$`)

// Canonical serializes v in the canonical catalogue byte form: 2-space-indent
// JSON in struct field order with a trailing newline.
func Canonical(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(b, '\n'), nil
}

type checker struct {
	problems []string
}

func (c *checker) add(format string, args ...any) {
	c.problems = append(c.problems, fmt.Sprintf(format, args...))
}

// Validate checks every catalogue document under root against the shipped
// schemas and returns a single error listing all violations (never just
// the first). root is the repository root; the documents live in
// internal/catalog and internal/taxonomy. It is fully offline and
// deterministic.
func Validate(root string) error {
	ck := &checker{}

	catDir := filepath.Join(root, "internal", "catalog") // #nosec G304 -- developer tool, operator-supplied root
	entries, err := os.ReadDir(catDir)
	if err != nil {
		return fmt.Errorf("catalogcheck: reading catalogue dir %s: %w", catDir, err)
	}
	taxPath := filepath.Join(root, "internal", "taxonomy", "taxonomy.json") // #nosec G304

	var (
		teamDocs   []teamDoc
		rulesDoc   domain.RulesCatalogue
		rolesDoc   domain.RolesCatalogue
		provenance domain.Provenance
		haveRules  bool
		haveRoles  bool
	)
	globalIDs := map[string]string{} // team id -> file

	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(catDir, name)) // #nosec G304
		if err != nil {
			ck.add("internal/catalog/%s: unreadable: %v", name, err)
			continue
		}
		switch {
		case name == "rules.json":
			haveRules = ck.checkRules(name, b, &rulesDoc)
		case name == "roles.json":
			haveRoles = ck.checkRoles(name, b, &rolesDoc)
		case name == "provenance.json":
			ck.checkProvenance(name, b, &provenance)
		default:
			spec, ok := catalog.TeamFileSpecFor(name)
			if !ok {
				ck.add("internal/catalog/%s: unknown catalogue file (every JSON document needs a schemas/v1 schema)", name)
				continue
			}
			doc := ck.checkTeamFile(spec, b, globalIDs)
			teamDocs = append(teamDocs, doc)
		}
	}
	for _, name := range []string{"rules.json", "roles.json", "provenance.json"} {
		if _, err := os.Stat(filepath.Join(catDir, name)); err != nil {
			ck.add("internal/catalog/%s: missing required catalogue file", name)
		}
	}
	// Team files: at least one professional file per league and at least one
	// NCAA file per subdivision must exist (the embedded loader requires the
	// same set).
	counts := map[string]int{}
	for _, d := range teamDocs {
		key := string(d.spec.Competition)
		if d.spec.Division != "" {
			key += "/" + d.spec.Division
		}
		counts[key]++
	}
	for _, want := range []string{"NFL", "CFL", "UFL", "NCAA/FBS", "NCAA/FCS"} {
		if counts[want] == 0 {
			ck.add("internal/catalog: no team files for %s", want)
		}
	}

	// Taxonomy document.
	if tb, err := os.ReadFile(taxPath); err != nil { // #nosec G304
		ck.add("internal/taxonomy/taxonomy.json: unreadable: %v", err)
	} else {
		ck.checkTaxonomy(taxPath, tb)
	}

	// Cross-file contract: the configuration assembled from the documents on
	// disk must pass the same checks the engine applies at construction
	// (ValidateConfig plus RE2 rule compilation).
	if haveRules && haveRoles && len(teamDocs) > 0 {
		var teams []domain.Team
		for _, d := range teamDocs {
			teams = append(teams, d.teams...)
		}
		c := domain.Config{Teams: teams, Rules: rulesDoc.Rules, Roles: rolesDoc.Roles, WindowHours: 48, TextThreshold: .45}
		if err := validation.ValidateConfig(c); err != nil {
			ck.add("configuration contract (ValidateConfig): %v", err)
		}
		if _, err := rules.NewBook(c); err != nil {
			ck.add("rulebook compilation (RE2): %v", err)
		}
	}
	return finish(ck)
}

func finish(ck *checker) error {
	if len(ck.problems) == 0 {
		return nil
	}
	return fmt.Errorf("catalogcheck: %d problem(s):\n  - %s", len(ck.problems), strings.Join(ck.problems, "\n  - "))
}

type teamDoc struct {
	spec  catalog.TeamFileSpec
	teams []domain.Team
}

// checkTeamFile validates one team file against the team schema: strict
// JSON, canonical byte form, non-empty, records sorted by id, per-record
// field contract (catalog.ValidateTeam) and globally unique team ids.
func (ck *checker) checkTeamFile(spec catalog.TeamFileSpec, b []byte, globalIDs map[string]string) teamDoc {
	name := "internal/catalog/" + spec.Name
	var teams []domain.Team
	if err := strictDecode(b, &teams); err != nil {
		ck.add("%s: strict JSON: %v", name, err)
		return teamDoc{spec: spec}
	}
	if !bytes.Equal(canonicalOrEmpty(teams), b) {
		ck.add("%s: not in canonical byte form (2-space indent, struct field order, trailing newline; regenerate with cmd/gencatalog)", name)
	}
	if len(teams) == 0 {
		ck.add("%s: file is empty", name)
		return teamDoc{spec: spec}
	}
	ids := make([]string, 0, len(teams))
	for i, t := range teams {
		ids = append(ids, t.ID)
		if i > 0 && teams[i-1].ID >= t.ID {
			ck.add("%s: teams[%d].id %q must be greater than the previous id %q (teams are sorted by id)", name, i, t.ID, teams[i-1].ID)
		}
		if err := catalog.ValidateTeam(spec, t, i); err != nil {
			ck.add("%s: %v", name, err)
		}
		if prev, dup := globalIDs[t.ID]; dup {
			ck.add("%s: duplicate team id %s (already in %s)", name, t.ID, prev)
		} else {
			globalIDs[t.ID] = spec.Name
		}
	}
	return teamDoc{spec: spec, teams: teams}
}

// checkRules validates rules.json against the rules schema: strict JSON,
// semver version, canonical byte form, non-empty rule list sorted by id
// with unique ids. Cross-file semantics (unknown canonical event ids and
// incompatible categories/kinds) are enforced by ValidateConfig in the
// cross-file contract step.
func (ck *checker) checkRules(name string, b []byte, doc *domain.RulesCatalogue) bool {
	name = "internal/catalog/" + name
	if err := strictDecode(b, doc); err != nil {
		ck.add("%s: strict JSON: %v", name, err)
		return false
	}
	if !bytes.Equal(canonicalOrEmpty(*doc), b) {
		ck.add("%s: not in canonical byte form (struct field order; see schemas/v1/rules.schema.json)", name)
	}
	if !semverRE.MatchString(doc.Version) {
		ck.add("%s: version %q must be semver (MAJOR.MINOR.PATCH)", name, doc.Version)
	}
	if len(doc.Rules) == 0 {
		ck.add("%s: rules is required and must not be empty", name)
		return false
	}
	seen := map[string]bool{}
	for i, r := range doc.Rules {
		if i > 0 && doc.Rules[i-1].ID >= r.ID {
			ck.add("%s: rules[%d].id %q must be greater than the previous id %q (rules are sorted by id)", name, i, r.ID, doc.Rules[i-1].ID)
		}
		if seen[r.ID] {
			ck.add("%s: rules[%d].id: duplicate rule id %s", name, i, r.ID)
		}
		seen[r.ID] = true
	}
	return true
}

// checkRoles validates roles.json against the roles schema: strict JSON,
// semver version, canonical byte form, non-empty list byte-sorted with no
// duplicates (case-insensitive), and every entry resolving to a canonical
// taxonomy role.
func (ck *checker) checkRoles(name string, b []byte, doc *domain.RolesCatalogue) bool {
	name = "internal/catalog/" + name
	if err := strictDecode(b, doc); err != nil {
		ck.add("%s: strict JSON: %v", name, err)
		return false
	}
	if !bytes.Equal(canonicalOrEmpty(*doc), b) {
		ck.add("%s: not in canonical byte form (struct field order; see schemas/v1/roles.schema.json)", name)
	}
	if !semverRE.MatchString(doc.Version) {
		ck.add("%s: version %q must be semver (MAJOR.MINOR.PATCH)", name, doc.Version)
	}
	if len(doc.Roles) == 0 {
		ck.add("%s: roles is required and must not be empty", name)
		return false
	}
	seen := map[string]string{}
	for i, r := range doc.Roles {
		if strings.TrimSpace(r) == "" {
			ck.add("%s: roles[%d] must not be empty", name, i)
			continue
		}
		if i > 0 && doc.Roles[i-1] >= r {
			ck.add("%s: roles[%d] %q must be greater than the previous entry %q (roles are byte-sorted)", name, i, r, doc.Roles[i-1])
		}
		if prev, dup := seen[strings.ToLower(r)]; dup {
			ck.add("%s: roles[%d] %q duplicates %q (case-insensitive)", name, i, r, prev)
		}
		seen[strings.ToLower(r)] = r
		if _, ok := taxonomy.LookupRole(r); !ok {
			ck.add("%s: roles[%d] %q is not a canonical taxonomy role", name, i, r)
		}
	}
	return true
}

// checkProvenance validates provenance.json against the provenance schema:
// strict JSON, canonical byte form, a real verified-on date, a 4-digit
// season for every supported competition and at least one URL-cited source.
func (ck *checker) checkProvenance(name string, b []byte, p *domain.Provenance) {
	name = "internal/catalog/" + name
	if err := strictDecode(b, p); err != nil {
		ck.add("%s: strict JSON: %v", name, err)
		return
	}
	if !bytes.Equal(canonicalOrEmpty(*p), b) {
		ck.add("%s: not in canonical byte form (struct field order, sorted map keys)", name)
	}
	if _, err := time.Parse("2006-01-02", p.VerifiedOn); err != nil {
		ck.add("%s: verified_on %q must be a YYYY-MM-DD date", name, p.VerifiedOn)
	}
	for _, comp := range []domain.Competition{domain.NFL, domain.NCAA, domain.CFL, domain.UFL} {
		s, ok := p.Seasons[comp]
		if !ok || !isSeasonYear(s) {
			ck.add("%s: seasons.%s must be a 4-digit season year (got %q)", name, comp, s)
		}
	}
	if len(p.Sources) == 0 {
		ck.add("%s: sources is required and must not be empty", name)
		return
	}
	urled := 0
	for i, s := range p.Sources {
		f := fmt.Sprintf("%s: sources[%d]", name, i)
		if strings.TrimSpace(s.Name) == "" {
			ck.add("%s.name: is required", f)
		}
		if strings.TrimSpace(s.URL) != "" {
			urled++
		}
		// An empty url is allowed only for standard, stable facts (the
		// documented exception); the >=5 URL-cited floor below keeps the
		// record citable.
		if strings.TrimSpace(s.UsedFor) == "" {
			ck.add("%s.used_for: is required", f)
		}
	}
	if urled < 5 {
		ck.add("%s: at least 5 URL-cited sources are required (got %d)", name, urled)
	}
}

// checkTaxonomy validates taxonomy.json against the taxonomy schema: strict
// JSON, the full Load contract (fail-closed), canonical byte form and the
// canonical ordering of families, roles and events (sorted by id).
func (ck *checker) checkTaxonomy(name string, b []byte) bool {
	var doc taxonomy.Taxonomy
	if err := strictDecode(b, &doc); err != nil {
		ck.add("%s: strict JSON: %v", name, err)
		return false
	}
	if _, err := taxonomy.Load(b); err != nil {
		ck.add("%s: taxonomy contract: %v", name, err)
	}
	if !bytes.Equal(canonicalOrEmpty(doc), b) {
		ck.add("%s: not in canonical byte form (struct field order, arrays sorted by id)", name)
	}
	if !sortedIDs(familyIDs(doc.Families)) {
		ck.add("%s: families must be sorted by id", name)
	}
	if !sortedIDs(roleIDs(doc.Roles)) {
		ck.add("%s: roles must be sorted by id", name)
	}
	if !sortedIDs(eventIDs(doc.Events)) {
		ck.add("%s: events must be sorted by id", name)
	}
	return true
}

func familyIDs(f []taxonomy.Family) []string {
	out := make([]string, len(f))
	for i, x := range f {
		out[i] = x.ID
	}
	return out
}

func roleIDs(r []taxonomy.Role) []string {
	out := make([]string, len(r))
	for i, x := range r {
		out[i] = x.ID
	}
	return out
}

func eventIDs(e []taxonomy.Event) []string {
	out := make([]string, len(e))
	for i, x := range e {
		out[i] = x.ID
	}
	return out
}

func sortedIDs(ids []string) bool {
	if len(ids) < 2 {
		return true
	}
	for i := 1; i < len(ids); i++ {
		if ids[i-1] >= ids[i] {
			return false
		}
	}
	return true
}

func isSeasonYear(s string) bool {
	if len(s) != 4 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// strictDecode parses b into v and rejects unknown fields, so a document
// that drifts from its schema is a violation, not a silent field drop.
func strictDecode(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	return nil
}

func canonicalOrEmpty(v any) []byte {
	b, err := Canonical(v)
	if err != nil {
		return nil
	}
	return b
}
