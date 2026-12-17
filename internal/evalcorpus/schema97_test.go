package evalcorpus

// Schema-widening tests for ticket #97.
//
// The schema gained an opponent, score, venue and date on an event, and
// expected diagnostics, an expected cluster and evidence spans on an
// annotation. The point of those fields is that they can be *checked*: the
// family and action vocabularies come from the rule catalogue rather than from
// a list kept here, so a rule added to the catalogue without corpus coverage
// is visible instead of silently absent.

import (
	"strings"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

// TestT97GameResultIsLabelable is the headline criterion: a game result can
// name its opponent, score, venue and date, and validates.
func TestT97GameResultIsLabelable(t *testing.T) {
	cfg := t97Catalog(t)
	c := baseCorpus()
	// NFL already has an article; give it a game event alongside.
	c.Articles[0].Annotation.Family = "game"
	c.Articles[0].Annotation.Events = []Event{{
		Action:      "game_win",
		Team:        "nfl.kansas_city_chiefs",
		Opponent:    "nfl.las_vegas_raiders",
		Score:       "27-10",
		Venue:       "Arrowhead Stadium",
		Date:        "2026-09-14",
		Competition: "NFL",
		Status:      "asserted",
	}}
	if err := Validate(c, cfg); err != nil {
		t.Fatalf("a labelled game result must validate: %v", err)
	}
}

// TestT97TeamPairWithoutOpponentIsRejected is the other half of the criterion:
// the validator must reject a team_pair event that names no opponent. A game
// result with no opponent is not a result.
func TestT97TeamPairWithoutOpponentIsRejected(t *testing.T) {
	cfg := t97Catalog(t)
	for _, action := range []string{"game_win", "game_loss", "game_preview", "game_prediction"} {
		c := baseCorpus()
		c.Articles[0].Annotation.Family = "game"
		c.Articles[0].Annotation.Events = []Event{{
			Action: action, Team: "nfl.kansas_city_chiefs", Competition: "NFL", Status: "asserted",
		}}
		err := Validate(c, cfg)
		if err == nil || !strings.Contains(err.Error(), "must name an opponent") {
			t.Errorf("%s with no opponent: want an opponent error, got %v", action, err)
		}
	}
}

// TestT97PersonRuleStillNeedsAPerson is the regression guard on the relaxation
// above: a person rule must still name a person, and only team_pair rules are
// allowed to omit one.
func TestT97PersonRuleStillNeedsAPerson(t *testing.T) {
	cfg := t97Catalog(t)
	c := baseCorpus()
	c.Articles[0].Annotation.Events = []Event{{
		Action: "signed", Team: "nfl.miami_dolphins", Competition: "NFL", Status: "asserted",
	}}
	err := Validate(c, cfg)
	if err == nil || !strings.Contains(err.Error(), "must name a person") {
		t.Fatalf("a person rule with no person must be rejected, got %v", err)
	}
}

// TestT97ScoreRequiresDate pins why the two fields are coupled.
func TestT97ScoreRequiresDate(t *testing.T) {
	cfg := t97Catalog(t)
	c := baseCorpus()
	c.Articles[0].Annotation.Family = "game"
	c.Articles[0].Annotation.Events = []Event{{
		Action: "game_win", Team: "nfl.kansas_city_chiefs", Opponent: "nfl.las_vegas_raiders",
		Score: "27-10", Competition: "NFL", Status: "asserted",
	}}
	err := Validate(c, cfg)
	if err == nil || !strings.Contains(err.Error(), "score with no date") {
		t.Fatalf("a score with no date must be rejected, got %v", err)
	}
}

// TestT97ExpectedDiagnosticsAreLabelable covers the diagnostics criterion.
func TestT97ExpectedDiagnosticsAreLabelable(t *testing.T) {
	cfg := t97Catalog(t)
	c := baseCorpus()
	c.Articles[0].Annotation.Diagnostics = []Diagnostic{
		{Code: "missing_event_date", Rule: "signed", Note: "the text gives no day"},
		{Code: "no_structured_event"},
	}
	if err := Validate(c, cfg); err != nil {
		t.Fatalf("a labelled diagnostic must validate: %v", err)
	}
}

// TestT97UnknownDiagnosticIsRejected is the criterion that matters: a corpus
// that expects a diagnostic the engine cannot emit must fail. The engine's own
// code list is the authority, so a typo or a stale label is caught offline.
func TestT97UnknownDiagnosticIsRejected(t *testing.T) {
	cfg := t97Catalog(t)
	c := baseCorpus()
	c.Articles[0].Annotation.Diagnostics = []Diagnostic{{Code: "not_a_diagnostic"}}
	err := Validate(c, cfg)
	if err == nil || !strings.Contains(err.Error(), "not a code the engine can emit") {
		t.Fatalf("an unknown diagnostic code must be rejected, got %v", err)
	}
}

// TestT97DiagnosticRuleMustExist checks the optional rule reference.
func TestT97DiagnosticRuleMustExist(t *testing.T) {
	cfg := t97Catalog(t)
	c := baseCorpus()
	c.Articles[0].Annotation.Diagnostics = []Diagnostic{
		{Code: "missing_event_date", Rule: "no_such_rule"},
	}
	err := Validate(c, cfg)
	if err == nil || !strings.Contains(err.Error(), "which the catalogue does not have") {
		t.Fatalf("a diagnostic naming a missing rule must be rejected, got %v", err)
	}
}

// TestT97ClusterMembershipIsLabelable covers the clustering criterion: an
// article can say which group it must end up in.
func TestT97ClusterMembershipIsLabelable(t *testing.T) {
	cfg := t97Catalog(t)
	c := baseCorpus()
	c.Articles[0].Annotation.Cluster = "cluster-nfl-ir"
	c.Articles[1].Annotation.Cluster = "cluster-nfl-ir"
	c.Articles[2].Annotation.Cluster = "cluster-nfl-ir"
	if err := Validate(c, cfg); err != nil {
		t.Fatalf("labelled cluster membership must validate: %v", err)
	}

	c.Articles[0].Annotation.Cluster = " cluster-nfl-ir "
	err := Validate(c, cfg)
	if err == nil || !strings.Contains(err.Error(), "surrounding whitespace") {
		t.Fatalf("a cluster id with padding must be rejected, got %v", err)
	}
}

// TestT97SpansAreLabelable covers the evidence-span criterion, including the
// bound that a span cannot run past the field it points at.
func TestT97SpansAreLabelable(t *testing.T) {
	cfg := t97Catalog(t)
	c := baseCorpus()
	c.Articles[0].Annotation.Spans = []Span{
		{Field: "title", Start: 0, End: len(c.Articles[0].Title)},
		{Field: "content", Start: 0, End: 5},
	}
	if err := Validate(c, cfg); err != nil {
		t.Fatalf("labelled spans must validate: %v", err)
	}

	for _, tc := range []struct {
		name string
		sp   Span
		want string
	}{
		{"inverted", Span{Field: "title", Start: 5, End: 2}, "start < end"},
		{"negative", Span{Field: "title", Start: -1, End: 4}, "start < end"},
		{"past the field", Span{Field: "title", Start: 0, End: 9999}, "past the"},
		{"unknown field", Span{Field: "subtitle", Start: 0, End: 3}, "unknown field"},
	} {
		c := baseCorpus()
		c.Articles[0].Annotation.Spans = []Span{tc.sp}
		err := Validate(c, cfg)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("span %s: want an error containing %q, got %v", tc.name, tc.want, err)
		}
	}
}

// TestT97VocabularyComesFromTheCatalogue is the anti-drift criterion: the
// family and action vocabularies are the catalogue's, so an action that is not
// a rule is rejected and a family that is not a category is rejected.
func TestT97VocabularyComesFromTheCatalogue(t *testing.T) {
	cfg := t97Catalog(t)

	c := baseCorpus()
	c.Articles[0].Annotation.Events[0].Action = "signed_soon"
	err := Validate(c, cfg)
	if err == nil || !strings.Contains(err.Error(), "is not a rule in the catalogue") {
		t.Errorf("an action outside the catalogue must be rejected, got %v", err)
	}

	c = baseCorpus()
	c.Articles[0].Annotation.Family = "transaction"
	err = Validate(c, cfg)
	if err == nil || !strings.Contains(err.Error(), "rule catalogue categories") {
		t.Errorf("the old four-family vocabulary must be rejected, got %v", err)
	}
}

// TestT97FamilyMustAgreeWithTheEvents pins the consistency rule: an article
// belongs to one family, and its events belong to it.
func TestT97FamilyMustAgreeWithTheEvents(t *testing.T) {
	cfg := t97Catalog(t)
	c := baseCorpus()
	c.Articles[0].Annotation.Family = "coaching"
	err := Validate(c, cfg)
	if err == nil || !strings.Contains(err.Error(), "but the article family is") {
		t.Fatalf("a family disagreeing with its events must be rejected, got %v", err)
	}
}

// TestT97V1IsStillReadable is the versioning decision written down as a test:
// a v1 document keeps validating, because every v2 field is optional.
func TestT97V1IsStillReadable(t *testing.T) {
	cfg := t97Catalog(t)
	c := baseCorpus()
	c.Version = "1"
	if err := Validate(c, cfg); err != nil {
		t.Fatalf("a v1 corpus must still validate: %v", err)
	}

	c.Version = "3"
	err := Validate(c, cfg)
	if err == nil || !strings.Contains(err.Error(), "unsupported version") {
		t.Fatalf("an unknown version must be rejected, got %v", err)
	}
	if !ReadableVersions["1"] || !ReadableVersions[CorpusVersion] {
		t.Error("the readable version set must include v1 and the current version")
	}
}

// TestT97ReportNeedsTheCatalogue checks that the report cannot be produced
// without the vocabulary it reports over.
func TestT97ReportNeedsTheCatalogue(t *testing.T) {
	c := baseCorpus()
	rep, err := c.Report(t97Catalog(t))
	if err != nil {
		t.Fatalf("report: %v", err)
	}
	if rep.CorpusVersion != CorpusVersion {
		t.Errorf("report records version %q, want %q", rep.CorpusVersion, CorpusVersion)
	}
	if rep.TotalArticles != len(c.Articles) {
		t.Errorf("report counts %d articles, want %d", rep.TotalArticles, len(c.Articles))
	}
	if _, err := c.Report(domain.Config{}); err == nil {
		t.Error("an empty catalogue must not produce a report: the vocabulary would be uncheckable")
	}
}
