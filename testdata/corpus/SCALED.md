# The scaled corpus

`Scaled-v1.json` is a regression corpus for the library, built from the news
store and rewritten so that it can be committed to a public repository.

It exists to answer a question the hand-written `corpus.json` cannot: **how
does the library perform on text that was not written to match the library?**
Every article in `corpus.json` was composed alongside the extractor, so its
vocabulary, its team references and its sentence shapes are the ones the
extractor was tuned on. A corpus built that way measures whether the code
still does what it was told to do, not whether it works.

## Where the text comes from

The store contributes **facts, never sentences**. Each article here was
rewritten from the recorded facts of one store story: who was involved, which
programme, what happened. No sentence from the store appears in this file,
rewritten or not. See [`../store/INVENTORY.md`](../store/INVENTORY.md) for the
measurement behind that decision and [`README.md`](README.md) for the
provenance policy it implements.

The store cannot supply the two things a scored corpus needs most, and this
dataset is honest about both gaps rather than filling them by invention:

- **No person labels.** The store records teams and competitions; `people` is
  null on every row. Every person in this corpus was identified from the
  article text by the rewrite step and declared by it.
- **No cluster membership.** The store records one article per story and never
  links two stories, so cross-story positives cannot be labelled. Pairs here
  are therefore same-story only, plus negatives between distinct stories, which
  are distinct by construction.

## What is changed and what is not

| Element | Treatment | Why |
| --- | --- | --- |
| Person names | Replaced by deterministic pseudonyms | Names are the personal data |
| Team names | **Unchanged** | The library resolves text against the committed catalogue; an invented team resolves to nothing and precision/recall would measure nothing |
| Publication date | Synthetic, derived from the story key | Team + city + date is a quasi-identifier even with names changed |
| Sentences | Rewritten from the recorded facts | The store's text is not ours to publish |
| Store row ids | Not carried over | A public repository must not let a corpus row be traced to a store row |

### Why the team names stay

This is the decision that makes the corpus worth anything. The library's job
is to recognise team references in free text and map them to canonical ids
from `internal/catalog`. Replace "Toronto Argonauts" with a made-up club and
the extractor finds nothing to find, so a low score would say something about
the corpus and nothing about the library. The teams are the vocabulary under
test, and they are already public.

That is also the reason a de-identification step alone is not enough here:
names, teams, cities and dates together still identify a story. Only the
persons are removed.

### What the audit found in this corpus

`internal/reidentify` (ticket #99) audits this file and **records three
findings** rather than passing it:

| Article | Code | Finding |
| --- | --- | --- |
| `ar-a754cf73937ef841` | `biographical_detail` | `born in Rwanda` |
| `ar-5625ca3737a6e97d` | `biographical_detail` | `originally from Rwanda` |
| `ar-e421275b49b673f8` | `name_not_synthetic` | `B` (from `B.C.`, an unexplained token in reconstructed text) |

The two origin findings are not about the names — those people are
pseudonymised. They are about a pseudonymised player attached to a real club
with a real birthplace and a real hometown, which is the combination that
survives a rename. [`DEIDENTIFICATION.md`](DEIDENTIFICATION.md) explains why
that is a separate check from the vocabulary and why it cannot be settled by
adding a word to a list.

They are recorded, not fixed, because **this corpus cannot be regenerated
inside the repository**: its inputs are a store snapshot and a set of rewrites
that #94 decided not to commit, and hand-editing two sentences would leave a
file that no longer matches its generator.

**#100 does not clear these.** It delivers the scaled corpus through the
*generator* — `synthetic-v1.json`, 97 articles over the same coverage profile,
which carries no such finding because the generator never sees the store and
draws every name from the committed pseudonym pools. `scaled-v1.json` is a
different artifact with different inputs, and clearing its three findings needs
a store-side rebuild that cannot happen inside this repository. The record
stays as the truth about that corpus.

`go run ./cmd/deidaudit -corpus testdata/corpus/scaled-v1.json` reproduces the
three; `cmd/deidaudit -check` holds the record in CI.

### Why the pseudonyms are deterministic

`Pseudonym.For` is a pure function of a seed and a normalised name, so the
same person gets the same pseudonym in every article and across runs. That is
a correctness requirement, not a cosmetic one: the corpus is meant to test
whether the library keeps track of one person across articles, and that test
is meaningless if the corpus itself renames people between articles.

The mapping is **not stored anywhere**. It is recomputed from the seed.

## Regenerating

The rewrite step is a model pass, not a program, so it is not automated and
its output is committed. To rebuild from the same inputs:

```
go run ./cmd/genscaled \
  -snapshot  <snapshot>.jsonl \
  -rewrites  <rewrites>.json \
  -seed      gridiron-scaled-v1 \
  -out       testdata/corpus/scaled-v1.json
```

`genscaled` reads two files, writes one, and validates the result against
`evalcorpus.Validate` before writing. It is build-time tooling: it performs no
I/O inside the library, and CI never runs it, because the snapshot is not
committed.

The seed is part of the reproducibility contract and is recorded in the
corpus. Changing it changes every pseudonym and **must not** change article
ids, story keys or splits — `corpusID` uses a fixed salt for exactly that
reason, since `evalcorpus.SplitFor` derives the split from the story key and a
reshuffle would invalidate any threshold calibrated against the previous
corpus.

## Coverage

16 articles over 13 stories, all four competitions, all four annotation
families, 15 labelled pairs (1 positive, 2 partial, 12 negative), and all
three splits populated.

That is a first batch, not a finished corpus. The point of committing it is
that the generator, the guards and the evaluation path are now real and
runnable, so growing it is more data rather than more design.

## What the first batch already shows

Run it with:

```
go run ./cmd/gireval -corpus testdata/corpus/scaled-v1.json -split all
```

The library scores **P=0.571 R=0.286 F1=0.381** on extraction over this
batch. Two findings came out of the first run, and both are the kind a
hand-written corpus would never have produced:

1. **The action vocabulary is narrow.** `contract_extension` and
   `practice_return` are scored as misses outright, and `signed` is matched
   against a different person than the one labelled. The store describes real
   transactions the extractor's vocabulary does not cover, so most annotated
   events fall through.
2. **A nationality is read as a person.** The phrase "American offensive
   lineman" yields a false positive with `person="American"`. The extractor
   treats a demonstrative adjective as a name.

Neither is fixed by this ticket. They are recorded because a corpus that
finds real defects is worth more than one that scores well.

## Schema v2 (#97)

Three articles in this batch describe shapes the catalogue has **no rule**
for: a coach stepping down of his own accord and a player returning from
retirement. Labelling them with the nearest rule would have been a lie, so
they are abstention cases — `events: []` plus a diagnostic saying the article
has no structured event:

```json
"annotation": {
  "family": "coaching",
  "events": [],
  "diagnostics": ["no_structured_event"]
}
```

This is the honest way to carry a story the extractor cannot represent: the
text stays in the corpus, the label does not pretend to a rule that does not
exist, and the abstention is itself measurable once the engine grows the
diagnostic.

The corpus moved to schema **v2** in #97. Families are now rule catalogue
categories rather than a four-item list kept by hand, which is why
`contract`, `practice` and `transfer_portal` appear here alongside
`roster_transaction`, `coaching` and `injury_transaction`.