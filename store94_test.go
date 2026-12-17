// Ticket #94: the news-store inventory and the corpus provenance decision.
//
// The inventory in testdata/store/INVENTORY.md is a snapshot of a live
// database that keeps growing, so no offline test can check it against the
// store. What can be checked offline is everything else that makes the
// document trustworthy: that it records when it was measured, that it leaks
// no store identity into a public repository, that its own arithmetic is
// internally consistent, and that the claims it and the corpus README make
// about data that *is* in this repository are actually true.
package gridironintelligence

import (
	"encoding/json"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/catalog"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
)

const (
	t94InventoryPath    = "testdata/store/INVENTORY.md"
	t94CorpusReadmePath = "testdata/corpus/README.md"
	t94CorpusPath       = "testdata/corpus/corpus.json"
)

// t94Read reads a committed document from the repository root.
func t94Read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}
	return string(b)
}

// t94Corpus loads and validates the shipped evaluation corpus.
func t94Corpus(t *testing.T) evalcorpus.Corpus {
	t.Helper()
	b := t94Read(t, t94CorpusPath)
	var c evalcorpus.Corpus
	if err := json.Unmarshal([]byte(b), &c); err != nil {
		t.Fatalf("decoding corpus: %v", err)
	}
	cat, err := catalog.DefaultConfig()
	if err != nil {
		t.Fatalf("catalogue: %v", err)
	}
	if err := evalcorpus.Validate(c, cat); err != nil {
		t.Fatalf("validating corpus: %v", err)
	}
	return c
}

// TestT94InventoryRecordsTheMeasurement pins that the inventory says when it
// was measured and ships the queries that produced it. A snapshot with no
// date and no queries is not reproducible, and the acceptance criterion for
// #94 is that a reviewer can re-run them.
func TestT94InventoryRecordsTheMeasurement(t *testing.T) {
	doc := t94Read(t, t94InventoryPath)

	// The snapshot date must be stated, and stated as a snapshot rather
	// than presented as a live view of the store.
	if !regexp.MustCompile(`20\d\d-\d\d-\d\d`).MatchString(doc) {
		t.Error("inventory records no extraction date; a snapshot without one cannot be re-derived")
	}
	for _, want := range []string{
		"snapshot",            // it is a point-in-time measurement
		"## How to reproduce", // the reviewer path
		"## Queries",          // the SQL itself
		"no article bodies",   // the constraint that drives #97
		"no person labels",    // the constraint that drives #99
	} {
		if !strings.Contains(strings.ToLower(doc), strings.ToLower(want)) {
			t.Errorf("inventory does not mention %q", want)
		}
	}

	// Every query block must be valid enough to run: the committed SQL has
	// to be a real statement list, not prose about SQL.
	queries := doc[strings.Index(doc, "## Queries"):]
	if n := strings.Count(queries, "SELECT"); n < 8 {
		t.Errorf("inventory ships %d SELECT statements; the eight measured figures need all of them", n)
	}
}

// TestT94InventoryLeaksNoStoreIdentity is the guard that keeps this document
// safe to commit to a public repository. The store's host, database
// identifier and credentials must never appear here.
func TestT94InventoryLeaksNoStoreIdentity(t *testing.T) {
	docs := map[string]string{
		"inventory":     t94Read(t, t94InventoryPath),
		"corpus readme": t94Read(t, t94CorpusReadmePath),
	}
	// A libsql/librs connection string, a Turso host, a database UUID or a
	// JWT-shaped token are all identifiers this repository must not carry.
	banned := []struct{ name, pattern string }{
		{"libsql connection string", `libsql://`},
		{"turso host", `(?i)turso\.io`},
		{"database uuid", `[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`},
		{"jwt-shaped token", `eyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.`},
		{"bearer credential", `(?i)(authorization:\s*bearer|token\s*=\s*[A-Za-z0-9_-]{20,})`},
	}
	for name, doc := range docs {
		for _, b := range banned {
			if re, err := regexp.Compile(b.pattern); err != nil {
				t.Fatalf("bad guard pattern %s: %v", b.name, err)
			} else if m := re.FindString(doc); m != "" {
				t.Errorf("%s leaks a %s: %q", name, b.name, m)
			}
		}
	}
}

// t94Table extracts the integer column of a markdown table under a heading.
func t94Table(t *testing.T, doc, heading string) []struct {
	label string
	value int
} {
	t.Helper()
	i := strings.Index(doc, heading)
	if i < 0 {
		t.Fatalf("document has no %q section", heading)
	}
	rest := doc[i:]
	end := strings.Index(rest[1:], "\n## ")
	if end >= 0 {
		rest = rest[:end+1]
	}
	var rows []struct {
		label string
		value int
	}
	for _, line := range strings.Split(rest, "\n") {
		cells := strings.Split(line, "|")
		if len(cells) < 3 {
			continue
		}
		label := strings.Trim(cells[1], " *`")
		raw := strings.Trim(cells[2], " *`")
		raw = strings.ReplaceAll(raw, ",", "")
		n, err := strconv.Atoi(raw)
		if err != nil || label == "" || strings.Contains(label, "---") {
			continue
		}
		// A bolded "Total" row is the assertion being checked, not a member
		// of the partition, so it must not be summed with its own parts.
		if strings.EqualFold(label, "total") {
			continue
		}
		rows = append(rows, struct {
			label string
			value int
		}{label, n})
	}
	if len(rows) == 0 {
		t.Fatalf("no numeric rows found under %q", heading)
	}
	return rows
}

// TestT94InventoryCountsAreSelfConsistent checks the arithmetic the document
// relies on. The competition table is a partition of the store, so it has to
// sum to the recorded story count; if it stops doing so, a figure was
// transcribed wrong and every downstream ticket that reads this document
// inherits the error.
func TestT94InventoryCountsAreSelfConsistent(t *testing.T) {
	doc := t94Read(t, t94InventoryPath)

	volume := t94Table(t, doc, "## Volume")
	var total int
	for _, r := range volume {
		if r.label == "Stories" {
			total = r.value
		}
	}
	if total == 0 {
		t.Fatal("inventory records no story total")
	}

	// The empty-table census must be all zeroes: that is the finding #97
	// sizes its schema work against.
	for _, r := range t94Table(t, doc, "## The store holds no article bodies") {
		if r.value != 0 {
			t.Errorf("inventory records %s as having %d rows while claiming no article bodies exist", r.label, r.value)
		}
	}

	// The competition partition must close on the total, and the unset
	// bucket must be reported rather than dropped.
	comp := t94Table(t, doc, "## Competition distribution")
	var sum int
	unsetSeen := false
	for _, r := range comp {
		if strings.Contains(r.label, "unset") {
			unsetSeen = true
		}
		sum += r.value
	}
	if sum != total {
		t.Errorf("competition rows sum to %d but the inventory records %d stories; the partition does not close", sum, total)
	}
	if !unsetSeen {
		t.Error("competition distribution omits the unset bucket, which is a third of the store and the reason A1 blocks those stories")
	}

	// The source table is a top-N excerpt, so its rows must not exceed the
	// census they are drawn from.
	srcSum := 0
	for _, r := range t94Table(t, doc, "## Source distribution") {
		srcSum += r.value
	}
	if srcSum > total {
		t.Errorf("source rows sum to %d, more than the %d stories the inventory records", srcSum, total)
	}
}

// TestT94ProvenanceDecisionIsEnforcedByTheCorpus checks the decision #94
// records against the data it governs. The validator only requires that a
// licensing record exists; the policy string, the reconstructed flag and the
// reserved URL domain are held by convention, so the convention is pinned
// here where a generated corpus in #98 or #100 would trip it.
func TestT94ProvenanceDecisionIsEnforcedByTheCorpus(t *testing.T) {
	const wantPolicy = "reconstructed-fixtures"
	var raw struct {
		License struct {
			Policy string `json:"policy"`
			Notes  string `json:"notes"`
		} `json:"license"`
	}
	if err := json.Unmarshal([]byte(t94Read(t, t94CorpusPath)), &raw); err != nil {
		t.Fatalf("decoding corpus license: %v", err)
	}
	if raw.License.Policy != wantPolicy {
		t.Errorf("corpus license policy is %q, want %q", raw.License.Policy, wantPolicy)
	}

	c := t94Corpus(t)
	for _, a := range c.Articles {
		// The scaled corpus is reconstructed only: an excerpt is stored text
		// and a link resolves to a real article, so neither may carry a
		// generated article.
		if a.Source.Kind != "reconstructed" {
			t.Errorf("article %s: source kind %q; #94 allows generated articles to be reconstructed only", a.ID, a.Source.Kind)
		}
		if !a.Source.Reconstructed {
			t.Errorf("article %s: reconstructed source must set reconstructed=true", a.ID)
		}
		// example.invalid is RFC 2606 reserved space: no CI run can reach it.
		if !strings.Contains(a.Source.URL, "example.invalid") {
			t.Errorf("article %s: source url %q does not use the reserved example.invalid domain", a.ID, a.Source.URL)
		}
	}

	// The decision has to be written down where a contributor looks, not
	// only implied by the data.
	readme := t94Read(t, t94CorpusReadmePath)
	for _, want := range []string{
		"vocabulary, never text",
		"rewritten or not",
	} {
		if !strings.Contains(readme, want) {
			t.Errorf("corpus README does not state the #94 decision (%q)", want)
		}
	}
}

// TestT94CorpusLimitsAreStatedHonestly checks the limits #94 recorded against
// the catalogue and corpus they describe. The whole value of writing the
// limits down is that they are true; a document claiming a coverage gap that
// has since closed would push later tickets to redo work.
//
// The figures are read out of the README rather than pinned here: #94 pinned
// them, and #97 changed the corpus underneath those numbers, so a test that
// hard-codes them only ever reports that the document moved. What has to hold
// is that the document agrees with the corpus.
func TestT94CorpusLimitsAreStatedHonestly(t *testing.T) {
	cfg := DefaultConfig()
	categories := map[string]bool{}
	gameRules := 0
	for _, r := range cfg.Rules {
		categories[r.Category] = true
		if r.Kind == "team_pair" {
			gameRules++
		}
	}

	c := t94Corpus(t)
	families := map[string]bool{}
	events := 0
	gameEvents := 0
	for _, a := range c.Articles {
		families[a.Annotation.Family] = true
		for _, ev := range a.Annotation.Events {
			events++
			switch ev.Action {
			case "game_win", "game_loss", "game_preview", "game_prediction":
				gameEvents++
			}
		}
	}

	readme := t94Read(t, t94CorpusReadmePath)
	if n := len(c.Articles); !strings.Contains(readme, strconv.Itoa(n)+" articles") {
		t.Errorf("corpus README does not state the real article count (%d)", n)
	}
	if n := len(families); !strings.Contains(readme, strconv.Itoa(n)+" families") {
		t.Errorf("corpus README does not state the real family count (%d: %v)", n, families)
	}
	if n := events; !strings.Contains(readme, strconv.Itoa(n)+" events") {
		t.Errorf("corpus README does not state the real event count (%d)", n)
	}
	if n := len(categories) - len(families); !strings.Contains(readme, strconv.Itoa(n)+" of the "+strconv.Itoa(len(categories))+" categories") {
		t.Errorf("corpus README does not state how many categories carry no event (%d of %d)", n, len(categories))
	}
	// The claimed gap: the rule catalogue is far wider than the corpus, and
	// the team_pair rules have no coverage at all. The README states exact
	// figures, so check them rather than a vague "many more".
	rx := regexp.MustCompile(`(\d+) rules in (\d+) categories`)
	m := rx.FindStringSubmatch(readme)
	if m == nil {
		t.Fatal("corpus README states no rule-catalogue figures to compare against")
	}
	wantRules, _ := strconv.Atoi(m[1])
	wantCats, _ := strconv.Atoi(m[2])
	if wantRules != len(cfg.Rules) {
		t.Errorf("corpus README claims %d rules; the catalogue has %d", wantRules, len(cfg.Rules))
	}
	if wantCats != len(categories) {
		t.Errorf("corpus README claims %d rule categories; the catalogue has %d", wantCats, len(categories))
	}
	if gameRules == 0 {
		t.Fatal("no team_pair rules in the catalogue; the #94 limit write-up is describing rules that do not exist")
	}
	// #97 opened the team_pair rules: the schema can name an opponent and the
	// corpus carries a result. What it must not do is claim the gap is closed
	// when three of the four rules still have no event.
	if !strings.Contains(readme, strconv.Itoa(gameEvents)+"** `team_pair` event") {
		t.Errorf("corpus README does not state the real team_pair event count (%d)", gameEvents)
	}
	if missing := gameRules - countDistinctGameRules(c); missing > 0 {
		if !strings.Contains(readme, "**zero** events") {
			t.Errorf("%d team_pair rules still carry no event but the README no longer says so", missing)
		}
	}
}

// countDistinctGameRules counts the team_pair rules the corpus labels at
// least once.
func countDistinctGameRules(c evalcorpus.Corpus) int {
	seen := map[string]bool{}
	for _, a := range c.Articles {
		for _, ev := range a.Annotation.Events {
			if strings.HasPrefix(ev.Action, "game_") {
				seen[ev.Action] = true
			}
		}
	}
	return len(seen)
}
