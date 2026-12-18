# De-identification of the evaluation corpora

Ticket #99. This file records **what was decided**, not only what was done.
The audit in `internal/reidentify` and the gate in `cmd/deidaudit` are the
enforcement; this is the reasoning a reviewer needs in order to disagree.

```
go run ./cmd/deidaudit -corpus testdata/corpus/synthetic-v1.json
go run ./cmd/deidaudit -check testdata/corpus/DEIDENTIFIED.json   # what CI runs
```

Both read files inside the repository and nothing else. The club and role
catalogues, the pseudonym pools and the word list are all embedded, so the
audit runs offline in CI.

## The decision that shapes everything else: no list of real names

The obvious way to check a corpus for real people is a list of real players
and coaches. This repository does not do that, for two reasons.

The first is that it does not work. A blacklist rejects the names on it and is
silent about every other name in the language. A corpus naming forty thousand
real players would pass a list of forty. The test that proves this is
`TestT99InventedNameIsFlagged`: `Prufrock D. Nobody` is not a famous player and
is still rejected.

The second is that the library has a standing rule against carrying a people
catalogue. Clubs and rules are in `internal/catalog` because they are finite,
stable and committed. People are none of those, and a people file in a public
repository would be a different kind of artifact from the one it was meant to
prevent.

So the audit uses the **complement** of a closed vocabulary instead. A proper
noun in a corpus is accounted for if it is:

| Source | Where it lives | Covers |
| --- | --- | --- |
| club catalogue | `internal/catalog/*.json` | club names, nicknames, aliases, cities |
| role catalogue | `internal/catalog/roles.json` | `HC`, `OG`, `EDGE`, … |
| pseudonym pools | `internal/scaledcorpus` | every name a substitution can write |
| word list | `internal/reidentify/vocabulary.txt` | months, weekdays, awards, abbreviations, places |

A proper noun that is none of those is flagged. That rejects every name the
substitution could **not** have written, which is a property a blacklist
cannot offer.

The cost of this choice is stated plainly: the audit proves a corpus writes
names from a closed vocabulary. It cannot prove that a pool-shaped name did not
belong to a real person, because the mapping is not stored and deliberately so.
That gap is the subject of the last section.

`TestT99VocabularyStaysSmall` caps the word list at 120 entries so that it
cannot grow into the catalogue it was built to avoid.

## What is checked

| Code | Rule |
| --- | --- |
| `url_resolvable` | every `source.url` host must be under a domain RFC 6761 reserves (`.invalid`, `.test`, `.localhost`, `.example`); no credentials, no port; no URL, host, bare domain or address anywhere in the text |
| `person_not_synthetic` | every labelled person must be a name the committed pools can compose |
| `name_not_synthetic` | every capitalised word must be a club, a role, an award, a pseudonym or a listed word |
| `biographical_detail` | an origin clause (`born in`, `grew up in`, `native of`, `originally from`, `hails from`) in an article that names a person |

Three false-positive guards carry as much weight as the checks themselves,
because an audit that cries wolf is turned off:

- **A pseudonym is matched as a whole.** `Quarterback Chaunette U. Rosenbwell`
  is one capitalised run; only its last three words are the name. Testing the
  longest suffix that composes stops a role word in front of a name from
  turning the whole name into three unknowns (`TestT99PseudonymAfterARoleWordIsNotFlagged`).
- **A camelCase given name stays one word.** The pools contain names like
  `LaVoth`, which a naive tokenizer cuts in half.
- **A capital that only capitalises an ordinary word is not a name.** `The` at
  the head of a sentence is written `the` somewhere else in the same article;
  a name is not. This is what keeps the word list a list of names instead of a
  list of English.

## The decisions about game detail

The ticket asks for an explicit, recorded decision on how much of a game's
date, score and venue to perturb. Here it is.

**The detail is invented, not perturbed, and the labels state exactly what the
text states.** There is nothing to move: a label is derived from the sentence
it annotates, so when a date or a score changes, the label changes with it by
construction. `TestT98CommittedCorpusExtractsEveryLabelledField` and
`TestT98GeneratedCorpusExtractsExactly` hold that line — both fail if a label
asserts a field the article does not state.

What that leaves is a corpus whose game articles carry a real club, a
plausible date, a score and a venue. The reasoning for keeping them rather
than scrambling them:

- **A club is public and stays real by policy.** #95 decided this: team names
  are not pseudonymised, because a corpus that invented clubs would stop
  exercising the part of the library that resolves them.
- **A date and a score that are invented cannot match a real result.** The
  generator draws dates from a seeded range and writes scores from a small
  pool. A reader who looked up "Chiefs vs Raiders" on a given day would not
  find the article's score.
- **Scrambling a score would break the extraction the corpus exists to test.**
  `game_win` and `game_loss` need a score and a date in the sentence; a score
  that looks like noise stops being extracted, and the label would have to be
  dropped with it. That trades a measurable ceiling for a theoretical one.

The venue is the one place this reasoning was overridden, and it is worth
saying why. `corpus.json` named **Arrowhead Stadium** — a real stadium of a
real club — which made the audit's venue reasoning inconsistent with its club
policy. It now names a synthetic venue. The synthetic corpus never named a
real venue at all.

`corpus.json` is a hand-written fixture, so this was a one-off correction
rather than a generator change.

## Results

`testdata/corpus/DEIDENTIFIED.json` is the committed record, and
`deidaudit -check` requires the audit to reproduce it exactly. It compares
findings **and** counts: a corpus that trades one finding for another is
drift, and a finding that disappears is asked to retire its record.

| Corpus | Articles | Persons | Findings |
| --- | --- | --- | --- |
| `corpus.json` | 18 | 7 | 0 |
| `synthetic-v1.json` | 97 | 50 | 0 |
| `scaled-v1.json` | 16 | 12 | **3, recorded** |

Every `.json` under `testdata/corpus` except the record itself and
`coverage.json` must appear in the record: `TestT99EveryCommittedCorpusIsAudited`
fails on a corpus nobody has audited.

### What was corrected

`corpus.json` carried seven names that a reader could match to real people —
`Tyler Boyd`, `Ronnie Harrison Jr.`, `Malik Washington`, `Robert Jones`,
`John Smith`, `Tom Baker`, `Ray Cole` — and one real stadium. Its own README
described the names as synthetic. They are now drawn from the committed pools,
so the claim is true and the audit enforces it.

The engine's metrics on `corpus.json` are unchanged: extraction `tp=21`,
`P=1.000 R=1.000 F1=1.000`; pairwise `1.000`; cluster `R=0.625 F1=0.769`;
false merges `0`. Renaming did not move a single number, which is the point of
a corpus whose labels follow the text.

### What is recorded and why

`scaled-v1.json` was rebuilt from the news store by `internal/scaledcorpus`.
Three findings stand:

| Article | Code | Finding |
| --- | --- | --- |
| `ar-a754cf73937ef841` | `biographical_detail` | `born in Rwanda` |
| `ar-5625ca3737a6e97d` | `biographical_detail` | `originally from Rwanda` |
| `ar-e421275b49b673f8` | `name_not_synthetic` | `B` (from `B.C.`, an unexplained token in reconstructed text) |

The two origin findings are the honest kind. They are **not** about the names:
the people are pseudonymised. They are about a pseudonymised player attached to
a real club with a real birthplace and a real hometown, which is exactly the
combination that survives a rename. This is the case the closed vocabulary
cannot settle, and it is why `biographical_detail` is a separate code rather
than another word on a list.

They are recorded rather than fixed because **`scaled-v1.json` cannot be
regenerated inside this repository**. Its inputs — a store snapshot and a set
of rewrites — are not committed, and committing a dump of an external news
store to a public repository is exactly what #94 decided against. Editing two
sentences by hand would leave a corpus that no longer matches its generator,
which is a worse artifact than a corpus with a recorded finding.

`cleared_by` on each recorded entry names the ticket that removes it. **#100**
did not remove them: it delivers the scaled corpus through the generator
(`synthetic-v1.json`), which has no such finding because the generator never
sees the store. Clearing these three needs a store-side rebuild whose inputs
are not committed, so the record stays as the truth about that corpus and CI
holds it there.

## Scope

The audit covers the **evaluation corpora** in `testdata/corpus`. It does not
cover the fixtures in `testdata/*.json` (`dolphins-ir.json`, `batch.json`,
`ambiguity.json`, …) or the examples in the integration tests, which are
engine inputs rather than published claims about people. `testdata/PROVENANCE.md`
documents those fixtures separately and keeps its own account of what is
reconstructed.

That boundary is deliberate and worth restating: the risk this ticket is about
is a *published dataset*, and a test fixture that exists to be parsed is not
one. Widening the audit to the fixtures would mean renaming names across the
test suite and the docs for no change in exposure.

## What is still open

The closed vocabulary proves a corpus writes names the pools can write. It
cannot prove those names did not belong to real people, because the mapping
from real name to pseudonym is derived from a seed and **not stored** — a
decision from #95 that this ticket keeps. Storing it to make the check
stronger would create the very artifact the de-identification exists to remove.

Two things would narrow the gap, and neither is in this ticket:

- A store-side rebuild of `scaled-v1.json` from committed inputs, which would
  clear the three recorded findings by construction. **#100** built the scaled
  corpus through the generator instead, so this remains open and remains a
  store task rather than a repository one.
- A store-side rule that refuses to carry origin detail into a rewritten
  article. That belongs with the builder, not with the audit: the audit can
  only report what a corpus says.