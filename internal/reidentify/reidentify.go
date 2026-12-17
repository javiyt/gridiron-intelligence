// Package reidentify audits an evaluation corpus for re-identification risk.
//
// A corpus committed to a public repository makes a claim about the people it
// describes, and the claim is only worth anything if something checks it. The
// obvious check — a list of real players and coaches — is the wrong one, and
// this package exists partly to say why.
//
// # Why not a list of real names
//
// A blacklist rejects the names on it and is silent about every other name in
// the language. A corpus of ninety-six articles naming forty thousand real
// players would pass a list of forty. Worse, the repository must not carry a
// person catalogue at all: the library resolves clubs and rules from a
// committed catalogue precisely because those are finite and stable, and a
// people catalogue would be neither.
//
// So the audit uses the **complement**. The pseudonym pools in
// [scaledcorpus] are committed, finite and reviewable, the club and role
// catalogues are committed, and [vocabulary.txt] is a short list a person has
// read. A proper noun in a corpus that is none of those is a proper noun
// nobody accounted for, and it is flagged. That rejects every name the
// substitution could not have written, which is the property an audit needs.
//
// # What is checked
//
//   - [CodeResolvableURL] — every source URL must be non-resolvable, and no
//     article text may carry a URL, a host or an address.
//   - [CodePersonNotSynthetic] — every labelled person must be a name the
//     committed pools can compose.
//   - [CodeNameNotSynthetic] — every capitalised word in the text must be
//     accounted for by the catalogue, the pools or the vocabulary.
//   - [CodeBiographicalDetail] — a birthplace, a hometown or an origin
//     attached to a person. This one is not about names at all: a pseudonym
//     plus a real club plus a real birthplace can still find a real person,
//     and no amount of renaming fixes it.
//
// # What the audit cannot do
//
// It cannot tell whether a name that IS pool-shaped belonged to a real person,
// because the mapping is not stored and that is deliberate. It can only tell
// that the corpus writes names from a closed vocabulary. [DEIDENTIFICATION.md]
// records what that leaves open, corpus by corpus.
//
// The package performs no I/O. The corpus arrives as a value; the catalogue
// arrives as an argument.
package reidentify

import (
	_ "embed"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/evalcorpus"
	"github.com/javiyt/gridiron-intelligence/internal/scaledcorpus"
)

// Version is the audit's own version. A change to what it checks, or to the
// vocabulary it checks against, changes the findings a corpus produces, so a
// recorded result has to say which audit produced it.
const Version = "1"

// Finding codes. They are strings rather than an enum because a recorded
// report is read by people and diffed by machines, and a code that has to be
// renumbered is a code that gets renumbered by accident.
const (
	// CodeResolvableURL is a source URL that could be fetched, or text
	// carrying a host or an address.
	CodeResolvableURL = "url_resolvable"
	// CodePersonNotSynthetic is a labelled person the pseudonym pools cannot
	// have produced.
	CodePersonNotSynthetic = "person_not_synthetic"
	// CodeNameNotSynthetic is a proper noun in the text that neither the
	// catalogue, the pools nor the vocabulary accounts for.
	CodeNameNotSynthetic = "name_not_synthetic"
	// CodeBiographicalDetail is an origin or a hometown attached to a person
	// in the same article.
	CodeBiographicalDetail = "biographical_detail"
)

//go:embed vocabulary.txt
var vocabularyFile string

// Options configures an audit.
type Options struct {
	// Config supplies the club and role catalogue. The audit reads teams and
	// roles out of it rather than hard-coding either, so a club added to the
	// catalogue is accounted for everywhere at once.
	Config domain.Config

	// Known lists further proper nouns a caller vouches for, on top of the
	// catalogue, the pools and the embedded vocabulary. It is for a caller
	// auditing a corpus with material the repository does not carry.
	Known []string
}

// Finding is one thing the audit will not accept.
type Finding struct {
	Code    string `json:"code"`
	Article string `json:"article,omitempty"`
	Detail  string `json:"detail"`
}

// String renders a finding the way a recorded report holds it.
func (f Finding) String() string {
	if f.Article == "" {
		return f.Code + ": " + f.Detail
	}
	return f.Article + ": " + f.Code + ": " + f.Detail
}

// Report is the result of an audit.
type Report struct {
	Version  string    `json:"version"`
	Articles int       `json:"articles"`
	Persons  int       `json:"persons"`
	Findings []Finding `json:"findings"`
}

// OK reports whether the corpus passed.
func (r Report) OK() bool { return len(r.Findings) == 0 }

// String renders the report for a build log or a committed record.
func (r Report) String() string {
	if r.OK() {
		return fmt.Sprintf("reidentify v%s: %d articles, %d distinct persons, no findings",
			r.Version, r.Articles, r.Persons)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "reidentify v%s: %d articles, %d distinct persons, %d findings\n",
		r.Version, r.Articles, r.Persons, len(r.Findings))
	for _, f := range r.Findings {
		fmt.Fprintf(&b, "  %s\n", f)
	}
	return b.String()
}

// Audit runs every check over a corpus. It is a pure function of the corpus,
// the catalogue and the options: no filesystem, no clock, no globals beyond
// the embedded vocabulary.
func Audit(c evalcorpus.Corpus, opts Options) Report {
	vocab := loadVocabulary(vocabularyFile)
	for _, w := range opts.Known {
		if k := strings.TrimSpace(w); k != "" {
			vocab[k] = true
		}
	}
	known := mergedKnown(opts.Config, vocab)

	r := Report{Version: Version, Articles: len(c.Articles)}
	people := map[string]bool{}
	for _, a := range c.Articles {
		text := a.Title + "\n" + a.Content
		if f, ok := checkURL(a); ok {
			r.Findings = append(r.Findings, f)
		}
		for _, ev := range a.Annotation.Events {
			if ev.Person == "" {
				continue
			}
			people[ev.Person] = true
			if !scaledcorpus.IsPseudonym(ev.Person) {
				r.Findings = append(r.Findings, Finding{
					Code:    CodePersonNotSynthetic,
					Article: a.ID,
					Detail:  fmt.Sprintf("%q is not a name the pseudonym pools can compose", ev.Person),
				})
			}
		}
		for _, w := range unaccounted(text, known) {
			r.Findings = append(r.Findings, Finding{
				Code:    CodeNameNotSynthetic,
				Article: a.ID,
				Detail:  fmt.Sprintf("%q is not a club, a role, an award, a pseudonym or a listed word", w),
			})
		}
		if len(a.Annotation.Events) > 0 {
			if frag, ok := biographical(text); ok {
				r.Findings = append(r.Findings, Finding{
					Code:    CodeBiographicalDetail,
					Article: a.ID,
					Detail:  fmt.Sprintf("origin detail attached to a named person: %q", frag),
				})
			}
		}
	}
	r.Persons = len(people)
	sortFindings(r.Findings)
	return r
}

// sortFindings orders findings by article then code so that a recorded report
// diffs cleanly and two runs of the audit produce the same document.
func sortFindings(fs []Finding) {
	sort.SliceStable(fs, func(i, j int) bool {
		if fs[i].Article != fs[j].Article {
			return fs[i].Article < fs[j].Article
		}
		if fs[i].Code != fs[j].Code {
			return fs[i].Code < fs[j].Code
		}
		return fs[i].Detail < fs[j].Detail
	})
}

// mergedKnown is the closed vocabulary: catalogue clubs and roles, the
// pseudonym pools, and the listed words.
func mergedKnown(cfg domain.Config, vocab map[string]bool) map[string]bool {
	known := make(map[string]bool, len(vocab)+256)
	for w := range vocab {
		known[w] = true
	}
	add := func(s string) {
		for _, w := range strings.Fields(strings.ReplaceAll(s, "-", " ")) {
			if w = strings.Trim(w, ".,"); w != "" {
				known[w] = true
			}
		}
	}
	for _, t := range cfg.Teams {
		add(t.Name)
		for _, alias := range t.Aliases {
			add(alias)
		}
	}
	for _, role := range cfg.Roles {
		add(role)
	}
	return known
}

// capRun matches a run of capitalised words: a proper noun, a name, or the
// start of a sentence. Splitting on the run rather than on single words is
// what keeps "Toronto Argonauts" from being read as two unknowns.
//
// A single-letter initial inside the run is admitted, because a pseudonym is
// "<given> <initial>. <surname>" and the initial is what breaks the run in
// two. Without it every surname would be read as a word nobody accounted for,
// which is the loudest false positive this audit could have.
var capRun = regexp.MustCompile(`\b[A-Z][A-Za-z]*(?:[ '-]+(?:[A-Z]\.[ ']*)?[A-Z][A-Za-z]*)*`)

// unaccounted returns the capitalised words in text that the closed vocabulary
// does not cover. Sentence-initial capitals are not exempted: a real name is
// just as likely to start a sentence, and exempting them would hand the leak a
// free position.
func unaccounted(text string, known map[string]bool) []string {
	seen := map[string]bool{}
	var out []string
	for _, run := range capRun.FindAllString(text, -1) {
		fields := strings.Fields(run)
		// A pseudonym is accounted for as a whole even though its halves are
		// not words in any vocabulary, and it may sit at the END of a run:
		// "Quarterback Chaunette U. Rosenbwell" is one capitalised run, and
		// only its last three words are the name. Testing the longest
		// suffix that composes is what stops a role word in front of a
		// name from turning the whole name into three unknowns.
		inside := make([]bool, len(fields))
		for start := 0; start < len(fields); start++ {
			if !scaledcorpus.IsPseudonym(strings.Join(fields[start:], " ")) {
				continue
			}
			for i := start; i < len(fields); i++ {
				inside[i] = true
			}
			break
		}
		for i, w := range strings.Fields(strings.ReplaceAll(run, "-", " ")) {
			if i < len(inside) && inside[i] {
				continue
			}
			w = strings.Trim(w, ".")
			if w == "" || known[w] || seen[w] || scaledcorpus.IsPseudonym(w) {
				continue
			}
			// A capital that only capitalises an ordinary word is not a
			// name. "The" at the head of a sentence is written "the"
			// somewhere else in the same article; a name is not. This is
			// what keeps the vocabulary a list of names instead of a list
			// of English, and it costs nothing to check.
			if ordinary[w] || spelledOut(text, w) {
				continue
			}
			seen[w] = true
			out = append(out, w)
		}
	}
	sort.Strings(out)
	return out
}

// spelledOut reports whether w also occurs lower-cased as a whole word in the
// text. A word the writer used both ways is vocabulary; a word used only with
// a capital is a name.
func spelledOut(text, w string) bool {
	re := regexp.MustCompile(`(?i)\b` + regexp.QuoteMeta(w) + `\b`)
	found := re.FindAllStringIndex(strings.ToLower(text), -1)
	for _, loc := range found {
		if text[loc[0]:loc[1]] != w {
			return true
		}
	}
	return false
}

// ordinary lists function words that are never names. It is short and closed:
// if a word is not here and is not accounted for, the audit says so.
var ordinary = map[string]bool{
	"A": true, "An": true, "And": true, "As": true, "At": true, "But": true,
	"For": true, "From": true, "He": true, "Her": true, "His": true, "In": true,
	"It": true, "Of": true, "On": true, "Or": true, "She": true, "That": true,
	"The": true, "Their": true, "Them": true, "Then": true, "There": true,
	"These": true, "This": true, "Those": true, "Through": true, "To": true,
	"Was": true, "Were": true, "Will": true, "With": true,
}

// urlRE finds anything in prose that looks like it could be fetched or
// answered. It is deliberately over-eager: a false positive here costs a
// person a look, and a miss costs a resolvable link in a public repository.
//
// A bare domain counts. "espn.com" with no scheme is still a host someone can
// type, and requiring the scheme would let the leak hide behind the omission.
var urlRE = regexp.MustCompile(`(?i)\b(?:https?://|www\.)[^\s]+|\b[\w.+-]+@[\w-]+\.[\w.]+|\b[\w-]+(?:\.[\w-]+)*\.[a-z]{2,}\b`)

func checkURL(a evalcorpus.Article) (Finding, bool) {
	raw := strings.TrimSpace(a.Source.URL)
	if raw != "" {
		u, err := url.Parse(raw)
		if err != nil {
			return Finding{Code: CodeResolvableURL, Article: a.ID,
				Detail: fmt.Sprintf("source URL %q does not parse", raw)}, true
		}
		if host := u.Hostname(); !nonResolvable(host) {
			return Finding{Code: CodeResolvableURL, Article: a.ID,
				Detail: fmt.Sprintf("source URL host %q can resolve; use a reserved domain such as example.invalid", host)}, true
		}
		if u.User != nil || u.Port() != "" {
			return Finding{Code: CodeResolvableURL, Article: a.ID,
				Detail: "source URL carries credentials or a port"}, true
		}
	}
	if m := urlRE.FindString(a.Title + " " + a.Content); m != "" && !nonResolvable(m) {
		return Finding{Code: CodeResolvableURL, Article: a.ID,
			Detail: fmt.Sprintf("article text carries a fetchable reference: %q", m)}, true
	}
	return Finding{}, false
}

// reservedTLDs are the top-level domains RFC 6761 reserves so that they can
// never resolve. A host under one of them cannot be fetched, which is the
// whole requirement.
var reservedTLDs = []string{".invalid", ".test", ".localhost", ".example"}

func nonResolvable(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	for _, tld := range reservedTLDs {
		if strings.HasSuffix(host, tld) {
			return true
		}
	}
	return false
}

// biographicalRE matches the constructions that attach a place to a person.
// The pattern is narrow on purpose: it looks for origin wording followed by a
// capitalised place, and nothing else.
var biographicalRE = regexp.MustCompile(
	`(?i)\b(?:born in|born near|grew up (?:mostly |largely |mainly )?in|raised (?:mostly |largely |mainly )?in|native of|hails from|originally from|out of)\s+([A-Z][a-zA-Z]+)`)

// biographical returns the first origin clause in the text, if there is one.
func biographical(text string) (string, bool) {
	m := biographicalRE.FindString(text)
	if m == "" {
		return "", false
	}
	return strings.TrimSpace(m), true
}

// loadVocabulary parses the embedded vocabulary. It is unexported so that a
// test can audit a vocabulary of its own without touching the committed one.
func loadVocabulary(doc string) map[string]bool {
	v := map[string]bool{}
	for _, line := range strings.Split(doc, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		v[line] = true
	}
	return v
}

// Vocabulary is the embedded word list, exposed so a caller can report what
// the audit accepted without duplicating it.
func Vocabulary() []string {
	out := make([]string, 0, len(loadVocabulary(vocabularyFile)))
	for w := range loadVocabulary(vocabularyFile) {
		out = append(out, w)
	}
	sort.Strings(out)
	return out
}
