// Package retrieval implements the optional, bounded, deterministic
// statistical candidate-retrieval layer (ticket #27, ARCHITECTURE.md B7):
// uni/bi/trigram TF-IDF over an explicit immutable corpus snapshot, rare
// phrase retrieval and a pluggable bounded in-memory candidate index keyed
// on team, person, event (action) and time features. No database, no
// persistent or global state, no learned models.
//
// Retrieval is strictly a review-candidate signal: it narrows the pool the
// consumer compares with Match, and can never decide or create a match.
// The index is optional and caller-owned (boundary B7/B8 model): the
// runtime extraction and matching cores behave identically with it absent.
package retrieval

import (
	"errors"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
	"github.com/javiyt/gridiron-intelligence/internal/normalization"
)

// DefaultTopK is the retrieval cap used when both the per-call limit and
// Config.TopK are non-positive.
const DefaultTopK = 10

// rarePhraseBonusPer is the score bonus per rare phrase shared between the
// query and a candidate, and rarePhraseBonusCap is its ceiling (ticket #27:
// rare phrases are a bounded ranking signal, never a match signal).
const (
	rarePhraseBonusPer = 0.05
	rarePhraseBonusCap = 0.20
)

// ErrDuplicateCorpusID rejects a corpus snapshot whose documents do not
// carry unique, non-empty ids.
var ErrDuplicateCorpusID = errors.New("retrieval: duplicate or empty corpus document id")

// CorpusDocument is one document of an explicit corpus snapshot.
type CorpusDocument struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

// TermWeight is one weighted term of a TF-IDF vector: the term (a
// stop-worded unigram or a bigram/trigram phrase), its term frequency in
// the source text and its weight tf(idf).
type TermWeight struct {
	Term     string  `json:"term"`
	TermFreq int     `json:"term_freq"`
	Weight   float64 `json:"weight"`
}

// corpusDoc is one immutable document of a built Corpus.
type corpusDoc struct {
	ID    string
	grams map[string]bool
}

// Corpus is an explicit, immutable TF-IDF corpus snapshot (ticket #27).
// It is built once from a caller-supplied document set and never mutated:
// the same inputs always produce byte-identical statistics, independent of
// the input document order (documents are sorted by id at build).
//
// Documented weighting (ticket #27): the vector space is the documented
// text tokenization of internal/normalization (normalized Tokens;
// stop-worded unigrams plus raw bigrams/trigrams). Term frequency tf is
// the occurrence count of the term in the text; document frequency df is
// the number of corpus documents whose gram set contains the term; and
//
//	idf(t) = ln(1 + N / df(t))
//
// over the N corpus documents. A term's weight is tf(t,d) * idf(t); terms
// unseen in the corpus (df = 0) carry no idf and contribute zero weight,
// so unseen tokens never affect a score. Scores are cosine similarities of
// these vectors, bounded to [0,1]; a zero vector scores 0 against
// everything, including itself.
type Corpus struct {
	docs []corpusDoc // sorted by id
	df   map[string]int
	idf  map[string]float64
}

// NewCorpus builds an immutable corpus snapshot. It rejects empty or
// duplicate document ids; document text may be empty (an empty document
// contributes an empty vector).
func NewCorpus(docs []CorpusDocument) (Corpus, error) {
	seen := map[string]bool{}
	sorted := append([]CorpusDocument(nil), docs...)
	for _, d := range sorted {
		if d.ID == "" || seen[d.ID] {
			return Corpus{}, ErrDuplicateCorpusID
		}
		seen[d.ID] = true
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	c := Corpus{docs: make([]corpusDoc, 0, len(sorted)), df: map[string]int{}, idf: map[string]float64{}}
	for _, d := range sorted {
		g := normalization.TextGrams(d.Text)
		c.docs = append(c.docs, corpusDoc{ID: d.ID, grams: g})
		for t := range g {
			c.df[t]++
		}
	}
	n := float64(len(c.docs))
	for t, df := range c.df {
		c.idf[t] = math.Log(1 + n/float64(df))
	}
	return c, nil
}

// Len reports the number of documents in the snapshot.
func (c Corpus) Len() int { return len(c.docs) }

// freqs returns the term frequencies of one text in the corpus vector
// space, dropping terms unseen in the corpus (zero weight by definition).
func (c Corpus) freqs(text string) map[string]float64 {
	f := normalization.TextTermFreqs(text)
	out := make(map[string]float64, len(f))
	for t, n := range f {
		if idf, ok := c.idf[t]; ok {
			out[t] = float64(n) * idf
		}
	}
	return out
}

// TermWeights returns the TF-IDF vector of one text as terms sorted
// lexicographically by term, so the output is deterministic. Terms unseen
// in the corpus are omitted (zero weight).
func (c Corpus) TermWeights(text string) []TermWeight {
	f := normalization.TextTermFreqs(text)
	out := make([]TermWeight, 0, len(c.idf))
	for t, n := range f {
		if idf, ok := c.idf[t]; ok {
			out = append(out, TermWeight{Term: t, Weight: float64(n) * idf, TermFreq: n})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Term < out[j].Term })
	return out
}

// Score returns the cosine similarity of the TF-IDF vectors of two texts
// under this snapshot: bounded to [0,1], symmetric, and exactly 0 when
// either vector is zero (empty text, empty corpus or fully unseen terms).
// Accumulation runs over sorted term keys so the floating-point result is
// bit-identical regardless of map iteration order (ticket #27: the same
// inputs always produce the same numbers).
func (c Corpus) Score(query, text string) float64 {
	q, d := c.freqs(query), c.freqs(text)
	if len(q) == 0 || len(d) == 0 {
		return 0
	}
	if len(q) > len(d) {
		q, d = d, q
	}
	var dot, qn, dn float64
	for _, t := range sortedKeys(q) {
		w := q[t]
		qn += w * w
	}
	for _, t := range sortedKeys(d) {
		w := d[t]
		dn += w * w
		if qw, ok := q[t]; ok {
			dot += qw * w
		}
	}
	if qn == 0 || dn == 0 {
		return 0
	}
	return dot / math.Sqrt(qn*dn)
}

func sortedKeys(m map[string]float64) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// RarePhrases returns the multi-word phrases (bigrams and trigrams) of the
// snapshot whose document frequency is at most maxDocs, sorted
// lexicographically. maxDocs < 1 disables rare-phrase retrieval (nil).
// Rare phrases are a bounded retrieval signal only.
func (c Corpus) RarePhrases(maxDocs int) []string {
	if maxDocs < 1 {
		return nil
	}
	var out []string
	for t, df := range c.df {
		if df <= maxDocs && strings.Contains(t, " ") {
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out
}

// CandidateIndex is the pluggable bounded candidate-retrieval contract
// (ticket #27). Implementations are optional, caller-owned, in-memory and
// never perform I/O. Retrieved features are review candidates: the
// consumer must still run Match, and retrieval can never produce an
// automatic event match.
type CandidateIndex interface {
	// Add indexes one article's features. A re-Add of the same article id
	// replaces the previous entry.
	Add(f domain.Features)
	// Retrieve returns at most k ranked review candidates for f from the
	// indexed pool. k <= 0 uses the configured TopK (DefaultTopK when that
	// is also non-positive); k above the configured TopK is clamped to it.
	Retrieve(f domain.Features, k int) []domain.Features
	// Len reports the number of indexed entries.
	Len() int
}

// Config bounds a candidate index (ticket #27).
type Config struct {
	// Capacity is the maximum number of indexed entries; Capacity <= 0
	// disables the index (Add stores nothing, Retrieve returns nothing).
	Capacity int
	// TopK is the default retrieval cap; <= 0 means DefaultTopK.
	TopK int
	// WindowHours enables the time feature: candidates whose publication
	// day falls within ±WindowHours of the query's publication day (UTC)
	// are eligible via the day postings. <= 0 disables time keys.
	WindowHours int
	// RarePhraseMaxDocs enables the rare-phrase ranking bonus for phrases
	// with document frequency at most this value (0 disables the bonus).
	RarePhraseMaxDocs int
}

// entry is one indexed article with its structural keys and text vector.
type entry struct {
	f          domain.Features
	text       string
	grams      map[string]int
	teams      map[string]bool
	persons    map[string]bool
	actions    map[string]bool
	day        time.Time // UTC-truncated publication day
	insertedAt int       // insertion sequence, final deterministic tie-break
}

// bounded is the bounded reference CandidateIndex: in-memory postings on
// team, person, action and publication-day keys plus a TF-IDF corpus
// snapshot rebuilt deterministically from the current entries.
type bounded struct {
	cfg      Config
	entries  []*entry
	byTeam   map[string][]*entry
	byPerson map[string][]*entry
	byAction map[string][]*entry
	byDay    map[int64][]*entry
	corpus   Corpus
	rare     map[string]bool
	sequence int
}

// NewBounded returns the bounded reference candidate index. It holds no
// global state, performs no I/O and is safe for use by one owning consumer
// (the same single-owner contract as the other bounded components).
func NewBounded(cfg Config) CandidateIndex {
	return &bounded{
		cfg:      cfg,
		byTeam:   map[string][]*entry{},
		byPerson: map[string][]*entry{},
		byAction: map[string][]*entry{},
		byDay:    map[int64][]*entry{},
		rare:     map[string]bool{},
	}
}

// articleText is the indexed text of one article: title, description and
// content in the documented order.
func articleText(f domain.Features) string {
	return f.Article.Title + " " + f.Article.Description + " " + f.Article.Content
}

// newEntry derives the structural keys of one article.
func newEntry(f domain.Features, seq int) *entry {
	e := &entry{
		f:          f,
		text:       articleText(f),
		grams:      normalization.TextTermFreqs(articleText(f)),
		teams:      map[string]bool{},
		persons:    map[string]bool{},
		actions:    map[string]bool{},
		day:        f.Article.PublishedAt.UTC().Truncate(24 * time.Hour),
		insertedAt: seq,
	}
	for _, t := range f.Teams {
		e.teams[t] = true
	}
	for _, ev := range f.Events {
		if ev.Team != "" {
			e.teams[ev.Team] = true
		}
		if ev.Person != nil && ev.Person.Key != "" {
			e.persons[ev.Person.Key] = true
		}
		if ev.Action != "" {
			e.actions[ev.Action] = true
		}
	}
	return e
}

func (ix *bounded) addToPostings(e *entry) {
	for t := range e.teams {
		ix.byTeam[t] = append(ix.byTeam[t], e)
	}
	for p := range e.persons {
		ix.byPerson[p] = append(ix.byPerson[p], e)
	}
	for a := range e.actions {
		ix.byAction[a] = append(ix.byAction[a], e)
	}
	ix.byDay[e.day.Unix()] = append(ix.byDay[e.day.Unix()], e)
}

// rebuild recomputes postings, the corpus snapshot and the rare-phrase set
// from the current entry list. It is called after every mutation and is a
// pure function of the entry set and insertion sequence, so results never
// depend on map iteration order.
func (ix *bounded) rebuild() {
	ix.byTeam = map[string][]*entry{}
	ix.byPerson = map[string][]*entry{}
	ix.byAction = map[string][]*entry{}
	ix.byDay = map[int64][]*entry{}
	for _, e := range ix.entries {
		ix.addToPostings(e)
	}
	docs := make([]CorpusDocument, 0, len(ix.entries))
	for _, e := range ix.entries {
		docs = append(docs, CorpusDocument{ID: e.f.Article.ID, Text: e.text})
	}
	c, err := NewCorpus(docs) // ids are unique: Add replaces duplicates
	if err != nil {
		c = Corpus{}
	}
	ix.corpus = c
	ix.rare = map[string]bool{}
	for _, p := range c.RarePhrases(ix.cfg.RarePhraseMaxDocs) {
		ix.rare[p] = true
	}
}

// Add implements CandidateIndex.Add.
func (ix *bounded) Add(f domain.Features) {
	if ix.cfg.Capacity <= 0 {
		return
	}
	// Replace an existing entry with the same article id (deterministic:
	// the entry set is a function of the last write per id).
	for i, e := range ix.entries {
		if e.f.Article.ID == f.Article.ID {
			ix.entries = append(ix.entries[:i], ix.entries[i+1:]...)
			break
		}
	}
	e := newEntry(f, ix.sequence)
	ix.sequence++
	ix.entries = append(ix.entries, e)
	// Deterministic eviction: lowest (PublishedAt, article id, insertion
	// sequence) is removed until within capacity.
	for len(ix.entries) > ix.cfg.Capacity {
		victim := 0
		for i := 1; i < len(ix.entries); i++ {
			a, b := ix.entries[i], ix.entries[victim]
			if a.f.Article.PublishedAt.Before(b.f.Article.PublishedAt) ||
				(a.f.Article.PublishedAt.Equal(b.f.Article.PublishedAt) &&
					(a.f.Article.ID < b.f.Article.ID ||
						(a.f.Article.ID == b.f.Article.ID && a.insertedAt < b.insertedAt))) {
				victim = i
			}
		}
		ix.entries = append(ix.entries[:victim], ix.entries[victim+1:]...)
	}
	ix.rebuild()
}

// Len implements CandidateIndex.Len.
func (ix *bounded) Len() int { return len(ix.entries) }

// pool unions the postings touched by the query's structural keys: teams,
// person keys, actions and (when enabled) publication days within the
// configured window. Entries outside the query's competition are excluded:
// competition context is mandatory (ARCHITECTURE.md A1). A query without
// any structural key and without time keys retrieves nothing (deterministic
// abstention).
func (ix *bounded) pool(f domain.Features) []*entry {
	seen := map[*entry]bool{}
	var out []*entry
	add := func(list []*entry) {
		for _, e := range list {
			if !seen[e] && e.f.Article.Competition == f.Article.Competition {
				seen[e] = true
				out = append(out, e)
			}
		}
	}
	addKeys := func(m map[string][]*entry, keys map[string]bool) {
		for k := range keys {
			add(m[k])
		}
	}
	teams := map[string]bool{}
	for _, t := range f.Teams {
		teams[t] = true
	}
	persons := map[string]bool{}
	actions := map[string]bool{}
	for _, ev := range f.Events {
		if ev.Team != "" {
			teams[ev.Team] = true
		}
		if ev.Person != nil && ev.Person.Key != "" {
			persons[ev.Person.Key] = true
		}
		if ev.Action != "" {
			actions[ev.Action] = true
		}
	}
	addKeys(ix.byTeam, teams)
	addKeys(ix.byPerson, persons)
	addKeys(ix.byAction, actions)
	if ix.cfg.WindowHours > 0 {
		q := f.Article.PublishedAt
		start := q.Add(-time.Duration(ix.cfg.WindowHours) * time.Hour).UTC().Truncate(24 * time.Hour)
		end := q.Add(time.Duration(ix.cfg.WindowHours) * time.Hour).UTC().Truncate(24 * time.Hour)
		for d := start; !d.After(end); d = d.Add(24 * time.Hour) {
			add(ix.byDay[d.Unix()])
		}
	}
	return out
}

// scored is one ranked candidate.
type scored struct {
	e       *entry
	score   float64
	overlap int // shared structural keys, tie-break before id
}

// Retrieve implements CandidateIndex.Retrieve: bounded top-K ranked review
// candidates. Ranking is deterministic: TF-IDF cosine plus the capped rare
// phrase bonus, then shared structural keys, then article id ascending.
func (ix *bounded) Retrieve(f domain.Features, k int) []domain.Features {
	if ix.cfg.Capacity <= 0 || len(ix.entries) == 0 {
		return nil
	}
	limit := k
	if limit <= 0 {
		limit = ix.cfg.TopK
	}
	if limit <= 0 {
		limit = DefaultTopK
	}
	qgram := ix.corpus.freqs(articleText(f))
	qteams := map[string]bool{}
	for _, t := range f.Teams {
		qteams[t] = true
	}
	qpersons := map[string]bool{}
	qactions := map[string]bool{}
	for _, ev := range f.Events {
		if ev.Person != nil && ev.Person.Key != "" {
			qpersons[ev.Person.Key] = true
		}
		if ev.Action != "" {
			qactions[ev.Action] = true
		}
	}
	var ranked []scored
	for _, e := range ix.pool(f) {
		if e.f.Article.ID == f.Article.ID {
			continue
		}
		score := ix.corpus.Score(articleText(f), e.text)
		if ix.cfg.RarePhraseMaxDocs > 0 {
			bonus := 0.0
			for t := range qgram {
				if ix.rare[t] && e.grams[t] > 0 {
					bonus += rarePhraseBonusPer
				}
			}
			if bonus > rarePhraseBonusCap {
				bonus = rarePhraseBonusCap
			}
			score += bonus
		}
		overlap := 0
		for t := range qteams {
			if e.teams[t] {
				overlap++
			}
		}
		for p := range qpersons {
			if e.persons[p] {
				overlap++
			}
		}
		for a := range qactions {
			if e.actions[a] {
				overlap++
			}
		}
		ranked = append(ranked, scored{e: e, score: score, overlap: overlap})
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		a, b := ranked[i], ranked[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if a.overlap != b.overlap {
			return a.overlap > b.overlap
		}
		return a.e.f.Article.ID < b.e.f.Article.ID
	})
	if limit > len(ranked) {
		limit = len(ranked)
	}
	if limit == 0 {
		return nil
	}
	out := make([]domain.Features, 0, limit)
	for _, r := range ranked[:limit] {
		out = append(out, r.e.f)
	}
	return out
}
