package domain

import "time"

// ticket #23: per-event date model with provenance, precision and
// uncertainty.
//
// An event date resolves only against the supplied publication context:
// the article's published_at instant and, when the consumer supplies one,
// the IANA time zone (Article.Timezone). The core never reads the wall
// clock, and a date the supplied context cannot support is never
// fabricated: extraction abstains from the date (and records a warning)
// instead of guessing.
//
// The zero EventDateInfo value means "no resolved date". Extraction stores
// a nil Event.Date pointer in that case, so serialized output omits the
// field and the golden JSON of existing fixtures stays unchanged.

// EventDateInfo carries the resolved per-event date with its provenance,
// precision, uncertainty, zone and retrospective flag. Event.EventDate is
// the day-level projection of this struct: it is non-empty exactly when
// Precision is DatePrecisionDay.
type EventDateInfo struct {
	// Date is "YYYY-MM-DD" when Precision is DatePrecisionDay, the ISO 8601
	// week of the anchor day ("2026-W48") when Precision is
	// DatePrecisionWeek, and empty otherwise: month and season scopes
	// never fabricate a day.
	Date string `json:"date,omitempty"`
	// Time is the resolved or approximated instant of the event in Zone,
	// nil when no instant can be determined. A non-nil Time on a week
	// anchor is an approximation ("Monday around midnight").
	Time *time.Time `json:"time,omitempty"`
	// Zone is the IANA time zone name used for the relative-day arithmetic
	// (the article's supplied timezone); empty means UTC.
	Zone        string          `json:"zone,omitempty"`
	Precision   DatePrecision   `json:"precision,omitempty"`
	Uncertainty DateUncertainty `json:"uncertainty,omitempty"`
	Provenance  DateProvenance  `json:"provenance,omitempty"`
	// Retrospective marks dates attached to clauses that look back at
	// earlier events ("last season", "previously", "years ago", ...).
	// Retrospective dates are never treated as the date of a completed
	// event: they are excluded from strict fingerprints and from
	// automatic matching, while still carrying their resolved scope.
	Retrospective bool `json:"retrospective,omitempty"`
	// Evidence is the clause span the date was read from (nil when the
	// date comes from the consumer-supplied article event_date field).
	Evidence *Evidence `json:"evidence,omitempty"`
}

// DateProvenance states where a resolved date came from.
type DateProvenance string

const (
	// DateProvenanceArticleEventDate: the consumer-supplied article
	// event_date field. The consumer verified it; the core treats it as
	// authoritative (it wins over conflicting in-text dates).
	DateProvenanceArticleEventDate DateProvenance = "article_event_date"
	// DateProvenanceExplicitText: an explicit calendar date in the clause
	// text (ISO or long month-day-year form, with or without a year).
	DateProvenanceExplicitText DateProvenance = "explicit_text"
	// DateProvenanceRelativeText: a supported relative date form in the
	// clause text ("yesterday", "today", a day name, "last week").
	DateProvenanceRelativeText DateProvenance = "relative_text"
	// DateProvenanceSeasonScope: a recurring season scope ("last season")
	// resolved against a documented season year.
	DateProvenanceSeasonScope DateProvenance = "season_scope"
	// DateProvenanceNone is the zero value: no date was resolved.
	DateProvenanceNone DateProvenance = ""
)

// DatePrecision is the grain of a resolved date.
type DatePrecision string

const (
	DatePrecisionDay    DatePrecision = "day"
	DatePrecisionWeek   DatePrecision = "week"
	DatePrecisionMonth  DatePrecision = "month"
	DatePrecisionSeason DatePrecision = "season"
	// DatePrecisionNone is the zero value: no date was resolved.
	DatePrecisionNone DatePrecision = ""
)

// DateUncertainty grades the confidence in a resolved date.
type DateUncertainty string

const (
	// DateUncertaintyVerified: consumer-verified (the article event_date
	// field alone, or an in-text day that confirms it).
	DateUncertaintyVerified DateUncertainty = "verified"
	// DateUncertaintyLow: an explicit full day in the text, or exact day
	// arithmetic in the supplied timezone ("yesterday", "today", "last
	// season").
	DateUncertaintyLow DateUncertainty = "low"
	// DateUncertaintyMedium: a week anchor (day name, "last week") or an
	// inferred year (explicit month-day without a stated year).
	DateUncertaintyMedium DateUncertainty = "medium"
	// DateUncertaintyHigh: coarse scopes beyond the resolver's supported
	// closed set (reserved; the resolver does not emit it today).
	DateUncertaintyHigh DateUncertainty = "high"
	// DateUncertaintyApprox: an approximated or conservative-fallback date
	// (a resolved day more than 30*24h before publication).
	DateUncertaintyApprox DateUncertainty = "approx"
)
