// Ticket #24 regression tests: evidence spans (byte offsets into the
// clause) and primary-event relevance scoring.
package gridironintelligence

import (
	"bytes"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/normalization"
)

// t24VerifySpans asserts the ticket #24 span contract for every event of a
// feature set: the evidence field is one of title/description/content, the
// evidence rule equals the event action, the byte span is within bounds,
// and some clause of the field text slices to exactly the evidence text
// (clause[Start:End] == Text). Person spans follow the same convention.
func t24VerifySpans(t *testing.T, f Features, fields map[string]string) {
	t.Helper()
	for _, ev := range f.Events {
		if len(ev.Evidence) == 0 {
			t.Fatalf("event %s carries no evidence: %+v", ev.Action, ev)
		}
		for _, e := range ev.Evidence {
			if e.Field != "title" && e.Field != "description" && e.Field != "content" {
				t.Fatalf("evidence field %q must be title/description/content", e.Field)
			}
			if e.Rule != ev.Action {
				t.Fatalf("evidence rule %q must equal event action %q", e.Rule, ev.Action)
			}
			if e.Start < 0 || e.End <= e.Start || e.End > len(fields[e.Field]) {
				t.Fatalf("evidence span %d:%d out of bounds for field %q (%d bytes)", e.Start, e.End, e.Field, len(fields[e.Field]))
			}
			ok := false
			for _, cl := range normalization.Clauses(fields[e.Field]) {
				if e.End <= len(cl) && cl[e.Start:e.End] == e.Text {
					ok = true
					break
				}
			}
			if !ok {
				t.Fatalf("no clause of %s slices to %q at %d:%d; clauses=%q", e.Field, e.Text, e.Start, e.End, normalization.Clauses(fields[e.Field]))
			}
		}
		if ev.Person != nil {
			if ev.Person.Start < 0 || ev.Person.End <= ev.Person.Start || ev.Person.End > len(fields[ev.Evidence[0].Field]) {
				t.Fatalf("person span %d:%d out of bounds for field %q", ev.Person.Start, ev.Person.End, ev.Evidence[0].Field)
			}
			ok := false
			for _, cl := range normalization.Clauses(fields[ev.Evidence[0].Field]) {
				if ev.Person.End <= len(cl) && cl[ev.Person.Start:ev.Person.End] == ev.Person.Name {
					ok = true
					break
				}
			}
			if !ok {
				t.Fatalf("person span %d:%d does not slice to %q in field %s", ev.Person.Start, ev.Person.End, ev.Person.Name, ev.Evidence[0].Field)
			}
		}
	}
}

// TestT24SpanSlicing pins AC-1: evidence entries carry field, exact matched
// text, rule id and byte offsets such that the field's clause slices to the
// text; a merged title+content event keeps both spans after dedup, and the
// resolved participant span stays byte-exact.
func TestT24SpanSlicing(t *testing.T) {
	e := newEngine(t)
	a := article("t24span", NFL,
		"Dolphins place Malik Washington on injured reserve",
		"The Miami Dolphins placed wide receiver Malik Washington on injured reserve. The Dolphins signed safety Ronnie Harrison.")
	f := extract(t, e, a)
	fields := map[string]string{"title": a.Title, "content": a.Content}
	t24VerifySpans(t, f, fields)

	ir := findAction(f, "placed_on_ir")
	if len(ir) != 1 {
		t.Fatalf("expected 1 merged placed_on_ir event, got %d: %+v", len(ir), f.Events)
	}
	ev := ir[0]
	if len(ev.Evidence) != 2 {
		t.Fatalf("merged event must keep title and content evidence, got %d: %+v", len(ev.Evidence), ev)
	}
	// Hand-written expected spans (byte offsets into the clause).
	wantTitle := domain.Evidence{Field: "title", Text: "Dolphins place Malik Washington on injured reserve", Rule: "placed_on_ir", Start: 0, End: 50}
	wantContent := domain.Evidence{Field: "content", Text: "Miami Dolphins placed wide receiver Malik Washington on injured reserve", Rule: "placed_on_ir", Start: 4, End: 75}
	if !reflect.DeepEqual(ev.Evidence[0], wantTitle) {
		t.Fatalf("title evidence = %+v, want %+v", ev.Evidence[0], wantTitle)
	}
	if !reflect.DeepEqual(ev.Evidence[1], wantContent) {
		t.Fatalf("content evidence = %+v, want %+v", ev.Evidence[1], wantContent)
	}
	// The participant span is copied from the first match (the headline),
	// so it is title-scoped: "Dolphins place " is 15 bytes.
	if ev.Person == nil || ev.Person.Name != "Malik Washington" || ev.Person.MentionRole != domain.MentionRoleParticipant {
		t.Fatalf("participant span/role degraded: %+v", ev.Person)
	}
	if ev.Person.Start != 15 || ev.Person.End != 31 {
		t.Fatalf("person span = %d:%d, want 15:31 (title clause)", ev.Person.Start, ev.Person.End)
	}

	sg := findAction(f, "signed")
	if len(sg) != 1 {
		t.Fatalf("expected 1 signed event, got %d: %+v", len(sg), f.Events)
	}
	wantSigned := domain.Evidence{Field: "content", Text: "Dolphins signed safety Ronnie Harrison", Rule: "signed", Start: 4, End: 42}
	if !reflect.DeepEqual(sg[0].Evidence[0], wantSigned) {
		t.Fatalf("signed evidence = %+v, want %+v", sg[0].Evidence[0], wantSigned)
	}
}

// TestT24UnicodeSpans pins AC-1: multi-byte and apostrophe names keep exact
// byte spans — the evidence and person spans must slice the clause back to
// the exact source bytes.
func TestT24UnicodeSpans(t *testing.T) {
	e := newEngine(t)
	clause := "The Dolphins signed José Martínez and De’Von Achane."
	a := article("t24uni", NFL, "Dolphins sign two players", clause)
	f := extract(t, e, a)
	if len(f.Events) != 2 {
		t.Fatalf("expected 2 signed events, got %d: %+v", len(f.Events), f.Events)
	}
	wantText := clause[4 : len(clause)-1] // "Dolphins signed José Martínez and De’Von Achane"
	names := map[string]bool{}
	for _, ev := range f.Events {
		if ev.Action != "signed" {
			t.Fatalf("expected signed events, got %s", ev.Action)
		}
		if len(ev.Evidence) != 1 {
			t.Fatalf("expected 1 evidence entry per person event, got %+v", ev.Evidence)
		}
		evd := ev.Evidence[0]
		if evd.Field != "content" || evd.Start != 4 || evd.End != len(clause)-1 || evd.Text != wantText {
			t.Fatalf("unicode evidence span wrong: %+v (clause=%q)", evd, clause)
		}
		if clause[evd.Start:evd.End] != evd.Text {
			t.Fatalf("evidence span does not slice back to text: %d:%d in %q", evd.Start, evd.End, clause)
		}
		if ev.Person == nil || ev.Person.Name == "" {
			t.Fatalf("signed event missing person: %+v", ev)
		}
		if ev.Person.Start < 0 || ev.Person.End > len(clause) || clause[ev.Person.Start:ev.Person.End] != ev.Person.Name {
			t.Fatalf("person span does not slice to name: %+v in %q", ev.Person, clause)
		}
		names[ev.Person.Name] = true
	}
	if !names["José Martínez"] || !names["De’Von Achane"] {
		t.Fatalf("expected exact byte names José Martínez and De’Von Achane, got %v", names)
	}
}

// TestT24CoordinatedClauseSpans pins AC-1 for coordinated action clauses:
// segment-relative matches and person spans are folded into clause
// offsets, so every span still slices the raw clause text of the field.
func TestT24CoordinatedClauseSpans(t *testing.T) {
	e := newEngine(t)
	clause := "The Dolphins signed John Smith and waived Jane Doe."
	a := article("t24coord", NFL, "Dolphins make roster moves", clause)
	f := extract(t, e, a)
	t24VerifySpans(t, f, map[string]string{"title": a.Title, "content": a.Content})

	wv := findAction(f, "waived")
	if len(wv) != 1 {
		t.Fatalf("expected 1 waived event, got %d: %+v", len(wv), f.Events)
	}
	// The segment "and waived Jane Doe" begins at clause offset 31; the
	// match "waived Jane Doe" is segment-relative 4:19, hence clause-
	// absolute 35:50 — not 4:19, which would slice "John Smith".
	want := domain.Evidence{Field: "content", Text: "waived Jane Doe", Rule: "waived", Start: 35, End: 50}
	if len(wv[0].Evidence) != 1 || !reflect.DeepEqual(wv[0].Evidence[0], want) {
		t.Fatalf("coordinated segment evidence = %+v, want %+v", wv[0].Evidence, want)
	}
	p := wv[0].Person
	if p == nil || p.Start != 42 || p.End != 50 || clause[p.Start:p.End] != "Jane Doe" {
		t.Fatalf("person span must be clause-absolute (42:50 in %q), got %+v", clause, p)
	}

	sm := findAction(f, "signed")
	if len(sm) != 1 {
		t.Fatalf("expected 1 signed event, got %d: %+v", len(sm), f.Events)
	}
	wantSigned := domain.Evidence{Field: "content", Text: "Dolphins signed John Smith", Rule: "signed", Start: 4, End: 30}
	if len(sm[0].Evidence) != 1 || !reflect.DeepEqual(sm[0].Evidence[0], wantSigned) {
		t.Fatalf("first-segment evidence = %+v, want %+v", sm[0].Evidence, wantSigned)
	}
}

// TestT24PrimaryContextualScope pins AC-2: primary events come from the
// headline/lead or the first content clauses; historical clauses and later
// content clauses are contextual (retained, non-primary, never matching).
func TestT24PrimaryContextualScope(t *testing.T) {
	e := newEngine(t)
	content := "The Miami Dolphins placed wide receiver Malik Washington on injured reserve. Last season the Dolphins waived Robert Jones. The Dolphins signed safety Ronnie Harrison. The Dolphins suspended John Smith for four games."
	f := extract(t, e, article("t24scope", NFL, "Dolphins make roster moves", content))
	if len(f.Events) != 4 {
		t.Fatalf("expected 4 events, got %d: %+v", len(f.Events), f.Events)
	}
	for _, ev := range f.Events {
		for _, evd := range ev.Evidence {
			if evd.Field != "content" {
				t.Fatalf("generic headline must not create events; %s evidence on %s", evd.Field, ev.Action)
			}
		}
	}
	get := func(action string) Event {
		evs := findAction(f, action)
		if len(evs) != 1 {
			t.Fatalf("expected exactly 1 %s event, got %d: %+v", action, len(evs), f.Events)
		}
		return evs[0]
	}
	if ir := get("placed_on_ir"); !ir.Primary {
		t.Fatalf("first content clause must be primary: %+v", ir)
	}
	if sg := get("signed"); !sg.Primary {
		t.Fatalf("third content clause (ci=2) must be primary: %+v", sg)
	}
	wv := get("waived")
	if wv.Primary {
		t.Fatalf("historical clause must be contextual: %+v", wv)
	}
	if wv.Date == nil || wv.Date.Precision != domain.DatePrecisionSeason || !wv.Date.Retrospective {
		t.Fatalf("historical event must carry a retrospective season date: %+v", wv.Date)
	}
	if wv.Person == nil || wv.Person.MentionRole != domain.MentionRoleContextual {
		t.Fatalf("historical mention must be contextual: %+v", wv.Person)
	}
	sp := get("suspended")
	if sp.Primary {
		t.Fatalf("fourth content clause (ci=3) must be contextual: %+v", sp)
	}
	if sp.Person == nil || sp.Person.MentionRole != domain.MentionRoleParticipant {
		t.Fatalf("non-historical later-clause mention must be participant: %+v", sp.Person)
	}
}

// TestT24ContextualExcludedFromMatching pins AC-2: articles sharing only
// contextual (non-primary) events do not merge, while articles sharing a
// primary dated event do.
func TestT24ContextualExcludedFromMatching(t *testing.T) {
	e := newEngine(t)
	x := extract(t, e, article("t24cx", NFL, "Dolphins transaction recap", "The Miami Dolphins previously signed Robert Jones."))
	y := extract(t, e, article("t24cy", NFL, "Weekend league digest", "Elsewhere in football, the Miami Dolphins previously signed Robert Jones."))
	for _, f := range []Features{x, y} {
		for _, ev := range f.Events {
			if ev.Primary {
				t.Fatalf("historical event must be contextual: %+v", ev)
			}
		}
	}
	d := e.Match(x, y)
	if d.Decision == SameStory || d.Decision == Related || d.Decision == Duplicate {
		t.Fatalf("contextual-only overlap must not merge: %+v", d)
	}

	p := extract(t, e, article("t24cp", NFL, "Dolphins signing confirmed", "The Miami Dolphins signed John Smith on November 30, 2026."))
	q := extract(t, e, article("t24cq", NFL, "League wires report signing", "The Miami Dolphins signed John Smith on November 30, 2026."))
	dp := e.Match(p, q)
	if dp.Decision != SameStory {
		t.Fatalf("shared primary dated event must be same_story, got %+v", dp)
	}
}

// TestT24MissingEssentialsWarnings pins AC-3: events missing essential
// attributes produce deterministic warnings; nothing is fabricated to fill
// the gap.
func TestT24MissingEssentialsWarnings(t *testing.T) {
	e := newEngine(t)

	t.Run("missing date", func(t *testing.T) {
		f := extract(t, e, article("t24md", NFL, "Dolphins sign John Smith", "The Miami Dolphins signed John Smith."))
		evs := findAction(f, "signed")
		if len(evs) != 1 {
			t.Fatalf("expected 1 signed event, got %d: %+v", len(evs), f.Events)
		}
		if evs[0].Date != nil || evs[0].EventDate != "" {
			t.Fatalf("undated event must not carry a fabricated date: %+v", evs[0])
		}
		if len(f.Warnings) != 1 || f.Warnings[0] != "signed event has no resolved date" {
			t.Fatalf("warnings = %v, want [signed event has no resolved date]", f.Warnings)
		}
	})

	t.Run("missing team", func(t *testing.T) {
		f := extract(t, e, article("t24mt", NCAA, "College football roundup", "John Smith declares for the NFL draft."))
		evs := findAction(f, "draft_declared")
		if len(evs) != 1 {
			t.Fatalf("expected 1 draft_declared event, got %d: %+v", len(evs), f.Events)
		}
		if evs[0].Team != "" {
			t.Fatalf("teamless event must not carry a fabricated team: %+v", evs[0])
		}
		if evs[0].Person == nil || evs[0].Person.Name != "John Smith" {
			t.Fatalf("person must still be resolved: %+v", evs[0].Person)
		}
		want := []string{
			"draft_declared event has no resolved team",
			"draft_declared event has no resolved date",
		}
		if !reflect.DeepEqual(f.Warnings, want) {
			t.Fatalf("warnings = %v, want %v", f.Warnings, want)
		}
	})

	t.Run("no validated person", func(t *testing.T) {
		f := extract(t, e, article("t24mp", NFL, "Dolphins make roster moves", "The Miami Dolphins signed New Orleans."))
		if len(f.Events) != 0 {
			t.Fatalf("no event may be emitted for an unvalidated person span: %+v", f.Events)
		}
		want := []string{
			"signed rule matched without a validated person; no event emitted",
			"no structured event extracted",
		}
		if !reflect.DeepEqual(f.Warnings, want) {
			t.Fatalf("warnings = %v, want %v", f.Warnings, want)
		}
	})
}

// TestT24DuplicateEvidenceMerging pins AC-4: dedup across repeated or
// reordered input keeps one event with both evidence entries and undamaged
// spans; repeated extraction is byte-identical.
func TestT24DuplicateEvidenceMerging(t *testing.T) {
	e := newEngine(t)
	a := article("t24dup", NFL, "Dolphins sign John Smith",
		"The Dolphins made a move. The Dolphins made a move. The Dolphins made a move. The Dolphins signed John Smith.")
	f := extract(t, e, a)
	if len(f.Events) != 1 {
		t.Fatalf("expected 1 event, got %d: %+v", len(f.Events), f.Events)
	}
	ev := f.Events[0]
	if !ev.Primary {
		t.Fatalf("headline match must make the merged event primary: %+v", ev)
	}
	if len(ev.Evidence) != 2 {
		t.Fatalf("merged event must keep title and content evidence, got %+v", ev.Evidence)
	}
	if ev.Evidence[0].Field != "title" || ev.Evidence[1].Field != "content" {
		t.Fatalf("evidence order must be title then content: %+v", ev.Evidence)
	}
	t24VerifySpans(t, f, map[string]string{"title": a.Title, "content": a.Content})

	again := extract(t, e, a)
	b1, err1 := json.Marshal(f)
	b2, err2 := json.Marshal(again)
	if err1 != nil || err2 != nil || !bytes.Equal(b1, b2) {
		t.Fatalf("repeated extraction must be byte-identical: %s vs %s", b1, b2)
	}
}

// TestT24StableOrdering pins AC-4: re-extraction of the same articles and
// clustering in a different article order produce the same spans, ordering
// and clusters.
func TestT24StableOrdering(t *testing.T) {
	e := newEngine(t)
	arts := []Article{
		article("t24s1", NFL, "Dolphins place two players on IR", "The Miami Dolphins placed wide receiver Malik Washington and safety Ronnie Harrison Jr. on injured reserve."),
		article("t24s2", NFL, "Dolphins make roster moves", "The Miami Dolphins placed safety Ronnie Harrison Jr. and wide receiver Malik Washington on injured reserve."),
		article("t24s3", NCAA, "Michigan QB John Smith enters the transfer portal", "John Smith enters the transfer portal after his time at Michigan."),
	}
	first := make([]Features, len(arts))
	second := make([]Features, len(arts))
	for i, a := range arts {
		first[i] = extract(t, e, a)
		second[i] = extract(t, e, a)
	}
	for i := range first {
		if !reflect.DeepEqual(first[i], second[i]) {
			t.Fatalf("re-extraction differs for %s:\n%+v\nvs\n%+v", arts[i].ID, first[i], second[i])
		}
		t24VerifySpans(t, first[i], map[string]string{"title": arts[i].Title, "content": arts[i].Content})
	}

	base := clusterIDs(e.Cluster(first))
	reversed := make([]Features, len(first))
	for i := range first {
		reversed[len(first)-1-i] = first[i]
	}
	if got := clusterIDs(e.Cluster(reversed)); !reflect.DeepEqual(got, base) {
		t.Fatalf("cluster order must be stable under input reordering: %v vs %v", got, base)
	}
	if d := e.Match(first[0], first[1]); d.Decision != SameStory {
		t.Fatalf("shared IR events must be same_story, got %+v", d)
	}
}

// TestT24DeterminismAndContext pins AC-6: competition context (cross-league)
// is preserved alongside spans, and extraction output is byte-stable.
func TestT24DeterminismAndContext(t *testing.T) {
	e := newEngine(t)
	a := article("t24ctx", UFL, "Miami Dolphins sign John Smith", "")
	f := extract(t, e, a)
	evs := findAction(f, "signed")
	if len(evs) != 1 {
		t.Fatalf("expected 1 cross-league signed event, got %d: %+v", len(evs), f.Events)
	}
	ev := evs[0]
	if ev.Competition != NFL || ev.ArticleCompetition != UFL || !ev.CrossLeague {
		t.Fatalf("competition context lost: competition=%s article=%s cross_league=%v", ev.Competition, ev.ArticleCompetition, ev.CrossLeague)
	}
	t24VerifySpans(t, f, map[string]string{"title": a.Title, "content": a.Content})

	b1, err1 := json.Marshal(f)
	f2 := extract(t, e, a)
	b2, err2 := json.Marshal(f2)
	if err1 != nil || err2 != nil || !bytes.Equal(b1, b2) {
		t.Fatalf("extraction must be byte-stable: %s vs %s", b1, b2)
	}
}
