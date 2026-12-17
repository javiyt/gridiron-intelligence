// Package scaledcorpus builds the scaled evaluation corpus from a news-store
// snapshot.
//
// It is build-time tooling, not library machinery: nothing in the runtime
// core imports it, and it performs no I/O of its own. The caller loads the
// snapshot and the rewritten text, and this package turns them into a
// validated evalcorpus with deterministic pseudonyms.
//
// Two decisions shape the design.
//
// First, team identities stay real. The library resolves article text
// against internal/catalog, so a corpus whose teams are invented would
// resolve nothing and its precision and recall would be meaningless. Team
// names are public facts and are the vocabulary under test; they are the one
// thing that must not be renamed.
//
// Second, people are renamed, and the rename is a pure function of a seed
// and the normalized name. The same person therefore keeps the same
// pseudonym in every article of the corpus, which is what lets the corpus
// test cross-article consistency at all. The mapping is not stored: it is
// recomputed, and CheckInjective fails the build if two distinct real names
// ever collide onto one pseudonym.
package scaledcorpus

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/javiyt/gridiron-intelligence/internal/domain"
)

// Version names the shape of the generated corpus document.
const Version = "1"

// League maps a news-store competition label onto the competition the
// library requires. The store subdivides college football into ncaa-fbs and
// ncaa-fcs; the library has one NCAA competition, so both fold onto it.
// An unknown label is an error rather than a guess: the library never
// infers competition context, and neither does the generator.
func League(storeLeague string) (domain.Competition, bool) {
	switch strings.ToLower(strings.TrimSpace(storeLeague)) {
	case "nfl":
		return domain.NFL, true
	case "ncaa", "ncaa-fbs", "ncaa-fcs":
		return domain.NCAA, true
	case "cfl":
		return domain.CFL, true
	case "ufl":
		return domain.UFL, true
	default:
		return "", false
	}
}

// ---------------------------------------------------------------------------
// Pseudonyms
// ---------------------------------------------------------------------------

// The synthetic name pools are composed rather than listed: a head joined to
// a tail yields hundreds of plausible names from a few dozen literals, and
// no two combinations can collide by construction. They are fixed literals,
// not generated at run time, so the pool is part of the reproducibility
// contract -- changing it changes every pseudonym in the corpus.
var (
	t94FirstHead = []string{
		"Har", "Glad", "Ver", "Luc", "Ern", "Dor", "Clif", "Marj", "Wall", "Bea",
		"Lest", "Eun", "Milt", "Thel", "Cec", "Ram", "Dua", "Yv", "Ros", "Op",
		"Vau", "Imo", "Blai", "Cor", "Emm", "Leol", "Gay", "Mau", "Hers", "Zon",
		"Iv", "Ker", "Lyl", "Oma", "Perc", "Call", "Rex", "Et", "Chaun", "Adel",
		"Ferd", "Max", "Ott", "Rub", "Vern", "Sud", "Wen", "Merr", "Abn", "Sel",
		"Bur", "Vid", "Clet", "Del", "Elto", "Genev", "Homer", "Alv", "Beth", "Judd",
		"Kirk", "LaV", "Ov", "Ryd", "Sher", "Tal", "Urs", "Ves", "Wan", "Aub",
		"Bert", "Cary", "Don", "Eldo", "Floss", "Hazel", "Iz", "Kolt", "Loma", "Minn",
		"Orlo", "Parn", "Rhe", "Stef", "Ulric", "Von", "Win", "Xan", "Yol", "Zol",
		"Am", "Brog", "Cey", "Dru", "Eli", "Far", "Gian", "Hal", "Isa", "Kann",
		"Land", "Mak", "Os", "Pay", "Sang", "Tie", "Uly", "Viol", "Wale", "Xzav",
	}
	t94FirstTail = []string{
		"old", "ys", "ence", "ie", "nest", "oth", "ord", "orie", "ace", "ice",
		"al", "ette",
	}
	t94LastStem = []string{
		"Quim", "Tark", "Bellw", "Crump", "Hollow", "Pett", "Whit", "Kestl", "Dobb", "Fen",
		"Grimsh", "Holly", "Ivan", "Jarm", "Laid", "Mowbr", "Nunn", "Ostrand", "Pyle", "Radcl",
		"Stroud", "Thistl", "Under", "Vanc", "Wexl", "Yarb", "Zink", "Ashb", "Brack", "Cadle",
		"Dunk", "Ever", "Fenn", "Gathr", "Harg", "Inab", "Joll", "Kirken", "Lark", "Math",
		"Nesb", "Overst", "Pridd", "Reth", "Shoem", "Traw", "Utley", "Voss", "Weth", "Yeast",
		"Ziemb", "Acker", "Bickel", "Cinn", "Deav", "Eccles", "Fogg", "Gidden", "Hearth", "Izat",
		"Krumm", "Lester", "Mould", "Nodine", "Ockerm", "Pfau", "Queal", "Rohrer", "Sargen", "Tuttle",
		"Ulmer", "Vandeg", "Winship", "Yearg", "Zepp", "Alder", "Bjorn", "Cav", "Deason", "Eshelm",
		"Fosset", "Gliss", "Havem", "Imes", "Jarnag", "Kindig", "Lindav", "Macumb", "Pender", "Quint",
		"Rosenb", "Sanderl", "Troscl", "Ulibel", "Villal", "Westl", "Yearw", "Zufelt", "Batter", "Cleft",
	}
	t94LastTail = []string{
		"by", "ton", "well", "ham", "wood", "field", "man", "shire", "bury", "ford",
		"land", "worth", "ridge", "mont",
	}
)

// poolIndex maps a hash draw into a pool index. The conversion is done here
// rather than at each call site because a raw uint64 drawn from a hash does
// not fit an int on a 32-bit platform.
func poolIndex(draw uint64, size int) int {
	if size <= 0 {
		return 0
	}
	// The result of the modulo is strictly less than size, which is already an
	// int, so it cannot overflow. The analyser cannot see that across the
	// uint64 round trip.
	return int(draw % uint64(size)) // #nosec G115 -- bounded by the modulo below an int
}

// FirstPseudonym composes a synthetic given name. Exported so the uniqueness
// of the pools can be asserted by test.
func FirstPseudonym(i int) string {
	n := len(t94FirstHead) * len(t94FirstTail)
	i = ((i % n) + n) % n
	return t94FirstHead[i%len(t94FirstHead)] + t94FirstTail[i/len(t94FirstHead)]
}

// LastPseudonym composes a synthetic surname.
func LastPseudonym(i int) string {
	n := len(t94LastStem) * len(t94LastTail)
	i = ((i % n) + n) % n
	return t94LastStem[i%len(t94LastStem)] + t94LastTail[i/len(t94LastStem)]
}

// PoolSize is the number of distinct synthetic full names, which is the size
// of the space CheckInjective is sampling from.
func PoolSize() int {
	nf := len(t94FirstHead) * len(t94FirstTail)
	nl := len(t94LastStem) * len(t94LastTail)
	return nf * nl * len(t94MiddleInitials)
}

// t94MiddleInitials widens the pseudonym space so that two distinct real
// names rarely collide. Middle initials are ordinary in sports writing, so
// the extra component does not look synthetic.
var t94MiddleInitials = "ABCDEFGHIJKLMNOPRSTUVWY"

// Pseudonym derives synthetic person names from real ones.
//
// For is a pure function: it depends only on the seed and the name, never on
// the order names are seen, the size of the corpus or the clock. That is
// what makes a person keep one pseudonym across every article.
type Pseudonym struct{ seed string }

// NewPseudonym returns a Pseudonym keyed by seed. The seed is part of the
// corpus document, so changing it changes every pseudonym.
func NewPseudonym(seed string) *Pseudonym { return &Pseudonym{seed: seed} }

// Seed is the key this Pseudonym was built with.
func (p *Pseudonym) Seed() string { return p.seed }

// Normalize collapses the surface forms of a name so that "brian harelimana"
// and "Brian Harelimana" are the same person. Titles in the store are
// lower-cased, so this is not cosmetic.
func Normalize(name string) string {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(name)))
	for i, f := range fields {
		fields[i] = strings.Trim(f, ".,-")
	}
	return strings.Join(fields, " ")
}

// SlugForm converts a news-store team slug into the space-separated form the
// catalogue uses.
//
// The store keys teams by hyphenated slug ("toronto-argonauts") while the
// catalogue spells them with spaces ("Toronto Argonauts"), so a slug has to
// be reshaped before it can be matched. This is deliberately separate from
// Normalize, which serves person names: there a hyphen is part of the name
// ("Thompson-Robinson") and must survive.
func SlugForm(slug string) string {
	spaced := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(slug)), "-", " ")
	return strings.Join(strings.Fields(spaced), " ")
}

// For returns the synthetic name for a real one.
//
// Three independent draws from one hash keep the components uncorrelated: a
// single wide value would make first, middle and last move together, which
// shrinks the effective space and shows up as a cluster of near-identical
// pseudonyms.
func (p *Pseudonym) For(name string) string {
	n := Normalize(name)
	if n == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(p.seed + "\x00" + n))
	a := binary.BigEndian.Uint64(sum[0:8])
	b := binary.BigEndian.Uint64(sum[8:16])
	c := binary.BigEndian.Uint64(sum[16:24])

	first := FirstPseudonym(poolIndex(a, len(t94FirstHead)*len(t94FirstTail)))
	last := LastPseudonym(poolIndex(b, len(t94LastStem)*len(t94LastTail)))
	initial := string(t94MiddleInitials[c%uint64(len(t94MiddleInitials))])
	return first + " " + initial + ". " + last
}

// SyntheticName returns a synthetic name for an index, with no real name as
// input. The template-driven corpus generator (#98) needs people who were never
// real, and routing them through For keeps one name vocabulary rather than two
// that can drift apart: a name this function produces is a name the mapping
// would produce for some real input.
func (p *Pseudonym) SyntheticName(index int) string {
	if index < 0 {
		return ""
	}
	return p.For("synthetic-person-" + strconv.Itoa(index))
}

// IsPseudonym reports whether name is one the committed pools can compose:
// "<given> <initial>. <surname>", with each part drawn from a pool.
//
// This is a **closed-vocabulary** check, and the difference from a list of real
// players is the whole point. A list of real names rejects the names on the
// list and is silent about every other name in the language, so passing it
// proves almost nothing; a closed vocabulary rejects every name the
// substitution could not have written, which is the property an audit needs.
// The pools are committed, finite and reviewable, so the check is reproducible
// by anyone who clones the repository and needs no person catalogue.
func IsPseudonym(name string) bool {
	fields := strings.Fields(strings.TrimSpace(name))
	if len(fields) != 3 {
		return false
	}
	if !inPool(fields[0], t94FirstHead, t94FirstTail) {
		return false
	}
	if len(fields[1]) != 2 || fields[1][1] != '.' ||
		!strings.ContainsRune(t94MiddleInitials, rune(fields[1][0])) {
		return false
	}
	return inPool(fields[2], t94LastStem, t94LastTail)
}

// inPool reports whether name is head+tail for the two pools a synthetic name
// component is built from. It tests the split rather than enumerating the
// cross product, which would be a thousand strings per call.
func inPool(name string, heads, tails []string) bool {
	if name == "" {
		return false
	}
	for _, tail := range tails {
		if !strings.HasSuffix(name, tail) {
			continue
		}
		stem := strings.TrimSuffix(name, tail)
		if stem == "" {
			continue
		}
		for _, head := range heads {
			if head == stem {
				return true
			}
		}
	}
	return false
}

// Map builds the real-to-pseudonym table for a set of names and fails if two
// distinct names collide. Collision is a correctness bug, not a cosmetic
// one: two people sharing a pseudonym would make a cross-article consistency
// test unfalsifiable, so the build stops instead of shipping it.
func (p *Pseudonym) Map(names []string) (map[string]string, error) {
	m := make(map[string]string, len(names))
	byPseudo := make(map[string]string, len(names))
	for _, n := range names {
		k := Normalize(n)
		if k == "" {
			continue
		}
		pseudo := p.For(n)
		if other, ok := byPseudo[pseudo]; ok && other != k {
			return nil, fmt.Errorf(
				"pseudonym collision: %q and %q both map to %q (seed %q collides; change the seed)",
				other, k, pseudo, p.seed)
		}
		byPseudo[pseudo] = k
		m[k] = pseudo
	}
	return m, nil
}

// CheckInjective reports every pair of normalized names that share a
// pseudonym. It is the audit behind Map and is exported so a caller can run
// the check over a corpus it was handed rather than one it built.
func (p *Pseudonym) CheckInjective(names []string) []string {
	byPseudo := map[string][]string{}
	for _, n := range names {
		k := Normalize(n)
		if k == "" {
			continue
		}
		byPseudo[p.For(n)] = append(byPseudo[p.For(n)], k)
	}
	var bad []string
	for pseudo, group := range byPseudo {
		if len(group) > 1 {
			sort.Strings(group)
			bad = append(bad, fmt.Sprintf("%s: %s", pseudo, strings.Join(group, ", ")))
		}
	}
	sort.Strings(bad)
	return bad
}

// Substitute replaces every real name in text with its pseudonym.
//
// It walks the text once rather than searching and replacing in place,
// because in-place replacement changes the length of the string the search
// offsets were computed against. Longest name first, so a two-word name is
// taken before a one-word name that is a substring of it.
//
// The replacement copies the case shape of the text it lands in: the store
// lower-cases titles, so a title-case pseudonym dropped into a lower-cased
// headline would look wrong and would also give a reader a casing cue that
// separates pseudonym from the surrounding real text.
//
// It returns the rewritten text plus any real name from the table that still
// appears on word boundaries, which the builder treats as a leak rather than
// a warning.
func Substitute(text string, m map[string]string) (string, []string) {
	if text == "" || len(m) == 0 {
		return text, nil
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if len(keys[i]) != len(keys[j]) {
			return len(keys[i]) > len(keys[j])
		}
		return keys[i] < keys[j]
	})

	lower := strings.ToLower(text)
	var out strings.Builder
	out.Grow(len(text))
	i := 0
	for i < len(text) {
		// keys are sorted longest first, so the first key that matches at
		// this offset is also the longest match.
		matched := ""
		for _, k := range keys {
			if strings.HasPrefix(lower[i:], k) && wordBoundary(lower, i, len(k)) {
				matched = k
				break
			}
		}
		if matched != "" {
			out.WriteString(matchCase(m[matched], text[i:i+len(matched)]))
			i += len(matched)
			continue
		}
		out.WriteByte(text[i])
		i++
	}
	result := out.String()

	var leaked []string
	for _, k := range keys {
		if wordBoundaryIn(result, k) {
			leaked = append(leaked, k)
		}
	}
	sort.Strings(leaked)
	return result, leaked
}

// wordBoundary reports whether the match at i covers whole words.
// A period needs special handling. Inside a name it joins parts ("d.j. miller")
// and must not end the match, but at the end of a sentence it is punctuation,
// not part of the name. Treating it as an ordinary word character either way
// silently skips the substitution for every name that closes a sentence, which
// is most of them.
func wordBoundary(s string, i, n int) bool {
	before := i == 0 || !isWordByte(s[i-1])
	after := true
	if j := i + n; j < len(s) {
		if s[j] == '.' {
			after = j+1 >= len(s) || !isWordByte(s[j+1])
		} else {
			after = !isWordByte(s[j])
		}
	}
	return before && after
}

// wordBoundaryIn reports whether a name still occurs in s on word boundaries.
func wordBoundaryIn(s, name string) bool {
	lower := strings.ToLower(s)
	target := Normalize(name)
	start := 0
	for {
		i := strings.Index(lower[start:], target)
		if i < 0 {
			return false
		}
		i += start
		if wordBoundary(lower, i, len(target)) {
			return true
		}
		start = i + 1
	}
}

func isWordByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '\'' || c == '.'
}

// matchCase renders pseudo with the letter case of src: all-lower, all-upper
// or title case.
func matchCase(pseudo, src string) string {
	letters := 0
	upper := 0
	for _, r := range src {
		if r >= 'A' && r <= 'Z' {
			upper++
			letters++
		} else if r >= 'a' && r <= 'z' {
			letters++
		}
	}
	if letters == 0 {
		return pseudo
	}
	if upper == 0 {
		return strings.ToLower(pseudo)
	}
	if upper == letters {
		return strings.ToUpper(pseudo)
	}
	return pseudo
}
