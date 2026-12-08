// Per-event date resolution (ticket #23).
//
// ResolveEventDate resolves the date of one clause segment against the
// supplied publication context: the article's published_at instant, the
// supplied IANA time zone and the consumer-supplied article event_date
// field. The function is pure and reads no clock: the wall clock is never
// consulted, so the same inputs always resolve to the same output.
//
// Supported closed set (anything else abstains, never guesses):
//
//   - explicit full dates: "2026-11-30", "November 30, 2026", "Nov 30 2026";
//   - explicit month-day without a year: "November 30" (the year is
//     inferred conservatively from the publication year);
//   - relative days: "yesterday", "today" (calendar-day arithmetic in the
//     supplied time zone);
//   - day names: "Monday" ... "Sunday" (week precision, most recent
//     occurrence);
//   - "last week" (week precision);
//   - "last season" (season precision; requires a documented season year).
//
// Time approximations ("around midnight", "noon", "late at night") attach
// only to an otherwise-resolved day or week anchor. Unsupported relative
// forms ("next week", "last month", "tomorrow", "years ago", ...) record a
// deterministic warning and abstain. The consumer-supplied event_date
// field always wins over an in-text date; a conflict records a warning and
// downgrades the uncertainty below verified.
package extraction

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

// Date-form identifiers used as the evidence rule of a resolved date.
const (
	formExplicitFull = "explicit_full_date"
	formExplicitISO  = "explicit_iso_date"
	formMonthDay     = "explicit_month_day"
	formYesterday    = "yesterday"
	formToday        = "today"
	formWeekDay      = "week_day"
	formLastWeek     = "last_week"
	formLastSeason   = "last_season"
)

// monthAlt is the closed month-name alternation (full or canonical
// abbreviation), matched case-insensitively.
const monthAlt = `(?i:jan(?:uary)?|feb(?:ruary)?|mar(?:ch)?|apr(?:il)?|may|jun(?:e)?|jul(?:y)?|aug(?:ust)?|sep(?:t)?(?:ember)?|oct(?:ober)?|nov(?:ember)?|dec(?:ember)?)`

var (
	// explicitFullDateRE: "November 30, 2026", "Nov 30th 2026", ...
	explicitFullDateRE = regexp.MustCompile(`\b(` + monthAlt + `)\.?[ \t]+([0-9]{1,2})(?:st|nd|rd|th)?[ \t]*,?[ \t]*((?:19|20)[0-9]{2})\b`)
	// explicitISODateRE: "2026-11-30".
	explicitISODateRE = regexp.MustCompile(`\b((?:19|20)[0-9]{2})-([0-9]{2})-([0-9]{2})\b`)
	// explicitMonthDayRE: "November 30" without a stated year (only used
	// when the full form does not match).
	explicitMonthDayRE = regexp.MustCompile(`\b(` + monthAlt + `)\.?[ \t]+([0-9]{1,2})(?:st|nd|rd|th)?\b`)
	yesterdayRE        = regexp.MustCompile(`(?i)\byesterday\b`)
	todayRE            = regexp.MustCompile(`(?i)\btoday\b`)
	weekDayRE          = regexp.MustCompile(`\b((?i:monday|tuesday|wednesday|thursday|friday|saturday|sunday))\b`)
	lastWeekRE         = regexp.MustCompile(`(?i)\blast week\b`)
	lastSeasonRE       = regexp.MustCompile(`(?i)\blast season\b`)
	// timeApproxRE marks "around midnight" style approximations. They attach
	// only to an otherwise-resolved anchor day; alone they resolve nothing.
	timeApproxRE = regexp.MustCompile(`(?i)\b(?:around midnight|midnight|around noon|at noon|noon|late at night)\b`)
	// unsupportedDateRE marks relative date references the supported closed
	// set deliberately excludes: they record a warning and abstain. "this
	// season" is a scope qualifier rather than a relative reference and
	// abstains silently.
	unsupportedDateRE = regexp.MustCompile(`(?i)\b(?:next|coming)\s+(?:week|month|year|season|summer|winter|spring|fall|autumn)\b|\bthis\s+(?:week|month|year)\b|\blast\s+(?:year|month)\b|\btomorrow\b|\b(?:days?|weeks?|months?|years?)\s+ago\b`)
)

// monthNumbers maps the closed month-name set to month numbers.
var monthNumbers = map[string]int{
	"jan": 1, "january": 1, "feb": 2, "february": 2, "mar": 3, "march": 3,
	"apr": 4, "april": 4, "may": 5, "jun": 6, "june": 6, "jul": 7, "july": 7,
	"aug": 8, "august": 8, "sep": 9, "sept": 9, "september": 9, "oct": 10,
	"october": 10, "nov": 11, "november": 11, "dec": 12, "december": 12,
}

// weekDayNumbers maps day names to time.Weekday values (Sunday = 0).
var weekDayNumbers = map[string]int{
	"sunday": 0, "monday": 1, "tuesday": 2, "wednesday": 3,
	"thursday": 4, "friday": 5, "saturday": 6,
}

// ResolveEventDate resolves one clause segment's event date. pub is the
// article's published_at instant, zone the supplied IANA time zone (nil
// means UTC), clause the segment text, field the article field name, spans
// the rule-match span within the clause (bounds check for the evidence),
// articleEventDate the consumer-supplied article event_date ("" when
// absent) and season the documented season year available to the clause
// (""). It returns the resolved EventDateInfo (the zero value when no date
// resolves) and deterministic warnings. It never reads the wall clock.
func ResolveEventDate(pub time.Time, zone *time.Location, clause, field string, spans [2]int, articleEventDate, season string) (domain.EventDateInfo, []string) {
	var warnings []string
	if zone == nil {
		zone = time.UTC
	}
	if spans[0] < 0 || spans[0] > len(clause) || spans[1] > len(clause) || spans[0] >= spans[1] {
		return domain.EventDateInfo{}, []string{fmt.Sprintf("invalid date evidence span %v in field %s; no date resolved", spans, field)}
	}
	local := pub.In(zone)
	zoneName := zoneNameOf(zone)

	var (
		info      domain.EventDateInfo
		resolved  bool
		anchorDay *time.Time // zone-local resolved (or anchored) day; nil for season scope
	)
	// evidence builds one date-source Evidence: byte offsets
	// (start-inclusive, end-exclusive) of the text within the clause
	// argument — the clause segment the date form matched in. The caller
	// adds the segment's clause-absolute base so the emitted span obeys the
	// same clause-scoped convention as rule-match and person spans
	// (ticket #24).
	evidence := func(s, e int, rule string) *domain.Evidence {
		if s < 0 || e > len(clause) || s >= e {
			return nil
		}
		return &domain.Evidence{Field: field, Text: clause[s:e], Rule: rule, Start: s, End: e}
	}
	// midnightOf renders the zone-local midnight of a calendar day.
	midnightOf := func(d time.Time) time.Time {
		return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, zone)
	}
	makeDay := func(d time.Time, unc domain.DateUncertainty, prov domain.DateProvenance, s, e int, rule string) domain.EventDateInfo {
		d = midnightOf(d)
		ad := d
		anchorDay = &ad
		return domain.EventDateInfo{Date: ad.Format("2006-01-02"), Time: &ad, Zone: zoneName, Precision: domain.DatePrecisionDay, Uncertainty: unc, Provenance: prov, Evidence: evidence(s, e, rule)}
	}
	makeWeek := func(d time.Time, s, e int, rule string) domain.EventDateInfo {
		d = midnightOf(d)
		ad := d
		anchorDay = &ad
		return domain.EventDateInfo{Date: isoWeekOf(ad), Zone: zoneName, Precision: domain.DatePrecisionWeek, Uncertainty: domain.DateUncertaintyMedium, Provenance: domain.DateProvenanceRelativeText, Evidence: evidence(s, e, rule)}
	}

	// Supported closed set, deterministic priority (full > ISO > month-day
	// > yesterday/today > day name > last week > last season).
	switch {
	case explicitFullDateRE.MatchString(clause):
		if idx := explicitFullDateRE.FindStringSubmatchIndex(clause); idx != nil {
			if d, ok := explicitDay(clause[idx[2]:idx[3]], clause[idx[4]:idx[5]], clause[idx[6]:idx[7]], zone); ok {
				info = makeDay(d, domain.DateUncertaintyLow, domain.DateProvenanceExplicitText, idx[0], idx[1], formExplicitFull)
				resolved = true
			} else {
				warnings = append(warnings, fmt.Sprintf("unresolvable explicit date %q (%s); no date resolved", clause[idx[0]:idx[1]], field))
			}
		}
	case explicitISODateRE.MatchString(clause):
		if idx := explicitISODateRE.FindStringSubmatchIndex(clause); idx != nil {
			if d, ok := explicitDayISO(clause[idx[2]:idx[3]], clause[idx[4]:idx[5]], clause[idx[6]:idx[7]], zone); ok {
				info = makeDay(d, domain.DateUncertaintyLow, domain.DateProvenanceExplicitText, idx[0], idx[1], formExplicitISO)
				resolved = true
			} else {
				warnings = append(warnings, fmt.Sprintf("unresolvable explicit date %q (%s); no date resolved", clause[idx[0]:idx[1]], field))
			}
		}
	case explicitMonthDayRE.MatchString(clause):
		if idx := explicitMonthDayRE.FindStringSubmatchIndex(clause); idx != nil {
			if d, unc := monthDayYearless(clause[idx[2]:idx[3]], clause[idx[4]:idx[5]], local, pub, zone); !d.IsZero() {
				info = makeDay(d, unc, domain.DateProvenanceExplicitText, idx[0], idx[1], formMonthDay)
				resolved = true
			}
		}
	case yesterdayRE.MatchString(clause):
		if idx := yesterdayRE.FindStringIndex(clause); idx != nil {
			info = makeDay(local.AddDate(0, 0, -1), domain.DateUncertaintyLow, domain.DateProvenanceRelativeText, idx[0], idx[1], formYesterday)
			resolved = true
		}
	case todayRE.MatchString(clause):
		if idx := todayRE.FindStringIndex(clause); idx != nil {
			info = makeDay(local, domain.DateUncertaintyLow, domain.DateProvenanceRelativeText, idx[0], idx[1], formToday)
			resolved = true
		}
	case weekDayRE.MatchString(clause):
		if idx := weekDayRE.FindStringSubmatchIndex(clause); idx != nil {
			target := weekDayNumbers[strings.ToLower(clause[idx[2]:idx[3]])]
			offset := int(local.Weekday()) - target
			if offset < 0 {
				offset += 7
			}
			info = makeWeek(local.AddDate(0, 0, -offset), idx[0], idx[1], formWeekDay)
			resolved = true
		}
	case lastWeekRE.MatchString(clause):
		if idx := lastWeekRE.FindStringIndex(clause); idx != nil {
			info = makeWeek(local.AddDate(0, 0, -7), idx[0], idx[1], formLastWeek)
			resolved = true
		}
	case lastSeasonRE.MatchString(clause):
		if idx := lastSeasonRE.FindStringIndex(clause); idx != nil {
			if season == "" {
				warnings = append(warnings, fmt.Sprintf("relative date %q (%s) has no documented season year; no date resolved", clause[idx[0]:idx[1]], field))
			} else {
				info = domain.EventDateInfo{Zone: zoneName, Precision: domain.DatePrecisionSeason, Uncertainty: domain.DateUncertaintyLow, Provenance: domain.DateProvenanceSeasonScope, Evidence: evidence(idx[0], idx[1], formLastSeason)}
				resolved = true
			}
		}
	}

	// Time approximations attach only to a resolved day or week anchor and
	// render a zone-local approximated instant on the anchor day.
	if anchorDay != nil {
		if a := timeApproxRE.FindStringIndex(clause); a != nil {
			t := approxTime(*anchorDay, clause[a[0]:a[1]])
			info.Time = &t
		}
	}

	// Consumer-supplied event_date: authoritative. It confirms a matching
	// in-text day (verified), wins over a conflicting in-text date (field
	// wins, warning, uncertainty downgraded below verified), or stands on
	// its own (verified day).
	if articleEventDate != "" {
		fd, err := time.Parse("2006-01-02", articleEventDate)
		if err != nil {
			return domain.EventDateInfo{}, []string{fmt.Sprintf("article event_date %q (%s) is not a real YYYY-MM-DD date; no date resolved", articleEventDate, field)}
		}
		d := midnightOf(fd)
		ad := d
		if resolved && info.Precision == domain.DatePrecisionDay && info.Date == articleEventDate {
			info.Provenance = domain.DateProvenanceArticleEventDate
			info.Uncertainty = domain.DateUncertaintyVerified
		} else if resolved {
			conflict := "date"
			if info.Evidence != nil {
				conflict = info.Evidence.Text
			}
			warnings = append(warnings, fmt.Sprintf("conflicting dates in %s: in-text %q vs article event_date %q; article event_date wins", field, conflict, articleEventDate))
			info = domain.EventDateInfo{Date: articleEventDate, Time: &ad, Zone: zoneName, Precision: domain.DatePrecisionDay, Uncertainty: domain.DateUncertaintyMedium, Provenance: domain.DateProvenanceArticleEventDate, Evidence: info.Evidence}
		} else {
			info = domain.EventDateInfo{Date: articleEventDate, Time: &ad, Zone: zoneName, Precision: domain.DatePrecisionDay, Uncertainty: domain.DateUncertaintyVerified, Provenance: domain.DateProvenanceArticleEventDate}
		}
	}

	// Unsupported relative forms record a warning (and abstain when nothing
	// else resolved). Never guess.
	if u := unsupportedDateRE.FindString(clause); u != "" {
		if info.Provenance == domain.DateProvenanceNone {
			warnings = append(warnings, fmt.Sprintf("unsupported relative date %q (%s); no date resolved", u, field))
		} else {
			warnings = append(warnings, fmt.Sprintf("unsupported relative date %q (%s); date resolved with provenance %s", u, field, string(info.Provenance)))
		}
	}

	return info, warnings
}

// explicitDay builds a zone-local date from month-name/day/year text and
// reports whether it is a real calendar day (e.g. "February 30" is not).
func explicitDay(month, day, year string, zone *time.Location) (time.Time, bool) {
	m := monthNumbers[strings.ToLower(month)]
	dn, err1 := strconv.Atoi(day)
	yn, err2 := strconv.Atoi(year)
	if m == 0 || err1 != nil || err2 != nil || dn < 1 || dn > 31 {
		return time.Time{}, false
	}
	d := time.Date(yn, time.Month(m), dn, 0, 0, 0, 0, zone)
	return d, int(d.Month()) == m && d.Day() == dn
}

// explicitDayISO builds a zone-local date from ISO year/month/day text and
// reports whether it is a real calendar day.
func explicitDayISO(year, month, day string, zone *time.Location) (time.Time, bool) {
	yn, err1 := strconv.Atoi(year)
	mn, err2 := strconv.Atoi(month)
	dn, err3 := strconv.Atoi(day)
	if err1 != nil || err2 != nil || err3 != nil {
		return time.Time{}, false
	}
	d := time.Date(yn, time.Month(mn), dn, 0, 0, 0, 0, zone)
	return d, int(d.Month()) == mn && d.Day() == dn
}

// monthDayYearless infers the year of an explicit month-day without a
// stated year conservatively: the publication year, shifted back one year
// only when the implied day is more than 7*24h after publication; never
// forward. A resolved day more than 30*24h before publication is downgraded
// to Approx (a historical reference, never a different event).
func monthDayYearless(month, day string, local, pub time.Time, zone *time.Location) (time.Time, domain.DateUncertainty) {
	m := monthNumbers[strings.ToLower(month)]
	dn, _ := strconv.Atoi(day) // regex-bounded to 1-2 digits
	if m == 0 || dn < 1 || dn > 31 {
		return time.Time{}, domain.DateUncertaintyApprox
	}
	d := time.Date(local.Year(), time.Month(m), dn, 0, 0, 0, 0, zone)
	if d.After(pub) && d.Sub(pub) > 7*24*time.Hour {
		d = d.AddDate(-1, 0, 0)
	}
	if pub.Sub(d) > 30*24*time.Hour {
		return d, domain.DateUncertaintyApprox
	}
	return d, domain.DateUncertaintyMedium
}

// approxTime renders an "around midnight" / "noon" / "late at night"
// approximation as a zone-local instant on the resolved anchor day.
func approxTime(anchor time.Time, phrase string) time.Time {
	hour := 0
	switch {
	case strings.Contains(phrase, "noon"):
		hour = 12
	case strings.Contains(phrase, "late at night"):
		hour = 23
	}
	return time.Date(anchor.Year(), anchor.Month(), anchor.Day(), hour, 0, 0, 0, anchor.Location())
}

// isoWeekOf renders the ISO 8601 week of a day (e.g. "2026-W48").
func isoWeekOf(d time.Time) string {
	y, w := d.ISOWeek()
	return fmt.Sprintf("%d-W%02d", y, w)
}

// zoneNameOf renders the IANA name of a loaded zone; UTC and the empty zone
// render as "" (the empty Date.Zone means UTC).
func zoneNameOf(z *time.Location) string {
	if z == nil || z == time.UTC {
		return ""
	}
	switch z.String() {
	case "UTC", "Local":
		return ""
	}
	return z.String()
}

// zoneForArticle loads the article's supplied IANA time zone; an empty or
// unresolvable name falls back to UTC. ValidateArticle rejects
// unresolvable non-empty names, so the fallback is defense in depth.
func zoneForArticle(a domain.Article) *time.Location {
	z, err := time.LoadLocation(a.Timezone)
	if err != nil || z == nil {
		return time.UTC
	}
	return z
}
