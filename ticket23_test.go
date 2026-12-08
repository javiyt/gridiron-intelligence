package gridironintelligence

import (
	"reflect"
	"strings"
	"testing"
	"time"
)

// t23Article builds an article with the ticket-23 date fields. PublishedAt
// defaults to Tuesday 2026-12-01 21:00 UTC (DST, after the US fall-back).
func t23Article(id, title, content, eventDate, tz string) Article {
	return Article{
		ID:          id,
		Competition: NFL,
		Title:       title,
		Content:     content,
		PublishedAt: time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC),
		EventDate:   eventDate,
		Timezone:    tz,
	}
}

func t23Event(t *testing.T, f Features, action string) Event {
	t.Helper()
	evs := findAction(f, action)
	if len(evs) != 1 {
		t.Fatalf("want exactly one %q event, got %d: %+v", action, len(evs), f.Events)
	}
	return evs[0]
}

func t23Date(t *testing.T, ev Event) *EventDateInfo {
	t.Helper()
	if ev.Date == nil {
		t.Fatalf("event has no date info: %+v", ev)
	}
	return ev.Date
}

// AC-1: provenance and uncertainty are populated and correct.
func TestDateAC1ProvenanceAndUncertainty(t *testing.T) {
	e := newEngine(t)

	ev := t23Event(t, extract(t, e, t23Article("a1a", "t", "The Miami Dolphins signed John Smith.", "2026-11-30", "")), "signed")
	d := t23Date(t, ev)
	if d.Provenance != DateProvenanceArticleEventDate || d.Uncertainty != DateUncertaintyVerified || d.Precision != DatePrecisionDay {
		t.Fatalf("consumer date must be a verified day, got %+v", d)
	}
	if d.Date != "2026-11-30" || ev.EventDate != "2026-11-30" {
		t.Fatalf("date projection mismatch: %+v", ev)
	}
	if d.Retrospective {
		t.Fatal("current reference must not be retrospective")
	}

	ev = t23Event(t, extract(t, e, t23Article("a1b", "t", "The Miami Dolphins signed John Smith on November 30, 2026.", "", "")), "signed")
	d = t23Date(t, ev)
	if d.Provenance != DateProvenanceExplicitText || d.Uncertainty != DateUncertaintyLow || d.Precision != DatePrecisionDay {
		t.Fatalf("in-text explicit date must be low uncertainty, got %+v", d)
	}
}

// AC-2: no wall clock; repeated processing is deterministic.
func TestDateAC2NoWallClockAndDeterminism(t *testing.T) {
	e := newEngine(t)
	a := t23Article("a2", "t", "The Miami Dolphins signed John Smith yesterday.", "", "")
	a.PublishedAt = time.Date(2030, 6, 15, 12, 0, 0, 0, time.UTC)
	first := extract(t, e, a)
	ev := t23Event(t, first, "signed")
	if got := t23Date(t, ev).Date; got != "2030-06-14" {
		t.Fatalf("resolution must follow the supplied publication instant, not the wall clock; got %s", got)
	}
	again := extract(t, e, a)
	if !reflect.DeepEqual(first.Events, again.Events) || !reflect.DeepEqual(first.Warnings, again.Warnings) {
		t.Fatalf("not deterministic: %+v vs %+v", first.Events, again.Events)
	}
}

// AC-3: retrospective dates are flagged instead of silently blanked.
func TestDateAC3RetrospectiveDatesAreFlagged(t *testing.T) {
	e := newEngine(t)

	// Historical reference with a consumer-supplied date: the day is kept
	// and flagged, rather than silently cleared.
	ev := t23Event(t, extract(t, e, t23Article("a3a", "t", "The Miami Dolphins previously signed John Smith.", "2026-11-30", "")), "signed")
	d := t23Date(t, ev)
	if !d.Retrospective {
		t.Fatalf("historical reference must be flagged retrospective: %+v", d)
	}
	if ev.EventDate != "2026-11-30" {
		t.Fatalf("historical date must be preserved, got %q", ev.EventDate)
	}
	if ev.Primary {
		t.Fatal("retrospective event must not be primary")
	}
	if _, ok := Fingerprint(ev); ok {
		t.Fatal("retrospective event must not get a strict fingerprint")
	}

	// Historical game results still abstain entirely (ticket #21 contract):
	// the date is cleared and no event is emitted.
	f := extract(t, e, t23Article("a3b", "t", "The Miami Dolphins previously defeated the New York Jets.", "", ""))
	if len(f.Events) != 0 {
		t.Fatalf("historical game must abstain with no events, got %+v", f.Events)
	}
	if len(f.Warnings) == 0 {
		t.Fatal("historical game abstention must record a warning")
	}
}

// AC-5: precision, span and uncertainty match the clause form.
func TestDateAC5PrecisionSpanAndUncertainty(t *testing.T) {
	e := newEngine(t)

	ev := t23Event(t, extract(t, e, t23Article("a5a", "t", "The Miami Dolphins signed John Smith on November 30.", "", "")), "signed")
	d := t23Date(t, ev)
	if d.Precision != DatePrecisionDay || d.Uncertainty != DateUncertaintyMedium {
		t.Fatalf("month-day without year must be a day at medium uncertainty: %+v", d)
	}
	if ev.Date.Evidence == nil || ev.Date.Evidence.Text != "November 30" || ev.Date.Evidence.Field != "content" {
		t.Fatalf("bad evidence span: %+v", d.Evidence)
	}

	ev = t23Event(t, extract(t, e, t23Article("a5b", "t", "The Miami Dolphins signed John Smith last week.", "", "")), "signed")
	d = t23Date(t, ev)
	if d.Precision != DatePrecisionWeek || d.Uncertainty != DateUncertaintyMedium || d.Date != "2026-W48" {
		t.Fatalf("week reference must be week precision with the anchor week and no fabricated day: %+v", d)
	}

	ev = t23Event(t, extract(t, e, t23Article("a5c", "t", "The Miami Dolphins signed John Smith last season.", "", "")), "signed")
	d = t23Date(t, ev)
	if d.Precision != DatePrecisionSeason || d.Uncertainty != DateUncertaintyLow {
		t.Fatalf("last season with a documented season year must be season scope at low uncertainty: %+v", d)
	}
}

// AC-7: the event time differs from publication time where applicable;
// the 2026-12-31 / January 2 boundary resolves conservatively to 2026.
func TestDateAC7EventVsPublicationTime(t *testing.T) {
	e := newEngine(t)
	a := t23Article("a7", "t", "The Miami Dolphins signed John Smith on January 2.", "", "")
	a.PublishedAt = time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC)
	ev := t23Event(t, extract(t, e, a), "signed")
	d := t23Date(t, ev)
	if d.Date != "2026-01-02" {
		t.Fatalf("boundary must resolve conservatively to 2026-01-02, got %+v", d)
	}
	if d.Uncertainty != DateUncertaintyApprox {
		t.Fatalf("historical reference must be approx, got %s", d.Uncertainty)
	}
	if d.Time == nil {
		t.Fatal("day-precise date must carry an event time")
	}
	if d.Time.Equal(a.PublishedAt) {
		t.Fatal("event time must not equal the publication time")
	}
}

// AC-8: yesterday resolves against the supplied timezone.
func TestDateAC8YesterdayInSuppliedTimezone(t *testing.T) {
	e := newEngine(t)
	const content = "The Miami Dolphins signed John Smith yesterday."

	ev := t23Event(t, extract(t, e, t23Article("a8a", "t", content, "", "America/New_York")), "signed")
	d := t23Date(t, ev)
	if d.Date != "2026-11-30" || d.Zone != "America/New_York" {
		t.Fatalf("want 2026-11-30 in America/New_York, got %+v", d)
	}
	// 2026-12-01T21:00Z is already December 2 in Auckland (UTC+13).
	ev = t23Event(t, extract(t, e, t23Article("a8b", "t", content, "", "Pacific/Auckland")), "signed")
	d = t23Date(t, ev)
	if d.Date != "2026-12-01" || d.Zone != "Pacific/Auckland" {
		t.Fatalf("want 2026-12-01 in Pacific/Auckland, got %+v", d)
	}
}

// AC-9: "around midnight on Monday" resolves to a UTC instant, not an
// ambiguous day label.
func TestDateAC9MondayAroundMidnight(t *testing.T) {
	e := newEngine(t)
	ev := t23Event(t, extract(t, e, t23Article("a9", "t", "The Miami Dolphins signed John Smith around midnight on Monday.", "", "UTC")), "signed")
	d := t23Date(t, ev)
	if d.Precision != DatePrecisionWeek || d.Uncertainty != DateUncertaintyMedium {
		t.Fatalf("got %+v", d)
	}
	if d.Time == nil || !d.Time.Equal(time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("want UTC instant 2026-11-30T00:00Z, got %+v", d.Time)
	}
	if d.Provenance != DateProvenanceRelativeText {
		t.Fatalf("got provenance %s", d.Provenance)
	}
	if _, ok := Fingerprint(ev); ok {
		t.Fatal("week-precision event must not get a strict fingerprint")
	}
}

// AC-10: "last season" produces season scope, non-primary and no fabricated
// date or season.
func TestDateAC10LastSeasonScope(t *testing.T) {
	e := newEngine(t)
	ev := t23Event(t, extract(t, e, t23Article("a10", "t", "The Miami Dolphins signed John Smith last season.", "", "")), "signed")
	d := t23Date(t, ev)
	if d.Precision != DatePrecisionSeason || !d.Retrospective || d.Provenance != DateProvenanceSeasonScope {
		t.Fatalf("got %+v", d)
	}
	if d.Date != "" || ev.EventDate != "" {
		t.Fatalf("season scope must not fabricate a day: %+v", ev)
	}
	if ev.Season != "" {
		t.Fatalf("undocumented season must not be fabricated, got %q", ev.Season)
	}
	if ev.Primary {
		t.Fatal("season-scoped event must not be primary")
	}
}

// AC-11: two dated actions in one article produce two events with their
// own dates.
func TestDateAC11TwoDatesOneArticle(t *testing.T) {
	e := newEngine(t)
	f := extract(t, e, t23Article("a11", "Dolphins roster moves", "The Miami Dolphins signed John Smith on Friday, November 27 and waived Jane Doe on Saturday, November 28.", "", ""))
	signed := t23Event(t, f, "signed")
	waived := t23Event(t, f, "waived")
	if signed.Person == nil || signed.Person.Name != "John Smith" || waived.Person == nil || waived.Person.Name != "Jane Doe" {
		t.Fatalf("wrong persons: %+v %+v", signed.Person, waived.Person)
	}
	if got := t23Date(t, signed).Date; got != "2026-11-27" {
		t.Fatalf("signed date got %s", got)
	}
	if got := t23Date(t, waived).Date; got != "2026-11-28" {
		t.Fatalf("waived date got %s", got)
	}
	if signed.EventDate == waived.EventDate {
		t.Fatal("coordinated clauses must keep distinct dates")
	}
	if len(f.Warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", f.Warnings)
	}
}

// AC-12: DST, year boundary and missing timezone edges.
func TestDateAC12EdgeBoundaries(t *testing.T) {
	e := newEngine(t)
	const content = "The Miami Dolphins signed John Smith yesterday."

	// DST fall-back day (2026-11-01): 05:00Z is 01:00 EDT on November 1.
	ev := t23Event(t, extract(t, e, withPub(t23Article("a12a", "t", content, "", "America/New_York"), time.Date(2026, 11, 1, 5, 0, 0, 0, time.UTC))), "signed")
	if got := t23Date(t, ev).Date; got != "2026-10-31" {
		t.Fatalf("fall-back yesterday got %s", got)
	}

	// "last week" across the year boundary stays week-precision.
	f := extract(t, e, withPub(t23Article("a12b", "t", "The Miami Dolphins signed Jane Doe last week.", "", ""), time.Date(2027, 1, 2, 0, 30, 0, 0, time.UTC)))
	ev = t23Event(t, f, "signed")
	if got := t23Date(t, ev).Precision; got != DatePrecisionWeek {
		t.Fatalf("year-boundary last week got precision %s", got)
	}

	// Unsupported relative references abstain with a warning.
	f = extract(t, e, t23Article("a12c", "t", "The Miami Dolphins signed John Smith early next summer.", "", ""))
	ev = t23Event(t, f, "signed")
	if ev.Date != nil {
		t.Fatalf("unsupported reference must abstain, got %+v", ev.Date)
	}
	found := false
	for _, w := range f.Warnings {
		if strings.Contains(w, "unsupported relative date") {
			found = true
		}
	}
	if !found {
		t.Fatalf("want unsupported-date warning, got %v", f.Warnings)
	}

	// Conflicting dates: the article field wins and downgrades.
	f = extract(t, e, t23Article("a12d", "t", "The Miami Dolphins signed John Smith on November 30, 2026.", "2026-12-01", ""))
	ev = t23Event(t, f, "signed")
	d := t23Date(t, ev)
	if d.Date != "2026-12-01" || d.Provenance != DateProvenanceArticleEventDate || d.Uncertainty != DateUncertaintyMedium {
		t.Fatalf("conflict handling got %+v", d)
	}
	found = false
	for _, w := range f.Warnings {
		if strings.Contains(w, "conflicting dates") {
			found = true
		}
	}
	if !found {
		t.Fatalf("want conflict warning, got %v", f.Warnings)
	}
}

func withPub(a Article, pub time.Time) Article {
	a.PublishedAt = pub
	return a
}

// AC-13: fingerprinting requires a verified, day-precise, non-retrospective
// date.
func TestDateAC13FingerprintPrecision(t *testing.T) {
	e := newEngine(t)

	ok := func(content, eventDate string) bool {
		ev := t23Event(t, extract(t, e, t23Article("a13", "t", content, eventDate, "")), "signed")
		_, ok := Fingerprint(ev)
		return ok
	}
	if !ok("The Miami Dolphins signed John Smith.", "2026-11-30") {
		t.Fatal("verified day must fingerprint")
	}
	if ok("The Miami Dolphins signed John Smith on November 30, 2026.", "") {
		t.Fatal("low-uncertainty in-text day must not fingerprint")
	}
	if ok("The Miami Dolphins signed John Smith last week.", "") {
		t.Fatal("week precision must not fingerprint")
	}
	if ok("The Miami Dolphins signed John Smith last season.", "") {
		t.Fatal("season scope must not fingerprint")
	}
	if ok("The Miami Dolphins previously signed John Smith.", "2026-11-30") {
		t.Fatal("retrospective date must not fingerprint")
	}
}

// AC-15: the committed fixture resolves deterministically with the
// expected values.
func TestDateAC15FixtureDeterminismAndExpectedValues(t *testing.T) {
	e := newEngine(t)
	var arts []Article
	readJSONFile(t, "testdata/dates-ticket23.json", &arts)
	if len(arts) != 7 {
		t.Fatalf("want 7 fixture articles, got %d", len(arts))
	}
	features := make([]Features, 0, len(arts))
	for _, a := range arts {
		first := extract(t, e, a)
		again := extract(t, e, a)
		if !reflect.DeepEqual(first.Events, again.Events) || !reflect.DeepEqual(first.Warnings, again.Warnings) {
			t.Fatalf("article %s not deterministic", a.ID)
		}
		features = append(features, first)
	}
	byID := make(map[string]Features, len(arts))
	for i, a := range arts {
		byID[a.ID] = features[i]
	}

	ev := t23Event(t, byID["dst"], "signed")
	if d := t23Date(t, ev); d.Date != "2026-10-31" || d.Zone != "America/New_York" {
		t.Fatalf("dst fixture got %+v", d)
	}
	ev = t23Event(t, byID["auckland"], "signed")
	if d := t23Date(t, ev); d.Date != "2026-12-01" || d.Zone != "Pacific/Auckland" {
		t.Fatalf("auckland fixture got %+v", d)
	}
	ev = t23Event(t, byID["year-boundary"], "signed")
	if d := t23Date(t, ev); d.Precision != DatePrecisionWeek {
		t.Fatalf("year-boundary fixture got %+v", d)
	}
	ev = t23Event(t, byID["conflict"], "signed")
	d := t23Date(t, ev)
	if d.Date != "2026-12-01" || d.Uncertainty != DateUncertaintyMedium {
		t.Fatalf("conflict fixture got %+v", d)
	}
	two := byID["two-days"]
	if got := t23Date(t, t23Event(t, two, "signed")).Date; got != "2026-11-27" {
		t.Fatalf("two-days signed got %s", got)
	}
	if got := t23Date(t, t23Event(t, two, "waived")).Date; got != "2026-11-28" {
		t.Fatalf("two-days waived got %s", got)
	}
	ev = t23Event(t, byID["last-season"], "signed")
	d = t23Date(t, ev)
	if d.Precision != DatePrecisionSeason || !d.Retrospective || ev.EventDate != "" || ev.Primary {
		t.Fatalf("last-season fixture got %+v (primary=%v)", d, ev.Primary)
	}
	ev = t23Event(t, byID["no-tz"], "signed")
	if d := t23Date(t, ev); d.Date != "2026-11-30" || d.Zone != "" {
		t.Fatalf("no-tz fixture got %+v", d)
	}
}

// AC-17: public API additions and timezone validation.
func TestDateAC17PublicAPIAndTimezoneValidation(t *testing.T) {
	// Public aliases for the date model exist and round-trip.
	var di EventDateInfo
	di.Date = "2026-11-30"
	di.Zone = "America/New_York"
	di.Precision = DatePrecisionDay
	di.Uncertainty = DateUncertaintyVerified
	di.Provenance = DateProvenanceArticleEventDate
	var p DateProvenance = DateProvenanceExplicitText
	var pr DatePrecision = DatePrecisionWeek
	var u DateUncertainty = DateUncertaintyHigh
	_ = p
	_ = pr
	_ = u

	pub := time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC)
	base := func(tz string) Article {
		return Article{ID: "a", Competition: NFL, Title: "t", Content: "The Miami Dolphins signed John Smith.", PublishedAt: pub, Timezone: tz}
	}
	if err := ValidateArticle(base("Not/AZone")); err == nil || !strings.Contains(err.Error(), "timezone") {
		t.Fatalf("unresolvable timezone must be rejected with ErrInvalidTimezone, got %v", err)
	}
	if err := ValidateArticle(base("America/New_York")); err != nil {
		t.Fatalf("resolvable timezone must be accepted, got %v", err)
	}
	if err := ValidateArticle(base("")); err != nil {
		t.Fatalf("empty timezone must be accepted, got %v", err)
	}
}
