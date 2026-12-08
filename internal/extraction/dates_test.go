package extraction

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

// Reference publication instant: Tuesday 2026-12-01 21:00 UTC.
var refPub = time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC)

func fullSpan(clause string) [2]int { return [2]int{0, len(clause)} }

func wantTime(t *testing.T, got *time.Time, want time.Time) {
	t.Helper()
	if got == nil {
		t.Fatalf("expected time %s, got nil", want)
	}
	if !got.Equal(want) {
		t.Fatalf("expected time %s, got %s", want, *got)
	}
}

func wantNoTime(t *testing.T, got *time.Time) {
	t.Helper()
	if got != nil {
		t.Fatalf("expected nil time, got %s", *got)
	}
}

func TestResolveEventDateExplicitForms(t *testing.T) {
	cases := []struct {
		name   string
		clause string
		pub    time.Time
		zone   *time.Location
		want   domain.EventDateInfo
		span   string // expected evidence text
		rule   string // expected evidence rule
	}{
		{
			name:   "iso date",
			clause: "The Miami Dolphins signed John Smith on 2026-11-30.",
			pub:    refPub,
			want:   domain.EventDateInfo{Date: "2026-11-30", Zone: "", Precision: domain.DatePrecisionDay, Uncertainty: domain.DateUncertaintyLow, Provenance: domain.DateProvenanceExplicitText},
			span:   "2026-11-30", rule: formExplicitISO,
		},
		{
			name:   "long form with comma",
			clause: "The Miami Dolphins signed John Smith on November 30, 2026.",
			pub:    refPub,
			want:   domain.EventDateInfo{Date: "2026-11-30", Zone: "", Precision: domain.DatePrecisionDay, Uncertainty: domain.DateUncertaintyLow, Provenance: domain.DateProvenanceExplicitText},
			span:   "November 30, 2026", rule: formExplicitFull,
		},
		{
			name:   "abbreviation with ordinal",
			clause: "The Miami Dolphins signed John Smith on Nov 30th 2026.",
			pub:    refPub,
			want:   domain.EventDateInfo{Date: "2026-11-30", Zone: "", Precision: domain.DatePrecisionDay, Uncertainty: domain.DateUncertaintyLow, Provenance: domain.DateProvenanceExplicitText},
			span:   "Nov 30th 2026", rule: formExplicitFull,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, warnings := ResolveEventDate(c.pub, c.zone, c.clause, "content", fullSpan(c.clause), "", "")
			if len(warnings) != 0 {
				t.Fatalf("unexpected warnings: %v", warnings)
			}
			wantInstant := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
			want := c.want
			want.Time = &wantInstant
			if got.Date != want.Date || got.Precision != want.Precision || got.Uncertainty != want.Uncertainty || got.Provenance != want.Provenance || got.Zone != want.Zone || got.Retrospective {
				t.Fatalf("got %+v", got)
			}
			wantTime(t, got.Time, wantInstant)
			if got.Evidence == nil || got.Evidence.Text != c.span || got.Evidence.Rule != c.rule || got.Evidence.Field != "content" {
				t.Fatalf("bad evidence: %+v", got.Evidence)
			}
		})
	}
}

func TestResolveEventDateMonthDayYearInference(t *testing.T) {
	t.Run("recent same-year month day is medium", func(t *testing.T) {
		got, warnings := ResolveEventDate(refPub, nil, "The Miami Dolphins signed John Smith on November 30.", "content", fullSpan("The Miami Dolphins signed John Smith on November 30."), "", "")
		if len(warnings) != 0 {
			t.Fatalf("unexpected warnings: %v", warnings)
		}
		if got.Date != "2026-11-30" || got.Uncertainty != domain.DateUncertaintyMedium || got.Precision != domain.DatePrecisionDay {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("year boundary resolves conservatively to the publication year (2026, not 2027)", func(t *testing.T) {
		clause := "The Miami Dolphins signed John Smith on January 2."
		pub := time.Date(2026, 12, 31, 21, 0, 0, 0, time.UTC)
		got, _ := ResolveEventDate(pub, nil, clause, "content", fullSpan(clause), "", "")
		if got.Date != "2026-01-02" {
			t.Fatalf("want conservative 2026-01-02, got %+v", got)
		}
		if got.Uncertainty != domain.DateUncertaintyApprox {
			t.Fatalf("historical reference must be approx, got %s", got.Uncertainty)
		}
	})
	t.Run("implied day more than 7 days after publication shifts back one year", func(t *testing.T) {
		clause := "The Miami Dolphins signed John Smith on December 30."
		pub := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
		got, _ := ResolveEventDate(pub, nil, clause, "content", fullSpan(clause), "", "")
		if got.Date != "2026-12-30" {
			t.Fatalf("want shifted 2026-12-30, got %+v", got)
		}
		if got.Uncertainty != domain.DateUncertaintyMedium {
			t.Fatalf("recent shifted date must be medium, got %s", got.Uncertainty)
		}
	})
}

func TestResolveEventDateRelativeForms(t *testing.T) {
	clause := "The Miami Dolphins signed John Smith yesterday."
	got, warnings := ResolveEventDate(refPub, nil, clause, "content", fullSpan(clause), "", "")
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if got.Date != "2026-11-30" || got.Precision != domain.DatePrecisionDay || got.Uncertainty != domain.DateUncertaintyLow || got.Provenance != domain.DateProvenanceRelativeText {
		t.Fatalf("got %+v", got)
	}
	if got.Evidence == nil || got.Evidence.Text != "yesterday" {
		t.Fatalf("bad evidence: %+v", got.Evidence)
	}

	todayClause := "The Miami Dolphins signed John Smith today."
	got, _ = ResolveEventDate(refPub, nil, todayClause, "content", fullSpan(todayClause), "", "")
	if got.Date != "2026-12-01" {
		t.Fatalf("want today 2026-12-01, got %+v", got)
	}
}

func TestResolveEventDateWeekAnchors(t *testing.T) {
	clause := "The Miami Dolphins signed John Smith on Monday."
	got, _ := ResolveEventDate(refPub, nil, clause, "content", fullSpan(clause), "", "")
	if got.Precision != domain.DatePrecisionWeek || got.Uncertainty != domain.DateUncertaintyMedium || got.Date != "2026-W49" {
		t.Fatalf("week anchor must be week precision with the ISO week of the anchor day: %+v", got)
	}
	wantNoTime(t, got.Time)
	if got.Evidence == nil || got.Evidence.Text != "Monday" {
		t.Fatalf("bad evidence: %+v", got.Evidence)
	}

	lastWeek := "The Miami Dolphins signed John Smith last week."
	got, _ = ResolveEventDate(refPub, nil, lastWeek, "content", fullSpan(lastWeek), "", "")
	if got.Precision != domain.DatePrecisionWeek || got.Uncertainty != domain.DateUncertaintyMedium || got.Provenance != domain.DateProvenanceRelativeText || got.Date != "2026-W48" {
		t.Fatalf("got %+v", got)
	}

	// Day name plus time approximation: week anchor with an approximated
	// instant on the anchor day (AC-9).
	mondayMidnight := "The Miami Dolphins signed John Smith around midnight on Monday."
	got, _ = ResolveEventDate(refPub, nil, mondayMidnight, "content", fullSpan(mondayMidnight), "", "")
	if got.Precision != domain.DatePrecisionWeek || got.Uncertainty != domain.DateUncertaintyMedium {
		t.Fatalf("got %+v", got)
	}
	wantTime(t, got.Time, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC))

	// The remaining approximation branches resolve to noon / late night on
	// the anchor day.
	mondayNoon := "The Miami Dolphins signed John Smith around noon on Monday."
	got, _ = ResolveEventDate(refPub, nil, mondayNoon, "content", fullSpan(mondayNoon), "", "")
	wantTime(t, got.Time, time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC))
	lateNight := "The Miami Dolphins signed John Smith late at night on Monday."
	got, _ = ResolveEventDate(refPub, nil, lateNight, "content", fullSpan(lateNight), "", "")
	wantTime(t, got.Time, time.Date(2026, 11, 30, 23, 0, 0, 0, time.UTC))
}

func TestResolveEventDateLastSeason(t *testing.T) {
	clause := "The Miami Dolphins signed John Smith last season."
	got, warnings := ResolveEventDate(refPub, nil, clause, "content", fullSpan(clause), "", "2026")
	if len(warnings) != 0 {
		t.Fatalf("unexpected warnings: %v", warnings)
	}
	if got.Precision != domain.DatePrecisionSeason || got.Uncertainty != domain.DateUncertaintyLow || got.Provenance != domain.DateProvenanceSeasonScope {
		t.Fatalf("got %+v", got)
	}
	if got.Date != "" || got.Time != nil {
		t.Fatalf("season scope must not fabricate a day: %+v", got)
	}
	if got.Evidence == nil || got.Evidence.Text != "last season" {
		t.Fatalf("bad evidence: %+v", got.Evidence)
	}

	// Without a documented season year the resolver abstains and warns.
	got, warnings = ResolveEventDate(refPub, nil, clause, "content", fullSpan(clause), "", "")
	if got != (domain.EventDateInfo{}) {
		t.Fatalf("want abstention, got %+v", got)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "no documented season year") {
		t.Fatalf("want season-year warning, got %v", warnings)
	}
}

func TestResolveEventDateUnsupportedAbstains(t *testing.T) {
	cases := []string{
		"The Miami Dolphins signed John Smith early next summer.",
		"The Miami Dolphins signed John Smith next week.",
		"The Miami Dolphins signed John Smith last month.",
		"The Miami Dolphins signed John Smith last year.",
		"The Miami Dolphins signed John Smith two days ago.",
		"The Miami Dolphins signed John Smith tomorrow.",
	}
	for _, clause := range cases {
		got, warnings := ResolveEventDate(refPub, nil, clause, "content", fullSpan(clause), "", "")
		if got != (domain.EventDateInfo{}) {
			t.Fatalf("%q: want abstention, got %+v", clause, got)
		}
		if len(warnings) != 1 || !strings.Contains(warnings[0], "unsupported relative date") {
			t.Fatalf("%q: want unsupported warning, got %v", clause, warnings)
		}
	}

	// A time approximation alone resolves nothing and warns nothing
	// (it is not a relative reference; it just cannot anchor).
	got, warnings := ResolveEventDate(refPub, nil, "The Miami Dolphins signed John Smith around midnight.", "content", fullSpan("The Miami Dolphins signed John Smith around midnight."), "", "")
	if got != (domain.EventDateInfo{}) {
		t.Fatalf("want abstention, got %+v", got)
	}
	if len(warnings) != 0 {
		t.Fatalf("no warning expected for an unanchored approximation, got %v", warnings)
	}
}

func TestResolveEventDateInvalidExplicitAbstains(t *testing.T) {
	for _, clause := range []string{
		"The Miami Dolphins signed John Smith on 2026-02-30.",
		"The Miami Dolphins signed John Smith on February 30, 2026.",
		"The Miami Dolphins signed John Smith on January 32, 2026.",
	} {
		got, warnings := ResolveEventDate(refPub, nil, clause, "content", fullSpan(clause), "", "")
		if got != (domain.EventDateInfo{}) {
			t.Fatalf("%q: want abstention, got %+v", clause, got)
		}
		if len(warnings) != 1 || !strings.Contains(warnings[0], "unresolvable explicit date") {
			t.Fatalf("%q: want unresolvable warning, got %v", clause, warnings)
		}
	}
}

func TestResolveEventDateNoDateNoWarning(t *testing.T) {
	clause := "The Miami Dolphins signed John Smith."
	got, warnings := ResolveEventDate(refPub, nil, clause, "content", fullSpan(clause), "", "")
	if got != (domain.EventDateInfo{}) {
		t.Fatalf("want zero info, got %+v", got)
	}
	if len(warnings) != 0 {
		t.Fatalf("no warnings expected, got %v", warnings)
	}
}

func TestResolveEventDateConsumerField(t *testing.T) {
	t.Run("field alone is a verified day", func(t *testing.T) {
		clause := "The Miami Dolphins signed John Smith."
		got, warnings := ResolveEventDate(refPub, nil, clause, "content", fullSpan(clause), "2026-11-30", "")
		if len(warnings) != 0 {
			t.Fatalf("unexpected warnings: %v", warnings)
		}
		if got.Date != "2026-11-30" || got.Precision != domain.DatePrecisionDay || got.Uncertainty != domain.DateUncertaintyVerified || got.Provenance != domain.DateProvenanceArticleEventDate {
			t.Fatalf("got %+v", got)
		}
		wantTime(t, got.Time, time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC))
		if got.Evidence != nil {
			t.Fatalf("field-provenance date must carry no text evidence, got %+v", got.Evidence)
		}
	})
	t.Run("matching in-text day confirms the field", func(t *testing.T) {
		clause := "The Miami Dolphins signed John Smith on November 30, 2026."
		got, warnings := ResolveEventDate(refPub, nil, clause, "content", fullSpan(clause), "2026-11-30", "")
		if len(warnings) != 0 {
			t.Fatalf("unexpected warnings: %v", warnings)
		}
		if got.Uncertainty != domain.DateUncertaintyVerified || got.Provenance != domain.DateProvenanceArticleEventDate {
			t.Fatalf("got %+v", got)
		}
		if got.Evidence == nil || got.Evidence.Text != "November 30, 2026" {
			t.Fatalf("confirmation must keep the text span evidence, got %+v", got.Evidence)
		}
	})
	t.Run("conflicting in-text day: field wins, warning, downgraded uncertainty", func(t *testing.T) {
		clause := "The Miami Dolphins signed John Smith on November 29, 2026."
		got, warnings := ResolveEventDate(refPub, nil, clause, "content", fullSpan(clause), "2026-11-30", "")
		if got.Date != "2026-11-30" || got.Uncertainty != domain.DateUncertaintyMedium || got.Provenance != domain.DateProvenanceArticleEventDate {
			t.Fatalf("got %+v", got)
		}
		if len(warnings) != 1 || !strings.Contains(warnings[0], "conflicting dates") {
			t.Fatalf("want conflict warning, got %v", warnings)
		}
	})
	t.Run("invalid field date abstains", func(t *testing.T) {
		clause := "The Miami Dolphins signed John Smith."
		got, warnings := ResolveEventDate(refPub, nil, clause, "content", fullSpan(clause), "2026-02-30", "")
		if got != (domain.EventDateInfo{}) {
			t.Fatalf("want abstention, got %+v", got)
		}
		if len(warnings) != 1 {
			t.Fatalf("want a warning, got %v", warnings)
		}
	})
	t.Run("invalid evidence span abstains", func(t *testing.T) {
		clause := "The Miami Dolphins signed John Smith."
		got, warnings := ResolveEventDate(refPub, nil, clause, "content", [2]int{5, 3}, "2026-11-30", "")
		if got != (domain.EventDateInfo{}) {
			t.Fatalf("want abstention, got %+v", got)
		}
		if len(warnings) != 1 || !strings.Contains(warnings[0], "invalid date evidence span") {
			t.Fatalf("want span warning, got %v", warnings)
		}
	})
}

func TestResolveEventDateZones(t *testing.T) {
	t.Run("yesterday follows the supplied zone, not UTC", func(t *testing.T) {
		// 2026-12-01T21:00Z is December 2 in Auckland (+13, DST).
		auckland, err := time.LoadLocation("Pacific/Auckland")
		if err != nil {
			t.Skipf("no tzdata: %v", err)
		}
		clause := "The Miami Dolphins signed Jane Doe yesterday."
		got, _ := ResolveEventDate(refPub, auckland, clause, "content", fullSpan(clause), "", "")
		if got.Date != "2026-12-01" {
			t.Fatalf("want Auckland yesterday 2026-12-01, got %+v", got)
		}
		if got.Zone != "Pacific/Auckland" {
			t.Fatalf("want zone Pacific/Auckland, got %q", got.Zone)
		}
	})
	t.Run("DST fall-back day: local-day arithmetic is unambiguous", func(t *testing.T) {
		ny, err := time.LoadLocation("America/New_York")
		if err != nil {
			t.Skipf("no tzdata: %v", err)
		}
		clause := "The Miami Dolphins signed John Smith yesterday."
		// 2026-11-01T05:00Z is 01:00 EDT on November 1 (the fall-back
		// day): the local day is November 1, so yesterday is October 31.
		pub := time.Date(2026, 11, 1, 5, 0, 0, 0, time.UTC)
		got, _ := ResolveEventDate(pub, ny, clause, "content", fullSpan(clause), "", "")
		if got.Date != "2026-10-31" || got.Zone != "America/New_York" {
			t.Fatalf("got %+v", got)
		}
		// The same UTC instant class on October 31 (17:00 EDT local)
		// resolves yesterday to October 30.
		pub = time.Date(2026, 10, 31, 21, 0, 0, 0, time.UTC)
		got, _ = ResolveEventDate(pub, ny, clause, "content", fullSpan(clause), "", "")
		if got.Date != "2026-10-30" {
			t.Fatalf("got %+v", got)
		}
	})
	t.Run("no wall clock: resolution follows the supplied publication instant", func(t *testing.T) {
		far := time.Date(2030, 6, 15, 12, 0, 0, 0, time.UTC)
		clause := "The Miami Dolphins signed John Smith yesterday."
		first, _ := ResolveEventDate(far, nil, clause, "content", fullSpan(clause), "", "")
		again, _ := ResolveEventDate(far, nil, clause, "content", fullSpan(clause), "", "")
		if first.Date != "2030-06-14" {
			t.Fatalf("want 2030-06-14 (no wall clock), got %+v", first)
		}
		if !reflect.DeepEqual(first, again) {
			t.Fatalf("not deterministic: %+v vs %+v", first, again)
		}
	})
	t.Run("explicit date keeps the stated year regardless of publication", func(t *testing.T) {
		old := time.Date(1999, 6, 1, 12, 0, 0, 0, time.UTC)
		clause := "The Miami Dolphins signed John Smith on July 4, 2026."
		got, _ := ResolveEventDate(old, nil, clause, "content", fullSpan(clause), "", "")
		if got.Date != "2026-07-04" {
			t.Fatalf("got %+v", got)
		}
	})
}
