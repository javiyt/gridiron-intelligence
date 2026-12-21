// Package extraction implements deterministic rule-based event extraction
// over clause text (ARCHITECTURE.md, decisions A3/A4 and boundary B3):
// person-mention discovery, team resolution against the rulebook indexes,
// linguistic status classification and event deduplication/ordering.
package extraction

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"

	"github.com/javiyt/gridiron-intelligence/internal/diagnostics"
	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/normalization"
	"github.com/javiyt/gridiron-intelligence/internal/rules"
	"github.com/javiyt/gridiron-intelligence/internal/validation"
)

var (
	separators = regexp.MustCompile(`\s*,\s*(?:(?i:and)\s+)?|\s+(?i:and)\s+`)
	wordRE     = regexp.MustCompile(`\S+`)
	// Status markers (ticket #22): clause-scoped linguistic classification.
	// Each marker set is checked only inside the clause segment the action
	// matched in, so a marker in one clause never leaks status into another.
	// negatorRE counts explicit negations: "not", "never", "false" and any
	// n't contraction (won't, didn't, hasn't, can't, ...). The contraction
	// branch is anchored at the word start because the boundary before "n"
	// inside "won't" is not a rune boundary.
	negatorRE = regexp.MustCompile(`(?i)\b(not|never|false)\b|\b\w*'t\b`)
	// denyRE marks a subject denying a reported claim: "the team denies
	// reports it signed X". A denial is not a negation of the action's own
	// wording; it is classified as Denied (ticket #22).
	denyRE = regexp.MustCompile(`(?i)\b(deny|denies|denied|denying)\b`)
	// canceledRE marks a claimed transaction that is canceled or voided.
	canceledRE = regexp.MustCompile(`(?i)\b(cancel(?:s|ed|ing|ling)|void(?:s|ed|ing)?)\b`)
	// correctedRE marks an earlier report that is corrected or retracted.
	correctedRE = regexp.MustCompile(`(?i)\b(correct(?:s|ed|ing)|correction|retract(?:s|ed|ing)|retraction)\b`)
	// rumorRE marks attributed reporting without verification: an attributed
	// rumor is never a completed event.
	rumorRE = regexp.MustCompile(`(?i)\b(rumou?rs?|rumou?red|reportedly|allegedly|considering|interest(?:ed)?)\b|\bsources?\s+(?:say|says|report|reports|claim|claims)\b`)
	// planRE marks conditionals and future intent: may/might/could moved here
	// from rumor detection (ticket #22) — a conditional is a plan, and a
	// clause with both attribution ("reportedly may") and conditionality is
	// rumored because the attribution marker outranks it.
	//
	// planMonthRE removes the month-name readings of "may" before planRE
	// grades the clause (ticket #109): "may" followed by a day or year number
	// ("May 5", "May 5, 2026", "May 2026") or preceded by a date preposition
	// ("in May", "on May") is a date, not a modal verb, and a past result
	// dated in May must grade asserted, never planned. RE2 has no lookahead,
	// so the month readings are stripped before the grade instead of being
	// excluded inside the pattern; the modal readings ("may sign", "might
	// waive", "could be traded") survive the strip untouched.
	planRE      = regexp.MustCompile(`(?i)\b(will|plans? to|expected to|set to|intends? to|may|might|could|hopes? to|aims? to)\b`)
	planMonthRE = regexp.MustCompile(`(?i)\bmay\b[ \t]+\d{1,4}|\b(?:in|on|at|by|since|until|till|during|through|after|before)[ \t]+may\b`)
	historyRE   = regexp.MustCompile(`(?i)\b(last (?:year|season|week)|previously|years? ago|in (?:19|20)\d{2})\b`)
	// Mention-role markers (ticket #16): a person span is an attributed
	// source, a quoted speaker or a byline author when one of these static
	// patterns sits directly against the span in its clause.
	bylineRE = regexp.MustCompile(`(?i)^\s*(?:[-•]\s*)?by\s*$`)
	// attributionRE requires a word boundary before the marker (ticket
	// #108): without \b it matched "per" inside "long snapper", dropping
	// the person after the role as an attributed source.
	attributionRE     = regexp.MustCompile(`(?i)(?:,?\s*)?\b(?:according to|per|via)\s*$`)
	journalistTitleRE = regexp.MustCompile(`(?i)\b(?:reporter|journalist|columnist|correspondent)\s*$`)
	speechTailRE      = regexp.MustCompile(`(?i)^\s*(?:said|says|stated|noted|told|added|claimed|explained|emphasized)\b`)
	reportTailRE      = regexp.MustCompile(`(?i)^\s*(?:reports?|reportedly)\b`)
	// passiveAfterRE marks the transaction verbs of the rule catalogue as
	// passive when they follow a person-first span, with or without a
	// past-tense auxiliary: "X was waived" and headline-passive "X waived"
	// both make X an affected participant, not an actor.
	passiveAfterRE = regexp.MustCompile(`(?i)^\s*(?:(?:was|is|are|were|has|have|had|been)\s+)?(?:placed|put|moved|sent|waived|signed|released|fired|hired|dismissed|claimed|elevated|traded|suspended|drafted|selected|ruled|named|activated|added|parted|interviewed|promoted|extended|restructured|acquired|offered)\b`)
	// coordBoundaryRE marks one coordinated action boundary (ticket #18):
	// a conjunction ("and", "then" or a bare comma), an optional run of
	// lowercase auxiliaries and a lowercase transaction verb. The verb group
	// is the explicit verb list so a conjunction token can never be captured
	// as the verb; the Go-side check additionally requires the verb to be
	// lowercase in the source so a proper-name token never triggers a split.
	coordBoundaryRE = regexp.MustCompile(`(?:,|(?i:\band\b)|(?i:\bthen\b))(?:[ \t]+(?i:` + auxAlt + `)\b){0,3}[ \t]+((?:` + verbAlt + `))\b`)
	actionVerbRE    = regexp.MustCompile(`(?i)\b(?:` + verbAlt + `)\b`)
	// adversativeRE marks adversative conjunction boundaries (ticket #22):
	// "but" and "however" separate clause segments when an action verb
	// already occurred earlier in the clause, so a denial, cancellation or
	// correction after the conjunction keeps its own status and does not
	// leak into the preceding action.
	adversativeRE = regexp.MustCompile(`\b(but|however)\b`)
)

const verbAlt = "signed|signs?|waived|waives?|waive|released|releases?|release|claimed|claims?|claim|placed|places?|place|puts?|put|moves?|moved|move|sends?|sent|send|elevated|elevates?|elevate|activated|activates?|activate|traded|trades?|trade|fired|fires?|fire|hired|hires?|hire|suspended|suspends?|suspend|drafted|drafts?|draft|selected|selects?|select|added|adds?|add|parted|retired|ruled|extended|extends|restructured|restructures|promoted|promotes|interviewed|interviews|interview|acquired|acquires|committed|commits|commit|decommitted|decommits|decommit|offered|offers|offer|withdrew|withdraws|withdraw"

// verbAlt is the transaction-verb alternation shared by coordBoundaryRE and
// actionVerbRE (tickets #18/#19: roster and injury verbs plus the
// coaching, contract and trade-movement verbs; ticket #20: the NCAA
// recruiting and transfer-portal verbs).

// auxAlt is the auxiliary/qualifier alternation a coordination boundary may
// carry between the conjunction and the verb (ticket #18).
const auxAlt = "was|is|are|were|has|have|had|been|will|would|may|might|could|should|also|just|recently|formally|officially|plans?|planning|expected|reportedly"

// ordRound maps draft round ordinal words to their numeric round (ticket
// #21): draft identity fields are stored normalized so "second round" and
// "round 2" key identically.
var ordRound = map[string]int{
	"first": 1, "second": 2, "third": 3, "fourth": 4, "fifth": 5, "sixth": 6, "seventh": 7, "eighth": 8,
}

// stripLeadArticle drops a leading a/an/the from one captured identifier
// (ticket #21): "The no-huddle rule" captures its determiner but the rule
// identifier is the phrase without it. Deterministic.
func stripLeadArticle(s string) string {
	w := strings.Fields(s)
	if len(w) > 1 {
		switch strings.ToLower(w[0]) {
		case "the", "a", "an":
			w = w[1:]
		}
	}
	return strings.Join(w, " ")
}

// actionVerbs is the lowercase transaction-verb set a coordination boundary
// must name (ticket #18): it must match actionVerbRE exactly, so the split
// can never fire on a name token.
var actionVerbs = map[string]bool{
	"signed": true, "signs": true, "sign": true,
	"waived": true, "waives": true, "waive": true,
	"released": true, "releases": true, "release": true,
	"claimed": true, "claims": true, "claim": true,
	"placed": true, "places": true, "place": true,
	"puts": true, "put": true,
	"moves": true, "moved": true, "move": true,
	"sends": true, "sent": true, "send": true,
	"elevated": true, "elevates": true, "elevate": true,
	"activated": true, "activates": true, "activate": true,
	"traded": true, "trades": true, "trade": true,
	"fired": true, "fires": true, "fire": true,
	"hired": true, "hires": true, "hire": true,
	"suspended": true, "suspends": true, "suspend": true,
	"drafted": true, "drafts": true, "draft": true,
	"selected": true, "selects": true, "select": true,
	"added": true, "adds": true, "add": true,
	"parted": true, "retired": true, "ruled": true,
	"extended": true, "extends": true,
	"restructured": true, "restructures": true,
	"promoted": true, "promotes": true,
	"interviewed": true, "interviews": true, "interview": true,
	"acquired": true, "acquires": true,
	"committed": true, "commits": true, "commit": true,
	"decommitted": true, "decommits": true, "decommit": true,
	"offered": true, "offers": true, "offer": true,
	"withdrew": true, "withdraws": true, "withdraw": true,
}

// specificOverGeneric maps one specific atomic action to the generic
// actions the same text can also trigger for the same participant
// (ticket #18): "signed John Smith to the practice squad" matches both the
// plain signed rule and the placed_on_practice_squad rule. When a specific
// event exists, the generic event with the same person and team is a
// byproduct of the same text and is dropped so each action yields exactly
// one atomic event.
var specificOverGeneric = map[string][]string{
	"placed_on_practice_squad": {"signed"},
	// "signed John Smith to a four-year extension": the plain signed
	// byproduct is dropped so the action yields one atomic event
	// (ticket #19).
	"contract_extension": {"signed"},
	// "added X to the suspended/negotiation list" (ticket #103): the plain
	// signed byproduct of the same "added" wording is dropped so the atomic
	// discipline/list action is the only event.
	"suspended_list_added":   {"signed"},
	"negotiation_list_added": {"signed"},
	// "Michigan added safety X through the transfer portal" (ticket #103):
	// the portal acquisition is the atomic action; the plain signed
	// byproduct of the same "added" wording is dropped.
	"transfer_portal_entered": {"signed"},
}

// segment is one coordinated clause fragment: the trimmed text plus its
// clause-absolute base offset (ticket #24): the fragment's text begins at
// base within the clause it was split from, so fragment-relative span
// offsets plus base are offsets into the clause text.
type segment struct {
	text string
	base int
}

// splitCoordinated splits one clause at coordinated action boundaries
// (ticket #18) and adversative conjunctions (ticket #22): "The Dolphins
// signed John Smith and waived Jane Doe" becomes two segments, and "the
// team denied reports it signed X, but confirmed the signing of Y" becomes
// two as well, so every action keeps its own status, history and team
// context. A coordinated boundary only counts when an action verb already
// occurs earlier in the clause and a transaction verb directly follows the
// conjunction; an adversative boundary counts when an action verb already
// occurs earlier. Segments are trimmed and empty fragments dropped; each
// segment carries its clause-absolute base offset (ticket #24) so evidence
// and person spans stay offsets into the clause text. Deterministic; the
// clause comes back as a single segment with base 0 when no boundary
// qualifies.
func splitCoordinated(cl string) []segment {
	bounds := []int{}
	for _, m := range coordBoundaryRE.FindAllStringSubmatchIndex(cl, -1) {
		verb := cl[m[2]:m[3]]
		if !actionVerbs[verb] || !actionVerbRE.MatchString(cl[:m[0]]) {
			continue
		}
		bounds = append(bounds, m[0])
	}
	for _, m := range adversativeRE.FindAllStringIndex(cl, -1) {
		if actionVerbRE.MatchString(cl[:m[0]]) {
			bounds = append(bounds, m[0])
		}
	}
	if len(bounds) == 0 {
		return []segment{{cl, 0}}
	}
	sort.Ints(bounds)
	var parts []segment
	start := 0
	for _, b := range bounds {
		parts = append(parts, segment{cl[start:b], start})
		start = b
	}
	parts = append(parts, segment{cl[start:], start})
	out := parts[:0]
	for _, p := range parts {
		if t := strings.TrimSpace(p.text); t != "" {
			// Track the leading-trim delta so the trimmed fragment's base
			// stays clause-absolute (the trailing trim does not shift it).
			lead := len(p.text) - len(strings.TrimLeftFunc(p.text, unicode.IsSpace))
			out = append(out, segment{t, p.base + lead})
		}
	}
	return out
}

// suppressGenericEvents drops the generic byproduct events named by
// specificOverGeneric when the specific action exists for the same person
// and team (ticket #18). Deterministic: the output is the same subset in
// the same order.
func suppressGenericEvents(events []domain.Event) []domain.Event {
	specific := map[string]bool{} // person key + team
	for _, ev := range events {
		if ev.Person == nil || ev.Person.Key == "" {
			continue
		}
		for s := range specificOverGeneric {
			if ev.Action == s {
				specific[ev.Person.Key+"|"+ev.Team] = true
			}
		}
	}
	if len(specific) == 0 {
		return events
	}
	out := make([]domain.Event, 0, len(events))
	for _, ev := range events {
		if ev.Person != nil && ev.Person.Key != "" && specific[ev.Person.Key+"|"+ev.Team] {
			drop := false
			for _, list := range specificOverGeneric {
				for _, g := range list {
					if ev.Action == g {
						drop = true
					}
				}
			}
			if drop {
				continue
			}
		}
		out = append(out, ev)
	}
	return out
}

// suppressOriginlessByproducts drops an origin-less event when an event of
// the same action, person and team exists with a resolved origin (ticket
// #20): "Michigan QB John Smith committed to Ohio State" matches both the
// plain committed pattern and the origin-carrying pattern; the origin-less
// event is a byproduct of the same sentence and is dropped so each action
// yields exactly one atomic event with origin and destination preserved.
// Deterministic: the output is the same subset in the same order.
func suppressOriginlessByproducts(events []domain.Event) []domain.Event {
	specific := map[string]bool{} // action + person key + team
	for _, ev := range events {
		if ev.Person == nil || ev.Person.Key == "" || ev.Origin == "" {
			continue
		}
		specific[ev.Action+"|"+ev.Person.Key+"|"+ev.Team] = true
	}
	if len(specific) == 0 {
		return events
	}
	out := make([]domain.Event, 0, len(events))
	for _, ev := range events {
		if ev.Person != nil && ev.Person.Key != "" && ev.Origin == "" &&
			specific[ev.Action+"|"+ev.Person.Key+"|"+ev.Team] {
			continue
		}
		out = append(out, ev)
	}
	return out
}

// suppressIdentityByproducts drops the bare event when the same action,
// person, teams, date and status also matched with more family identity
// fields (ticket #21): "The Dolphins suspended John Smith for four games
// under the personal conduct policy" matches both the sanctioned and the
// bare suspended pattern; the sanctioned event wins so each action yields
// one atomic event. An event is dropped only when a sibling subsumes it:
// every identity field of the dropped event is equal or empty and the
// sibling has at least one additional field. Deterministic: the output is
// the same subset in the same order.
func identityAttrs(v domain.Event) []string {
	var r, p string
	if v.DraftRound != 0 {
		r = strconv.Itoa(v.DraftRound)
	}
	if v.DraftPick != 0 {
		p = strconv.Itoa(v.DraftPick)
	}
	return []string{v.Season, v.GameID, v.DraftYear, r, p, v.Award, v.Sanction, v.RuleID}
}

func suppressIdentityByproducts(events []domain.Event) []domain.Event {
	groups := map[string][]int{}
	for i, ev := range events {
		pk := ""
		if ev.Person != nil {
			pk = ev.Person.Key
		}
		k := strings.Join([]string{ev.Action, ev.Team, ev.Origin, ev.Opponent, pk, ev.EventDate, string(ev.Status)}, "|")
		groups[k] = append(groups[k], i)
	}
	drop := map[int]bool{}
	for _, idxs := range groups {
		for _, a := range idxs {
			fa := identityAttrs(events[a])
			for _, b := range idxs {
				if b == a {
					continue
				}
				fb := identityAttrs(events[b])
				subsumed, more := true, false
				for i := range fa {
					if fa[i] != "" && fa[i] != fb[i] {
						subsumed = false
						break
					}
					if fa[i] == "" && fb[i] != "" {
						more = true
					}
				}
				if subsumed && more {
					drop[a] = true
					break
				}
			}
		}
	}
	if len(drop) == 0 {
		return events
	}
	out := events[:0]
	for i, ev := range events {
		if !drop[i] {
			out = append(out, ev)
		}
	}
	return out
}

// isRuleIdentifier reports whether one captured rule identifier names an
// actual rule (ticket #21): a "Rule N.N" number or a multi-word named
// rule ("no-huddle rule"). The bare word "rule" is a generic noun, not an
// identifier — an event with it must abstain.
func isRuleIdentifier(s string) bool {
	if s == "" {
		return false
	}
	if strings.HasPrefix(s, "Rule ") || s == "Rule" {
		return s != "Rule" && strings.Contains(s, " ")
	}
	return strings.Count(s, " ") >= 1
}

// descriptorWords are title-case lead-in adjectives that are not person-name
// tokens (ticket #14): "Rookie John Smith" yields John Smith with raised
// uncertainty rather than a "Rookie John" capture.
var descriptorWords = map[string]bool{
	"new": true, "veteran": true, "rookie": true, "former": true, "current": true,
	"young": true, "star": true, "assistant": true, "future": true, "undrafted": true,
}

// locationPhrases are capitalized two-word place names that read like name
// tokens (ticket #14 hard negatives): a person candidate that normalizes to
// one of these is a location, not a person. The set is a static deny list of
// US cities, states and regions; it is deliberately small and explicit.
var locationPhrases = map[string]bool{
	"new orleans": true, "new england": true, "green bay": true, "st louis": true,
	"los angeles": true, "san diego": true, "miami beach": true, "new york": true,
	"new jersey": true, "new mexico": true, "new hampshire": true, "north carolina": true,
	"south carolina": true, "north dakota": true, "south dakota": true, "west virginia": true,
}

// nonNameWords are capitalized title-case nouns that are not person-name
// tokens even when attached to descriptors (ticket #14): "New Offensive
// Line" is a position phrase, not a name. The set is a static, explicit
// deny list; every word here fails validation wherever it occurs in a
// candidate.
var nonNameWords = map[string]bool{
	"line": true, "leader": true, "star": true, "option": true, "choice": true,
	"addition": true, "acquisition": true, "candidate": true, "target": true, "factor": true,
	"second": true, "third": true, "fourth": true, "fifth": true,
	"per": true, "via": true,
	// League acronyms are never a person: "Kings add former NFL starter
	// X" must not yield a one-word "NFL" capture through the shortRef
	// alternative (ticket #103).
	"nfl": true, "ncaa": true, "cfl": true, "ufl": true, "xfl": true,
}

// journalistTitles are title-case lead-in words identifying the speaker or
// source of the report rather than a person name (ticket #16): a candidate
// whose first token is one of these is an attributed source, not a player.
var journalistTitles = map[string]bool{
	"reporter": true, "journalist": true, "columnist": true, "correspondent": true,
	"writer": true, "author": true,
}

// nonParticipantRole classifies one person candidate in its clause against
// the static attribution markers of ticket #16. It returns the mention role
// (source, speaker or author) when the span sits in a journalist position,
// and the empty role when it is a plain name. The checks are word-boundary
// regexes anchored to the span edges; no other clause context is consulted,
// so the classification is deterministic for fixed input.
func nonParticipantRole(cl string, absStart, absEnd int, nameWords []string) domain.MentionRole {
	if len(nameWords) > 0 && journalistTitles[normToken(nameWords[0])] {
		return domain.MentionRoleSource // "Reporter Adam Schefter ..."
	}
	if bylineRE.MatchString(cl[:absStart]) {
		return domain.MentionRoleAuthor // "By John Smith" byline
	}
	if attributionRE.MatchString(cl[:absStart]) || journalistTitleRE.MatchString(cl[:absStart]) {
		return domain.MentionRoleSource // "according to X", "per X", "..., Reporter X"
	}
	if speechTailRE.MatchString(cl[absEnd:]) {
		return domain.MentionRoleSpeaker // "John Smith said ..."
	}
	if reportTailRE.MatchString(cl[absEnd:]) {
		return domain.MentionRoleSource // "Adam Schefter reports ..."
	}
	return ""
}

// normToken lowercases a name token and drops dots so initials and
// suffixes ("J.J.", "Jr.") key without punctuation.
func normToken(s string) string {
	return strings.ToLower(strings.Trim(s, "."))
}

// containsRolePhrase reports whether any contiguous run of two-or-more-letter
// tokens in toks matches a configured role form (ticket #14): a capture like
// "Veteran Outside Linebacker" is role boilerplate, not a name. Single-letter
// tokens are skipped so person initials ("C.", "K.") are never read as the
// center/kicker roles.
func containsRolePhrase(roleSet map[string]bool, toks []string) bool {
	for i := 0; i < len(toks); i++ {
		for j := i + 1; j <= len(toks); j++ {
			all := true
			for _, tk := range toks[i:j] {
				if len(tk) < 2 {
					all = false
					break
				}
			}
			if all && roleSet[strings.Join(toks[i:j], " ")] {
				return true
			}
		}
	}
	return false
}

// statusOf classifies the linguistic status of one clause segment
// (ticket #22). Classification is clause-scoped: markers outside the
// segment cannot affect it. Deterministic priority:
//  1. Denial and explicit negation combine by parity: an odd total with no
//     explicit negator is Denied ("the team denied reports it signed X");
//     an odd total otherwise is Negated ("X was not waived"); an even
//     total cancels (double negative: "the team did not deny reports it
//     signed X" is neither denied nor negated).
//  2. A corrected marker is Corrected ("the earlier report was
//     corrected"); a canceled marker is Canceled ("the signing was
//     canceled"). Negation outranks both ("was not canceled" is Negated).
//  3. Attributed-report markers are Rumored: a media assertion or an
//     attributed rumor is not independent verification and not a completed
//     event.
//  4. Conditional/future markers are Planned.
//  5. Otherwise Asserted: the text reports the action as having occurred;
//     this is a property of the reporting language, not verification.
func statusOf(s string) domain.Status {
	neg := len(negatorRE.FindAllString(s, -1))
	deny := len(denyRE.FindAllString(s, -1))
	if neg+deny > 0 && (neg+deny)%2 == 1 {
		if deny > 0 && neg == 0 {
			return domain.Denied
		}
		return domain.Negated
	}
	if correctedRE.MatchString(s) {
		return domain.Corrected
	}
	if canceledRE.MatchString(s) {
		return domain.Canceled
	}
	if rumorRE.MatchString(s) {
		return domain.Rumored
	}
	if planRE.MatchString(planMonthRE.ReplaceAllString(s, " ")) {
		return domain.Planned
	}
	return domain.Asserted
}

// people discovers person mentions inside a rule's {{person}} span
// (cl[ps:pe]): name lists split on commas/and, a leading team name
// stripped, a configured role prefix captured, a trailing role stripped,
// and title-case descriptors removed. Each mention keeps its original
// display text and byte span (Start/End are byte offsets into cl, so
// cl[Start:End] == Name) alongside the normalized key and an uncertainty
// grade. No roster lookup.
//
// Candidate detection is deliberately separated from validation (ticket
// #14): a captured span is only a *candidate* until it survives validatePerson
// (enough name tokens, not a team alias, not a location phrase, no role
// boilerplate).
func people(book *rules.Rulebook, cl string, ps, pe int) []domain.Person {
	if ps < 0 || pe < ps {
		return nil
	}
	cap := cl[ps:pe]
	// Partition the capture on comma/and separators while tracking byte
	// offsets, so each name keeps its span.
	var parts [][2]int
	last := 0
	for _, m := range separators.FindAllStringIndex(cap, -1) {
		if m[0] > last {
			parts = append(parts, [2]int{last, m[0]})
		}
		last = m[1]
	}
	if last < len(cap) {
		parts = append(parts, [2]int{last, len(cap)})
	}
	var out []domain.Person
	for _, part := range parts {
		s, e := part[0], part[1]
		p := cap[s:e]
		// Remove a leading explicit team name (e.g. Dolphins QB John Smith).
		words := strings.Fields(p)
		if ws := wordRE.FindAllStringIndex(p, -1); len(ws) == len(words) {
			for j := len(words) - 2; j > 0; j-- {
				if _, ok := book.Aliases[normalization.Norm(strings.Join(words[:j], " "))]; ok {
					s += ws[j][0]
					p = p[ws[j][0]:]
					break
				}
			}
		}
		role := ""
		if loc := book.RoleRE.FindStringIndex(p); loc != nil {
			role = strings.TrimSpace(p[:loc[1]])
			s += loc[1]
			p = p[loc[1]:]
		}
		// Normalize the captured role: drop dots and collapse whitespace so
		// "HC.", "S. T. C." and "Special  Teams Coordinator" key identically.
		if role != "" {
			ws := strings.Fields(role)
			for i := range ws {
				ws[i] = strings.Trim(ws[i], ".")
			}
			role = strings.Join(ws, " ")
		}
		// Strip a trailing role from the name ("John Smith QB" -> "John Smith").
		for loc := book.RoleTailRE.FindStringIndex(p); loc != nil; {
			e = s + loc[0]
			p = p[:loc[0]]
			loc = book.RoleTailRE.FindStringIndex(p)
		}
		// Trim surrounding whitespace. Dots stay: they can belong to name
		// tokens ("Jr.", "St.", "J.J."), and no other punctuation is
		// reachable inside a person span (grammar: letters, apostrophes,
		// hyphens, dots, whitespace, comma/and separators).
		s += len(p) - len(strings.TrimLeft(p, " \t"))
		e -= len(p) - len(strings.TrimRight(p, " \t"))
		p = strings.Trim(p, " \t")
		// Strip title-case descriptor lead-ins ("Rookie John Smith" ->
		// "John Smith") and mark the span as high uncertainty. Re-anchor
		// s/e to the surviving name words so the span stays exact.
		rawName := p // pre-stripping capture for deny-list checks (ticket #15)
		stripped := false
		for {
			ws := wordRE.FindAllStringIndex(p, -1)
			if len(ws) == 0 || !descriptorWords[normToken(p[ws[0][0]:ws[0][1]])] {
				break
			}
			s += ws[0][1]
			p = p[ws[0][1]:]
			stripped = true
		}
		// Re-anchor s/e to the surviving name words (e first: it is measured
		// from s before the leading whitespace of the name is folded in).
		if ws := wordRE.FindAllStringIndex(p, -1); len(ws) > 0 {
			e = s + ws[len(ws)-1][1]
			s += ws[0][0]
			p = p[ws[0][0]:ws[len(ws)-1][1]]
		}
		cand := personCandidate{name: p, role: role, start: s, end: e, stripped: stripped, raw: rawName,
			short: analyzeNameTokens(strings.Fields(p)).kind == personShortRef}
		// Mention-role classification before validation (ticket #16): a name
		// in an attribution, quotation or byline position is a journalist or
		// reporter, not a participant of the extracted action — it never
		// yields an event variant and no false event fingerprint.
		if r := nonParticipantRole(cl, ps+cand.start, ps+cand.end, strings.Fields(cand.name)); r != "" {
			continue
		}
		if person, ok := validatePerson(book, cand); ok {
			person.Start += ps
			person.End += ps
			if historyRE.MatchString(cl) {
				// Historical/background clause: keep the mention and its
				// evidence, exclude it from primary event identity (the
				// clause's events are already demoted to non-primary).
				person.MentionRole = domain.MentionRoleContextual
			}
			out = append(out, person)
		}
	}
	return out
}

// personCandidate is one detected but not yet validated person span inside
// a {{person}} capture: the cleaned display text plus its role, with byte
// offsets relative to the capture start (people() shifts them by ps).
type personCandidate struct {
	name     string
	role     string
	start    int
	end      int
	stripped bool   // a title-case descriptor was stripped from the front
	raw      string // capture before descriptor stripping (deny-list input)
	short    bool   // short reference: surname-only, initials-only or surname+suffix (ticket #15)
}

// validatePerson applies the deterministic hard negatives (ticket #14) to
// one cleaned person candidate: at least one name token, not a known team
// alias, not a location phrase, and no role boilerplate inside the capture.
// Single-token short references (surname-only, initials-only or
// surname+suffix; ticket #15) are accepted with the same deny lists and
// high uncertainty; a lone single-letter role token is never a name.
// Rejected candidates return ok == false. Accepted ones carry the
// uncertainty grade: low for a plain capture, medium when a role prefix or
// suffix is present, high when descriptors had to be stripped or for
// short references.
func validatePerson(book *rules.Rulebook, c personCandidate) (domain.Person, bool) {
	toks := []string{}
	for _, w := range strings.Fields(c.name) {
		toks = append(toks, normToken(w))
	}
	if len(toks) == 0 {
		return domain.Person{}, false
	}
	if len(toks) == 1 && book.RoleSet[toks[0]] {
		return domain.Person{}, false // a lone role token is not a person
	}
	if _, ok := book.Aliases[normalization.Norm(c.name)]; ok {
		return domain.Person{}, false // a person is not a team
	}
	// Location phrases are checked on the pre-stripping capture: the
	// descriptor strip turns "New Orleans" into "Orleans", which no longer
	// matches the two-word deny list (ticket #15).
	if c.raw != "" {
		rt := []string{}
		for _, w := range strings.Fields(c.raw) {
			rt = append(rt, normToken(w))
		}
		if locationPhrases[strings.Join(rt, " ")] {
			return domain.Person{}, false // a person is not a place
		}
	}
	if locationPhrases[strings.Join(toks, " ")] {
		return domain.Person{}, false // a person is not a place
	}
	if containsRolePhrase(book.RoleSet, toks) {
		return domain.Person{}, false // title-case role boilerplate
	}
	for _, tk := range toks {
		if nonNameWords[tk] {
			return domain.Person{}, false // title-case boilerplate noun
		}
	}
	u := domain.UncertaintyLow
	if c.role != "" {
		u = domain.UncertaintyMedium
	}
	if c.stripped || c.short {
		u = domain.UncertaintyHigh
	}
	return domain.Person{Name: c.name, Key: normalization.PersonKey(c.name), Role: c.role, Uncertainty: u, Start: c.start, End: c.end}, true
}

// resolveDetailed maps a team span to a team id and reports what an ambiguous
// alias could have meant. Fully qualified names override the league context
// only for cross-league rules; otherwise only teams of the supplied league are
// eligible, and an ambiguous alias resolves to nothing (never an ID by
// guesswork).
//
// It returns the resolved team id, or the empty id plus the sorted team ids the
// alias could have resolved to when the alias matches more than one team of the
// supplied league. The candidates are catalogue identifiers, never article text,
// so a consumer can see exactly what was not decided (ticket #37).
func resolveDetailed(book *rules.Rulebook, s string, league domain.Competition, cross bool) (string, []string) {
	v := book.Aliases[normalization.Norm(s)]
	if cross {
		var exact []domain.Team
		for _, t := range v {
			if normalization.Norm(t.Name) == normalization.Norm(s) {
				exact = append(exact, t)
			}
		}
		if len(exact) == 1 {
			return exact[0].ID, nil
		}
	}
	var local []domain.Team
	for _, t := range v {
		if t.Competition == league {
			local = append(local, t)
		}
	}
	if len(local) == 1 {
		return local[0].ID, nil
	}
	if len(local) > 1 {
		ids := make([]string, 0, len(local))
		for _, t := range local {
			ids = append(ids, t.ID)
		}
		sort.Strings(ids)
		return "", ids
	}
	return "", nil
}

// noteAmbiguity records the ambiguity of a team mention once per field: the
// diagnostic is deliberately not span-scoped, so the deduplicating Set
// collapses every overlapping occurrence of the same candidate set into a
// single observation instead of flooding the result.
func noteAmbiguity(set *diagnostics.Set, articleID string, field string, candidates []string) {
	if set == nil || len(candidates) < 2 {
		return
	}
	set.Add(diagnostics.Diagnostic{
		Code:     diagnostics.CodeAmbiguousTeamAlias,
		Severity: diagnostics.SeverityWarning,
		Message: fmt.Sprintf("%d teams in this competition match the alias; the mention stays unassigned",
			len(candidates)),
		ArticleID:        articleID,
		Field:            field,
		CandidateTeamIDs: candidates,
		Start:            -1,
		End:              -1,
	})
}

// noteInactiveRules records every rule whose pattern matches the article but
// that is not activated for its competition. It is called only for articles
// that produced no event, which keeps the probe off the extraction hot path.
// One diagnostic per rule: the observation is about the rule, not about a
// single occurrence, so no span is recorded.
func noteInactiveRules(set *diagnostics.Set, a domain.Article, book *rules.Rulebook) {
	if set == nil || book == nil {
		return
	}
	probe := func(field, text string) {
		if text == "" {
			return
		}
		for _, cr := range book.Rules {
			if len(cr.Rule.Competitions) == 0 {
				continue
			}
			activated := false
			for _, l := range cr.Rule.Competitions {
				if l == a.Competition {
					activated = true
				}
			}
			if activated {
				continue
			}
			for _, re := range cr.Patterns {
				if !re.MatchString(text) {
					continue
				}
				set.Add(diagnostics.Diagnostic{
					Code:       diagnostics.CodeRuleNotActivated,
					Severity:   diagnostics.SeverityWarning,
					Message:    "rule pattern matched but the rule is not activated for this competition; no event emitted",
					ArticleID:  a.ID,
					Field:      field,
					Rule:       cr.Rule.ID,
					EventIndex: -1,
					Start:      -1,
					End:        -1,
				})
				break
			}
		}
	}
	probe("title", a.Title)
	probe("content", a.Content)
}

// noteMissing records a person rule that matched without a validated person.
func noteMissing(set *diagnostics.Set, articleID, field, rule string, span [2]int) {
	if set == nil {
		return
	}
	set.Add(diagnostics.Diagnostic{
		Code:       diagnostics.CodeMissingPerson,
		Severity:   diagnostics.SeverityWarning,
		Message:    "rule matched without a validated person; no event emitted",
		ArticleID:  articleID,
		Field:      field,
		Rule:       rule,
		EventIndex: -1,
		Start:      span[0],
		End:        span[1],
	})
}

// noteUnresolved records a rule capture the catalogue could not resolve to a
// team in the article's competition. It names the reference kind and its
// position, never the captured text.
func noteUnresolved(set *diagnostics.Set, articleID, field, rule, kind string, span [2]int) {
	if set == nil {
		return
	}
	set.Add(diagnostics.Diagnostic{
		Code:       diagnostics.CodeUnresolvedTeamReference,
		Severity:   diagnostics.SeverityWarning,
		Message:    "rule captured a " + kind + " the catalogue cannot resolve in this competition; no event emitted",
		ArticleID:  articleID,
		Field:      field,
		Rule:       rule,
		EventIndex: -1,
		Start:      span[0],
		End:        span[1],
	})
}

// noteSuppressedAlias records an alias-shaped span the engine refused to read
// as a team because it is part of a validated person name (ticket #37): a
// surname that spells a team is a person, never a team mention. The diagnostic
// names the teams the span *would* have matched and locates the span by
// offset; it never carries the text.
func noteSuppressedAlias(set *diagnostics.Set, book *rules.Rulebook, articleID, field, rule string,
	league domain.Competition, personSpan string, span [2]int) {
	if set == nil || strings.TrimSpace(personSpan) == "" {
		return
	}
	for _, id := range mentions(book, personSpan, league) {
		set.Add(diagnostics.Diagnostic{
			Code:       diagnostics.CodeTeamAliasSuppressed,
			Severity:   diagnostics.SeverityInfo,
			Message:    "alias-shaped span lies inside the rule's person capture; it is not read as a team mention",
			ArticleID:  articleID,
			Field:      field,
			Rule:       rule,
			TeamID:     id,
			EventIndex: -1,
			Start:      span[0],
			End:        span[1],
		})
	}
}

// mentions finds team mentions in a clause: token spans, longest match
// first, no substring matching.
func mentions(book *rules.Rulebook, s string, league domain.Competition) []string {
	return mentionsIn(book, s, league, "", "", nil)
}

// mentionsIn is mentions with ambiguity reporting (ticket #37). When set is
// non-nil, an alias that matches more than one team of the supplied league is
// recorded as a diagnostic and the span stays unresolved; the scan itself is
// unchanged, so results never depend on whether diagnostics are collected.
func mentionsIn(book *rules.Rulebook, s string, league domain.Competition, field, articleID string, set *diagnostics.Set) []string {
	words := strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '-' && r != '\'' && r != '’'
	})
	out := map[string]bool{}
	for i := 0; i < len(words); i++ {
		for j := min(i+6, len(words)); j > i; j-- {
			p := strings.Join(words[i:j], " ")
			if id, ambiguous := resolveDetailed(book, p, league, false); id != "" {
				out[id] = true
				i = j - 1
				break
			} else {
				noteAmbiguity(set, articleID, field, ambiguous)
			}
		}
	}
	return keys(out)
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Extract runs every compiled rule over the clauses of title, description
// and content of one validated article and returns its deterministic
// feature set: deduplicated, stably sorted events, sorted event-linked team
// ids and warnings. It never performs cross-article reasoning or I/O.
func Extract(cfg domain.Config, book *rules.Rulebook, a domain.Article) (domain.Features, error) {
	return ExtractContext(context.Background(), cfg, book, a)
}

// ExtractContext is Extract with cooperative cancellation (ticket #36). The
// context is inspected once per clause, so cancelling an article in flight
// returns ctx.Err() instead of a feature set; no partial feature set is ever
// returned. A context.Background caller sees exactly the behavior of Extract.
func ExtractContext(ctx context.Context, cfg domain.Config, book *rules.Rulebook, a domain.Article) (domain.Features, error) {
	if err := ctx.Err(); err != nil {
		return domain.Features{}, err
	}
	if err := validation.ValidateArticle(a); err != nil {
		return domain.Features{}, err
	}
	f := domain.Features{Article: a, Events: []domain.Event{}, Teams: []string{}}
	// Per-event date context (ticket #23): the supplied IANA time zone
	// (UTC fallback) and a deduplicating warning sink. The resolver reads
	// no clock: only the article's published_at and supplied context.
	zone := zoneForArticle(a)
	// Structured diagnostics (ticket #37): a bounded, deduplicating sink
	// that records what the engine declined to interpret and why. It is
	// pure evidence: nothing below reads it, so collecting diagnostics can
	// never change the extracted feature set.
	diag := diagnostics.NewSet(cfg.Limits.Resolve().MaxDiagnostics)
	warned := map[string]bool{}
	addWarning := func(w string) {
		if warned[w] {
			return
		}
		warned[w] = true
		f.Warnings = append(f.Warnings, w)
	}
	fields := []struct{ name, text string }{{"title", a.Title}, {"description", a.Description}, {"content", a.Content}}
	// Article-wide fallback is conservative: title must name exactly one team and no second title team.
	titleTeams := mentionsIn(book, a.Title, a.Competition, "title", a.ID, diag)
	defaultTeam := ""
	if len(titleTeams) == 1 {
		defaultTeam = titleTeams[0]
	}
	seen := map[string]int{}
	teamSet := map[string]bool{}
	for _, field := range fields {
		for ci, clause := range normalization.Clauses(field.text) {
			if clause == "" {
				continue
			}
			// Cooperative cancellation (ticket #36): one check per clause,
			// the natural granularity of the extraction pass. A cancelled
			// article yields no features rather than a partial result.
			if err := ctx.Err(); err != nil {
				return domain.Features{}, err
			}
			// Coordinated action clauses are split into segments (ticket #18)
			// so each action keeps its own status, history and team context.
			// Each segment keeps its clause-absolute base offset (ticket #24)
			// so evidence and person spans stay offsets into the clause text.
			for _, seg := range splitCoordinated(clause) {
				cl, base := seg.text, seg.base
				if cl == "" {
					continue
				}
				// Primary/contextual relevance (ticket #24): deterministic
				// factors, applied in order —
				//  1. Field: headline (title) and lead (description) clauses
				//     are always primary; only the first three content clauses
				//     (ci < 3) are primary, later content clauses are contextual.
				//  2. Historical markers: a clause segment carrying a history
				//     marker ("last year/season/week", "previously", "N years
				//     ago", "in 19xx/20xx") is never primary; its events keep
				//     their evidence but are retained as non-primary, and their
				//     dates are flagged retrospective (see dates.go).
				//  3. Action role: person mentions are classified per clause —
				//     participant/actor mentions carry event identity;
				//     contextual mentions (historical background) are excluded
				//     from primary identity; source/speaker/author mentions are
				//     excluded from extraction entirely.
				// Contextual events are retained in Features.Events with
				// Primary == false and never used by Match/Fingerprint. A
				// generic headline ("Dolphins Make Roster Moves") matches no
				// action rule and cannot itself create events; events come
				// from clauses only.
				primary := field.name != "content" || ci < 3
				if historyRE.MatchString(cl) {
					primary = false
				}
				// teamFired marks rules that have a team-carrying match anywhere in
				// this segment (ticket #18): a teamless match of the same rule in
				// the same segment is then a byproduct of the same sentence and is
				// dropped, while teamless rules that legitimately resolve their team
				// from clause context (transfer portal, retirements) keep working.
				teamFired := map[string]bool{}
				for _, cr := range book.Rules {
					for pi, re := range cr.Patterns {
						if cr.HasTeam[pi] && re.MatchString(cl) {
							teamFired[cr.Rule.ID] = true
							break
						}
					}
				}
				for _, cr := range book.Rules {
					r := cr.Rule
					allowed := len(r.Competitions) == 0
					for _, l := range r.Competitions {
						if l == a.Competition {
							allowed = true
						}
					}
					if !allowed {
						continue
					}
					for pi, re := range cr.Patterns {
						hasTeam := cr.HasTeam[pi]
						for _, m := range re.FindAllStringSubmatchIndex(cl, -1) {
							full := cl[m[0]:m[1]]
							cap := map[string]string{}
							capIdx := map[string][2]int{}
							// personFirst is true when the {{person}} group opens the
							// match: the person is the grammatical subject of the clause
							// ("X retired", "X declares for the NFL draft") rather than the
							// object of a team action (ticket #16 actor/participant split).
							personFirst := false
							for i, n := range re.SubexpNames() {
								if i > 0 && n != "" && m[2*i] >= 0 {
									cap[n] = cl[m[2*i]:m[2*i+1]]
									capIdx[n] = [2]int{m[2*i], m[2*i+1]}
								}
								if n == "person" && m[2*i] == m[0] {
									personFirst = true
								}
							}
							span := capIdx["person"]
							ps := people(book, cl, span[0], span[1])
							if r.Kind == "person" && len(ps) == 0 {
								// Missing essential (ticket #24): the rule matched
								// but no discovered span survived validation —
								// report it, emit no event, fabricate nothing.
								addWarning(fmt.Sprintf("%s rule matched without a validated person; no event emitted", r.ID))
								noteMissing(diag, a.ID, field.name, r.ID, span)
								continue
							}
							team, teamAmbiguous := resolveDetailed(book, cap["team"], a.Competition, r.CrossLeague)
							origin, _ := resolveDetailed(book, cap["origin"], a.Competition, r.CrossLeague)
							opponent, _ := resolveDetailed(book, cap["opponent"], a.Competition, false)
							noteAmbiguity(diag, a.ID, field.name, teamAmbiguous)
							if cap["team"] != "" && team == "" {
								// The rule named a participant the catalogue cannot
								// resolve in this competition: report which reference
								// and where, and emit nothing rather than guessing.
								noteUnresolved(diag, a.ID, field.name, r.ID, "team", capIdx["team"])
								continue
							}
							if cap["origin"] != "" && origin == "" {
								noteUnresolved(diag, a.ID, field.name, r.ID, "origin", capIdx["origin"])
								continue
							}
							if team == "" && r.Kind != "league" && r.ID != "draft_declared" && r.ID != "award_won" && r.ID != "award_nomination" { // Remove person spans before resolving context (Washington is not a team in Malik Washington).
								context := strings.ReplaceAll(cl, cap["person"], " ")
								noteSuppressedAlias(diag, book, a.ID, field.name, r.ID, a.Competition, cap["person"], span)
								ts := mentionsIn(book, context, a.Competition, field.name, a.ID, diag)
								if !hasTeam && teamFired[r.ID] {
									// Byproduct gate (ticket #18): the same rule already matched
									// this segment with an explicit team, so this teamless match
									// duplicates it and is dropped instead of re-resolving team
									// from clause context.
									continue
								}
								if len(ts) == 1 {
									team = ts[0]
								} else if len(ts) == 0 && primary {
									team = defaultTeam
								}
								if team == "" {
									continue
								}
							}
							if r.Kind == "team_pair" && (opponent == "" || team == opponent) {
								continue
							}
							league := a.Competition
							if team != "" {
								league = book.Names[team].Competition
							}
							if r.ID == "draft_declared" {
								league = domain.NFL
							}
							st := statusOf(cl)
							if r.ID == "practice_absence" && strings.Contains(strings.ToLower(full), "did not participate in") {
								st = statusOf(strings.ReplaceAll(strings.ToLower(cl), "did not participate in", "missed"))
							}
							// Evidence carries the exact match span: Start/End are
							// byte offsets of full in the field's clause (the
							// segment's clause-absolute base plus the match
							// offset), so clause[Start:End] == full for the
							// clause; the same convention as Person spans.
							v := domain.Event{Competition: league, ArticleCompetition: a.Competition, Category: r.Category, Action: r.ID, Team: team, Origin: origin, Opponent: opponent, Status: st, PublishedAt: a.PublishedAt, Evidence: []domain.Evidence{{Field: field.name, Text: full, Rule: r.ID, Start: base + m[0], End: base + m[1]}}, CrossLeague: r.CrossLeague, Kind: r.Kind, Primary: primary}
							// Family identity captures (ticket #21): season, draft
							// year/round/pick, award, sanction and rule identifier.
							// Captured text is cleaned deterministically; nothing is
							// fabricated — an empty capture leaves the field empty.
							v.Season = cap["season"]
							v.DraftYear = cap["draft_year"]
							if rd := strings.ToLower(strings.TrimSpace(cap["draft_round"])); rd != "" {
								if n, ok := ordRound[rd]; ok {
									v.DraftRound = n
								} else if n, err := strconv.Atoi(rd); err == nil {
									v.DraftRound = n
								}
							}
							if pk := strings.TrimSpace(cap["draft_pick"]); pk != "" {
								if n, err := strconv.Atoi(pk); err == nil {
									v.DraftPick = n
								}
							}
							v.Award = strings.TrimSpace(cap["award"])
							v.Sanction = stripLeadArticle(cap["sanction"])
							v.RuleID = stripLeadArticle(cap["rule_id"])
							// Per-event date resolution (ticket #23): the closed set
							// of explicit and supported relative date forms resolves
							// against the supplied publication context only. The
							// season hint is the rule-captured season, else the
							// documented season year of the resolved team; "last
							// season" without a documented year abstains. The
							// resolved date's day-level projection becomes the
							// canonical EventDate (week/season scopes project to "").
							seasonHint := v.Season
							if seasonHint == "" {
								seasonHint = book.Names[team].Season
							}
							di, dateWarnings := ResolveEventDate(a.PublishedAt, zone, cl, field.name, [2]int{m[0], m[1]}, a.EventDate, seasonHint)
							if historyRE.MatchString(cl) {
								// Retrospective clause: keep the resolved date and
								// flag it instead of silently blanking it; game
								// results still clear the date and abstain (ticket #21).
								di.Retrospective = true
								if r.ID == "game_win" || r.ID == "game_loss" {
									di = domain.EventDateInfo{}
								}
							}
							if di != (domain.EventDateInfo{}) {
								// Date-source evidence spans are relative to the
								// clause segment the date form matched in; shift
								// them to clause-absolute like every other span
								// (ticket #24).
								if di.Evidence != nil {
									di.Evidence.Start += base
									di.Evidence.End += base
								}
								v.Date = &di
							}
							// The canonical EventDate is the day-level projection: week
							// scopes (ISO-week string) and season scopes never leak a
							// non-YYYY-MM-DD value into the taxonomy attribute.
							v.EventDate = ""
							if di.Precision == domain.DatePrecisionDay {
								v.EventDate = di.Date
							}
							for _, w := range dateWarnings {
								addWarning(w)
							}
							if v.EventDate == "" {
								diag.Add(diagnostics.Diagnostic{
									Code:       diagnostics.CodeMissingEventDate,
									Severity:   diagnostics.SeverityWarning,
									Message:    "event has no resolved date; it stays evidence but is excluded from strict fingerprints and never auto-matches",
									ArticleID:  a.ID,
									Field:      field.name,
									Rule:       r.ID,
									EventIndex: -1,
									Start:      -1,
									End:        -1,
								})
							}
							// Abstention (ticket #21): a game result without a game
							// date (or consumer-supplied game id) is missing required
							// identity and yields no event; historical recaps clear the
							// date above and abstain the same way. Rule changes without a
							// rule identifier abstain (the patterns require the capture;
							// this is the fail-closed guard).
							if r.ID == "rule_change" && !isRuleIdentifier(v.RuleID) {
								continue
							}
							if (r.ID == "game_win" || r.ID == "game_loss") && v.EventDate == "" {
								continue
							}
							// Missing-essentials warnings (ticket #24): an emitted
							// event that lacks an essential attribute reports it
							// deterministically; no value is ever fabricated to
							// fill the gap. Undated game results abstain above and
							// never reach these warnings.
							if v.Team == "" {
								addWarning(fmt.Sprintf("%s event has no resolved team", r.ID))
							}
							if v.Date == nil {
								addWarning(fmt.Sprintf("%s event has no resolved date", r.ID))
							}
							if len(ps) == 0 {
								ps = []domain.Person{{}}
							}
							for _, p := range ps {
								x := v
								if p.Key != "" {
									// Grammatical default role (ticket #16): a person-first span
									// opening the match is the actor of an active clause unless a
									// passive transaction verb ("was waived", headline-passive
									// "waived") follows the span; anything else is the affected
									// participant. A contextual role set in people() always wins.
									if p.MentionRole == "" {
										p.MentionRole = domain.MentionRoleParticipant
										if personFirst && p.Start == m[0] {
											if tail := cl[p.End:]; tail != "" && !passiveAfterRE.MatchString(tail) {
												p.MentionRole = domain.MentionRoleActor
											}
										}
									}
									copyP := p
									// Person spans are segment-relative from
									// people(); shift to clause-absolute so
									// clause[Start:End] == Name (ticket #24).
									copyP.Start += base
									copyP.End += base
									x.Person = &copyP
								}
								k := domain.EventKey(x)
								if i, ok := seen[k]; ok {
									f.Events[i].Evidence = append(f.Events[i].Evidence, x.Evidence...)
									f.Events[i].Primary = f.Events[i].Primary || x.Primary
									continue
								}
								seen[k] = len(f.Events)
								f.Events = append(f.Events, x)
								for _, t := range []string{team, origin, opponent} {
									if t != "" {
										teamSet[t] = true
									}
								}
							}
						}
					}
				}
			}
		}
	}
	// Only event-linked teams are authoritative. For unmatched articles use title mentions as hints.
	if len(teamSet) == 0 {
		for _, t := range titleTeams {
			teamSet[t] = true
		}
	}
	f.Events = suppressGenericEvents(f.Events)
	f.Events = suppressOriginlessByproducts(f.Events)
	f.Events = suppressIdentityByproducts(f.Events)
	f.Teams = keys(teamSet)
	if len(f.Events) == 0 {
		// Incompatible activation (ticket #37): the article produced no
		// event, so before reporting that, check whether a rule exists that
		// would have matched but is not activated for this competition. The
		// probe runs only for eventless articles: it is a diagnostic for the
		// "why is there nothing here?" question, and running it on every
		// clause of every article would dominate extraction cost for evidence
		// nobody asked for.
		noteInactiveRules(diag, a, book)
		addWarning("no structured event extracted")
		diag.Add(diagnostics.Diagnostic{
			Code:       diagnostics.CodeNoStructuredEvent,
			Severity:   diagnostics.SeverityInfo,
			Message:    "no rule produced an event for this article",
			ArticleID:  a.ID,
			EventIndex: -1,
			Start:      -1,
			End:        -1,
		})
	}
	sort.Slice(f.Events, func(i, j int) bool { return domain.EventKey(f.Events[i]) < domain.EventKey(f.Events[j]) })
	resolveReferences(&f) // document-local short-reference resolution (ticket #15)
	f.Diagnostics = diag.Items()
	f.DiagnosticsDropped = diag.Dropped()
	return f, nil
}
