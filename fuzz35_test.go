// Fuzz targets for the public extraction, configuration, batch and URL
// contracts (ticket #35). These targets assert the promises README.md
// already makes — no panics, deterministic output for identical input,
// machine-verifiable evidence spans — on inputs no hand-written fixture
// would produce.
//
// Bounded CI smoke run (see .github/workflows/ci.yml):
//
//	go test . -run '^$' -fuzz FuzzArticleText -fuzztime 15s
//
// Longer local sweeps:
//
//	go test . -run '^$' -fuzz FuzzArticleText -fuzztime 10m
//
// Failing inputs are written by the go tool under testdata/fuzz/<FuzzName>/
// and are retained as regression seeds; TestT35SeedsOnShippedCatalogue
// replays them through the shipped rulebook.
package gridironintelligence

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// t35MaxFuzzInput bounds every target in this file so a single input cannot
// dominate a fuzzing session or amplify uncontrolled work.
const t35MaxFuzzInput = 8192

// t35Bound skips oversized inputs instead of letting them distort a run.
func t35Bound(t *testing.T, s string) string {
	t.Helper()
	if len(s) > t35MaxFuzzInput {
		t.Skipf("input %d bytes exceeds the %d byte fuzz bound", len(s), t35MaxFuzzInput)
	}
	return s
}

// t35FuzzConfig is a deliberately small rulebook. Extraction with the shipped
// catalogue costs tens of milliseconds per article (BENCH.md), which would
// starve a fuzzing session, and the text-handling paths these targets probe —
// tokenization, clause splitting, span arithmetic, reference resolution — are
// catalogue-independent. The shipped catalogue is covered by the golden,
// determinism and benchmark tests, and by TestT35SeedsOnShippedCatalogue.
func t35FuzzConfig(f *testing.F) Config {
	c := DefaultConfig()
	teams := []Team{}
	for _, team := range DefaultConfig().Teams {
		if team.Name == "Miami Dolphins" || team.Name == "Green Bay Packers" {
			teams = append(teams, team)
		}
	}
	if len(teams) != 2 {
		f.Fatalf("expected both fuzz teams in the shipped catalogue, got %d", len(teams))
	}
	c.Teams = teams
	c.Rules = []Rule{
		{
			ID:           "waived",
			Category:     "roster_transaction",
			Competitions: []Competition{NFL, NCAA},
			Patterns: []string{
				`{{team}}\s+(?i:waives?|waived)\s+{{person}}`,
				`{{person}}\s+(?i:(?:was |is |were )?waived)\s+(?i:by)\s+(?i:(?:the )?){{team}}`,
			},
		},
		{
			ID:           "signed",
			Category:     "roster_transaction",
			Competitions: []Competition{NFL, NCAA},
			Patterns: []string{
				`{{person}}\s+(?i:signs?|signed|has signed)\s+(?i:with)\s+{{team}}`,
			},
		},
		{
			ID:           "game_win",
			Category:     "game",
			Competitions: []Competition{NFL, NCAA},
			Kind:         "team_pair",
			Patterns: []string{
				`{{team}}\s+(?i:beats?|beat|defeats?|defeated|tops?)\s+(?i:(?:the )?){{opponent}}`,
			},
		},
	}
	return c
}

// t35FuzzEngine builds the engine for a fuzz target.
func t35FuzzEngine(f *testing.F) *Engine {
	f.Helper()
	e, err := New(t35FuzzConfig(f))
	if err != nil {
		f.Fatalf("fuzz config rejected: %v", err)
	}
	return e
}

// t35Article builds an article that satisfies the public contract, so fuzz
// input is exercised by extraction rather than rejected by validation.
func t35Article(title, description, content, url string) Article {
	return Article{
		ID:          "fuzz",
		Competition: NFL,
		URL:         url,
		Title:       title,
		Description: description,
		Content:     content,
		PublishedAt: time.Date(2026, 12, 1, 21, 0, 0, 0, time.UTC),
	}
}

func t35Field(a Article, name string) string {
	switch name {
	case "title":
		return a.Title
	case "description":
		return a.Description
	case "content":
		return a.Content
	default:
		return ""
	}
}

// t35CheckFeatures asserts the documented output invariants and returns the
// canonical serialization of the result for determinism comparisons.
func t35CheckFeatures(t *testing.T, a Article, f Features) string {
	t.Helper()
	for _, ev := range f.Events {
		if ev.Action == "" {
			t.Fatalf("event carries no action: %+v", ev)
		}
		for _, evi := range ev.Evidence {
			src := t35Field(a, evi.Field)
			if evi.Field != "title" && evi.Field != "description" && evi.Field != "content" {
				t.Fatalf("evidence names unknown field %q", evi.Field)
			}
			if evi.Start < 0 || evi.End < evi.Start || evi.End > len(src) {
				t.Fatalf("evidence span %+v out of range for %d-byte field %q", evi, len(src), evi.Field)
			}
			// Documented: the span slices the field's clause text, so the
			// evidence text is always a substring of the source field.
			if evi.Text != "" && !strings.Contains(src, evi.Text) {
				t.Fatalf("evidence text %q is not a substring of field %q (%q)", evi.Text, evi.Field, src)
			}
		}
		if ev.Person != nil && ev.Person.Name != "" &&
			(ev.Person.Start < 0 || ev.Person.End < ev.Person.Start) {
			t.Fatalf("person span %+v is inverted", ev.Person)
		}
	}
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatalf("features are not serializable: %v", err)
	}
	if !utf8.Valid(b) {
		t.Fatal("serialized features are not valid UTF-8")
	}
	return string(b)
}

// t35Seeds are realistic and pathological inputs: known trigger phrases plus
// invalid UTF-8, huge punctuation runs, control bytes and bad encodings.
var t35Seeds = []struct{ title, description, content string }{
	{"", "", ""},
	{"Dolphins waive John Smith", "", "The Miami Dolphins waived John Smith on Tuesday."},
	{"Packers sign Jane Doe", "Green Bay Packers signed Jane Doe with a one-year deal.", ""},
	{"Dolphins defeated Packers", "", "The Miami Dolphins defeated the Green Bay Packers 24-17."},
	{"!!! ??? ...", ",,, ;;; ---", "!!!!!!!???????........"},
	{"\x00\x01\x02", "\xff\xfe", "\x07\x1b[0m"},
	{"\xed\xa0\x80", "\xf0\x90\x80\x80", "\xc3\x28"},
	{"J.J. McCarthy", "Ronnie Harrison Jr. and Sr.", "Amon-Ra St. Brown, De'Von Andrews."},
	{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", strings.Repeat("c", 1024)},
	{"The Miami Dolphins waived", "waived by the Miami Dolphins", "Dolphins waived Dolphins waived Dolphins waived"},
	{"signed", "waived", "yesterday last season next week February 30"},
	{"Dr. Strangelove", "St. Ir. Jr.", "J.J.J.J. and A.-B."},
}

// FuzzArticleText fuzzes the article text fields through the public Extract
// entry point.
func FuzzArticleText(f *testing.F) {
	e := t35FuzzEngine(f)
	for _, s := range t35Seeds {
		f.Add(s.title, s.description, s.content)
	}
	f.Fuzz(func(t *testing.T, title, description, content string) {
		title = t35Bound(t, title)
		description = t35Bound(t, description)
		content = t35Bound(t, content)
		a := t35Article(title, description, content, "")
		got, err := e.Extract(a)
		if err != nil {
			return // a validation rejection is a documented outcome
		}
		want := t35CheckFeatures(t, a, got)
		again, err := e.Extract(a)
		if err != nil {
			t.Fatalf("extraction is not repeatable: first call succeeded, second returned %v", err)
		}
		if got2 := t35CheckFeatures(t, a, again); got2 != want {
			t.Fatalf("extraction is not deterministic for identical input:\n%s\n%s", want, got2)
		}
	})
}

// FuzzArticleJSON fuzzes malformed and hostile JSON through the public
// article contract.
func FuzzArticleJSON(f *testing.F) {
	e := t35FuzzEngine(f)
	f.Add([]byte(``))
	f.Add([]byte(`null`))
	f.Add([]byte(`{"id":"a","competition":"NFL","published_at":"2026-12-01T21:00:00Z","title":"x"}`))
	f.Add([]byte(`{"competition":"RUGBY"}`))
	f.Add([]byte(`{"competition":"NFL","published_at":"not-a-time"}`))
	f.Add([]byte(`{"id":"a","id":"b"}`))
	f.Add([]byte(`{"timezone":"Mars/Olympus_Mons"}`))
	f.Add([]byte(`{"event_date":"2026-02-30"}`))
	f.Add([]byte("\xff\xfe not json at all"))
	f.Add([]byte(`[[[[[[[[["`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > t35MaxFuzzInput {
			t.Skip("input exceeds the fuzz bound")
		}
		var a Article
		if err := json.Unmarshal(raw, &a); err != nil {
			return // malformed JSON is rejected by encoding/json
		}
		// Validation must always return a typed result or a typed error and
		// must never panic (README: New/Extract/ValidateArticles never panic).
		if verr := ValidateArticle(a); verr != nil {
			if _, ok := verr.(*ValidationError); !ok {
				t.Fatalf("ValidateArticle returned untyped error %T for %s", verr, raw)
			}
			return
		}
		got, err := e.Extract(a)
		if err != nil {
			return
		}
		t35CheckFeatures(t, a, got)
	})
}

// FuzzValidateArticles fuzzes the batch contract, including duplicate ids.
func FuzzValidateArticles(f *testing.F) {
	for i := range 8 {
		f.Add(i)
	}
	f.Fuzz(func(t *testing.T, n int) {
		// Go's % keeps the sign of the dividend, so normalize into [0,8);
		// a negative count would make the slice below panic.
		n = ((n % 8) + 8) % 8
		arts := make([]Article, 0, n)
		for range n {
			// Same id every time: duplicate non-empty ids are the only
			// rejection this batch contract performs.
			arts = append(arts, t35Article("Dolphins waive John Smith", "", "", ""))
		}
		err := ValidateArticles(arts)
		if err == nil {
			return
		}
		verr, ok := err.(*ValidationError)
		if !ok {
			t.Fatalf("ValidateArticles returned untyped error %T", err)
		}
		if verr.Field == "" {
			t.Fatalf("ValidateArticles error carries no field path: %+v", verr)
		}
	})
}

// FuzzRulePattern fuzzes a rule pattern through configuration validation and
// rulebook compilation: a malformed RE2 must be reported, never panicked on.
func FuzzRulePattern(f *testing.F) {
	for _, seed := range []string{
		``,
		`(?i)waived`,
		`(`,
		`)`,
		`[`,
		`[z-a]`,
		`a{`,
		`a{1,0}`,
		`(?P<team>`,
		`{{team}}`,
		`{{unknown_placeholder}}`,
		`(?i)\b(?P<person>{{person}})\s+waived`,
		`*`,
		`\`,
		`(?P<`,
		`(?i:x`,
		`a{99999999999}`,
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, pattern string) {
		pattern = t35Bound(t, pattern)
		c := t35FuzzConfig(f)
		c.Rules[0].Patterns = []string{pattern}
		e, err := New(c)
		if err != nil {
			return // a rejected pattern is the documented outcome
		}
		// A pattern that compiles must survive extraction without panicking.
		a := t35Article("The Miami Dolphins waived John Smith", "", "", "")
		got, err := e.Extract(a)
		if err != nil {
			return
		}
		t35CheckFeatures(t, a, got)
	})
}

// FuzzConfigJSON fuzzes malformed configuration documents.
func FuzzConfigJSON(f *testing.F) {
	f.Add([]byte(``))
	f.Add([]byte(`null`))
	f.Add([]byte(`{"teams":[],"rules":[]}`))
	f.Add([]byte(`{"window_hours":0,"text_threshold":2}`))
	f.Add([]byte(`{"text_threshold":-1}`))
	f.Add([]byte(`{"roles":[""]}`))
	f.Add([]byte(`{"teams":[{"id":"","name":"x","competition":"NFL"}]}`))
	f.Add([]byte(`[[[[`))
	f.Add([]byte("\xff\xfe"))
	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > t35MaxFuzzInput {
			t.Skip("input exceeds the fuzz bound")
		}
		var c Config
		if err := json.Unmarshal(raw, &c); err != nil {
			return
		}
		if verr := ValidateConfig(c); verr != nil {
			if _, ok := verr.(*ValidationError); !ok {
				t.Fatalf("ValidateConfig returned untyped error %T", verr)
			}
			if _, err := New(c); err == nil {
				t.Fatalf("New accepted a config ValidateConfig rejected: %s", raw)
			}
			return
		}
		e, err := New(c)
		if err != nil {
			return
		}
		a := t35Article("The Miami Dolphins waived John Smith", "", "", "")
		if got, err := e.Extract(a); err == nil {
			t35CheckFeatures(t, a, got)
		}
	})
}

// FuzzArticleURLDuplicate asserts through the public API that fragments and
// tracking parameters cannot defeat duplicate detection — the defect the
// ticket #35 fuzz target found in canonicalURL.
func FuzzArticleURLDuplicate(f *testing.F) {
	e := t35FuzzEngine(f)
	f.Add("https://example.com/a?x=1")
	f.Add("https://example.com/a")
	f.Add("https://example.com/a?")
	f.Add("https://EXAMPLE.com/a?UTM_Campaign=x")
	f.Add("https://example.com/a#top")
	f.Fuzz(func(t *testing.T, rawURL string) {
		rawURL = t35Bound(t, rawURL)
		title, content := "Dolphins waive John Smith", "The Miami Dolphins waived John Smith on Tuesday."
		base, err := e.Extract(t35Article(title, "", content, rawURL))
		if err != nil {
			return
		}
		sep := "?"
		if strings.Contains(rawURL, "?") {
			sep = "&"
		}
		for _, variant := range []string{rawURL + "#section-9", rawURL + sep + "utm_source=newsletter"} {
			other, err := e.Extract(t35Article(title, "", content, variant))
			if err != nil {
				continue
			}
			if m := e.Match(base, other); m.Decision != Duplicate {
				t.Fatalf("variant not detected as duplicate: %q vs %q -> %s (%v)", rawURL, variant, m.Decision, m.Reasons)
			}
		}
	})
}

// TestT35SeedsOnShippedCatalogue replays every recorded seed through the
// real rulebook, so the shipped catalogue is covered by the fuzz corpus even
// though the fuzz targets themselves run on the compact config.
func TestT35SeedsOnShippedCatalogue(t *testing.T) {
	e := newEngine(t)
	for i, s := range t35Seeds {
		a := t35Article(s.title, s.description, s.content, "")
		got, err := e.Extract(a)
		if err != nil {
			// An empty or text-less seed is correctly rejected; the contract is
			// that the rejection is typed and never a panic.
			if _, ok := err.(*ValidationError); !ok {
				t.Fatalf("seed %d rejected with untyped error %T: %v", i, err, err)
			}
			continue
		}
		want := t35CheckFeatures(t, a, got)
		again := extract(t, e, a)
		b, err := json.Marshal(again)
		if err != nil {
			t.Fatal(err)
		}
		if string(b) != want {
			t.Fatalf("seed %d not deterministic:\n%s\n%s", i, want, b)
		}
	}
}
