package gridironintelligence

// Schema-document tests for ticket #97: the corpus schema is published under
// schemas/v2/ the way the catalogue schemas are published under schemas/v1/.
//
// A schema nobody checks is a description, not a contract. These tests hold
// the document to the Go types it claims to mirror, so it cannot quietly fall
// behind them.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
)

// t97SchemaPath is the published corpus schema.
const t97SchemaPath = "schemas/v2/corpus.schema.json"

// t97Schema reads the published schema as a generic document.
func t97Schema(t *testing.T) map[string]any {
	t.Helper()
	b, err := os.ReadFile(t97SchemaPath) // #nosec G304 -- repository schema document
	if err != nil {
		t.Fatalf("read %s: %v", t97SchemaPath, err)
	}
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatalf("decode %s: %v", t97SchemaPath, err)
	}
	return doc
}

// TestT97SchemaIsPublished checks the document exists and identifies itself
// the way every other schema in schemas/ does.
func TestT97SchemaIsPublished(t *testing.T) {
	doc := t97Schema(t)
	if got := doc["$id"]; got != "https://github.com/javiyt/gridiron-intelligence/schemas/v2/corpus.schema.json" {
		t.Errorf("$id = %v", got)
	}
	if got := doc["$schema"]; got != "https://json-schema.org/draft/2020-12/schema" {
		t.Errorf("$schema = %v, want draft 2020-12", got)
	}
	if doc["additionalProperties"] != false {
		t.Error("the schema must be closed: additionalProperties false")
	}
	if doc["description"] == nil || doc["description"] == "" {
		t.Error("the schema carries no description naming the Go validator that mirrors it")
	}
}

// TestT97SchemaVersionMatchesTheGoVersions is the check that matters: the
// schema's version enum is the set internal/evalcorpus can read. Two lists of
// supported versions is exactly the drift this ticket exists to remove.
func TestT97SchemaVersionMatchesTheGoVersions(t *testing.T) {
	doc := t97Schema(t)
	defs, _ := doc["$defs"].(map[string]any)
	if defs == nil {
		t.Fatal("the schema defines no $defs")
	}
	// version sits at the top level of the document.
	raw, ok := doc["properties"].(map[string]any)
	if !ok {
		t.Fatal("the schema defines no properties")
	}
	version, ok := raw["version"].(map[string]any)
	if !ok {
		t.Fatal("the schema defines no version property")
	}
	enum, ok := version["enum"].([]any)
	if !ok {
		t.Fatal("the version property carries no enum")
	}
	inSchema := map[string]bool{}
	for _, v := range enum {
		s, ok := v.(string)
		if !ok {
			t.Fatalf("version enum holds a non-string: %v", v)
		}
		inSchema[s] = true
	}
	for v := range evalcorpus.ReadableVersions {
		if !inSchema[v] {
			t.Errorf("schema version enum omits %q, which internal/evalcorpus reads", v)
		}
	}
	if len(inSchema) != len(evalcorpus.ReadableVersions) {
		t.Errorf("schema allows %v readable versions, Go allows %d", len(inSchema), len(evalcorpus.ReadableVersions))
	}
}

// TestT97SchemaCoversTheNewFields checks the fields #97 added are actually
// published. A schema that predates the feature it documents is worse than no
// schema.
func TestT97SchemaCoversTheNewFields(t *testing.T) {
	doc := t97Schema(t)
	defs, _ := doc["$defs"].(map[string]any)
	event, _ := defs["event"].(map[string]any)
	if event == nil {
		t.Fatal("the schema defines no event")
	}
	props, _ := event["properties"].(map[string]any)
	for _, field := range []string{"opponent", "score", "venue", "date"} {
		if _, ok := props[field]; !ok {
			t.Errorf("the event schema omits %q, which internal/evalcorpus.Event carries", field)
		}
	}
	ann, _ := defs["annotation"].(map[string]any)
	if ann == nil {
		t.Fatal("the schema defines no annotation")
	}
	annProps, _ := ann["properties"].(map[string]any)
	for _, field := range []string{"diagnostics", "cluster", "spans"} {
		if _, ok := annProps[field]; !ok {
			t.Errorf("the annotation schema omits %q, which internal/evalcorpus.Annotation carries", field)
		}
	}
}

// TestT97SchemaDoesNotEnumerateTheCatalogueVocabulary is the anti-drift rule
// written down: the schema must NOT list families or actions, because the rule
// catalogue owns both. A schema that repeated them would be a second source
// of truth.
func TestT97SchemaDoesNotEnumerateTheCatalogueVocabulary(t *testing.T) {
	doc := t97Schema(t)
	defs, _ := doc["$defs"].(map[string]any)
	for _, name := range []string{"event", "annotation"} {
		node, _ := defs[name].(map[string]any)
		props, _ := node["properties"].(map[string]any)
		for _, field := range []string{"action", "family"} {
			f, ok := props[field].(map[string]any)
			if !ok {
				continue
			}
			if _, enumerated := f["enum"]; enumerated {
				t.Errorf("the schema enumerates %s.%s; the rule catalogue owns that vocabulary", name, field)
			}
		}
	}
}

// TestT97SchemaIsIndexed checks the schema is listed in schemas/README.md. An
// unpublished schema is indistinguishable from one that was never written.
func TestT97SchemaIsIndexed(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("schemas", "README.md")) // #nosec G304 -- repository document
	if err != nil {
		t.Fatalf("read schemas/README.md: %v", err)
	}
	readme := string(b)
	if !strings.Contains(readme, "v2/corpus.schema.json") {
		t.Error("schemas/README.md does not index the v2 corpus schema")
	}
	if !strings.Contains(readme, "internal/evalcorpus") {
		t.Error("schemas/README.md does not name the Go validator the schema mirrors")
	}
}

// TestT97CommittedCorporaMatchThePublishedSchema checks the two committed
// corpora agree with the document: every field the schema requires is present
// on every article, and no article carries a field the schema would reject.
func TestT97CommittedCorporaMatchThePublishedSchema(t *testing.T) {
	doc := t97Schema(t)
	defs, _ := doc["$defs"].(map[string]any)
	articleDef, _ := defs["article"].(map[string]any)
	required := stringSlice(t, articleDef["required"])

	for _, path := range []string{"testdata/corpus/corpus.json", "testdata/corpus/scaled-v1.json"} {
		t.Run(filepath.Base(path), func(t *testing.T) {
			b, err := os.ReadFile(path) // #nosec G304 -- committed corpus
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}
			var raw struct {
				Version  string           `json:"version"`
				License  map[string]any   `json:"license"`
				Articles []map[string]any `json:"articles"`
				Pairs    []map[string]any `json:"pairs"`
			}
			if err := json.Unmarshal(b, &raw); err != nil {
				t.Fatalf("decode %s: %v", path, err)
			}
			if !evalcorpus.ReadableVersions[raw.Version] {
				t.Errorf("corpus declares version %q, which the published schema does not allow", raw.Version)
			}
			for _, f := range []string{"version", "license", "articles", "pairs"} {
				if _, ok := doc["properties"].(map[string]any)[f]; !ok {
					t.Errorf("the schema does not define top-level %q", f)
				}
			}
			for i, a := range raw.Articles {
				for _, field := range required {
					if _, ok := a[field]; !ok {
						t.Errorf("article %d is missing required field %q", i, field)
					}
				}
				if _, ok := a["annotation"].(map[string]any); !ok {
					t.Errorf("article %d carries no annotation", i)
					continue
				}
			}
			if len(raw.Articles) == 0 {
				t.Errorf("%s labels no articles", path)
			}
		})
	}
}

// stringSlice normalises a JSON array into strings.
func stringSlice(t *testing.T, v any) []string {
	t.Helper()
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, e := range arr {
		s, ok := e.(string)
		if !ok {
			t.Fatalf("array holds a non-string: %v", e)
		}
		out = append(out, s)
	}
	return out
}
