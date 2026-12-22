# Changelog

All notable changes to this project are documented here.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## How this file is used

- Every change that a consumer could notice gets an entry under
  `## [Unreleased]` **in the pull request that makes it**, not in a later
  cleanup. A release is only cut from a changelog that already tells the truth.
- `girelease check -version vX.Y.Z` refuses to proceed when the changelog has
  no `## [X.Y.Z]` section, so an empty release cannot be tagged by accident.
- `girelease notes -version vX.Y.Z` extracts the section verbatim for the
  release body.

The versioning rules, the release procedure, rollback and the compatibility
policy live in [RELEASE.md](RELEASE.md).

## [Unreleased]

### Added

- **Corpus regression gate in CI, offline and within a measured budget**
  (ticket #102). A dedicated `Corpus` CI job runs `cmd/corpusgate` over every
  gated split of `synthetic-v1.json` and `scaled-v1.json` with `GOPROXY=off`
  and compares the confusion counts of every scored axis — overall, by
  competition and by rule family — against the committed baselines
  `testdata/eval/synthetic-v1.baseline.json` and
  `testdata/eval/scaled-v1.baseline.json`.
  - **A regression fails on the axis, not on a red job.** The gate compares
    integer counts (`internal/corpusgate`), so it is deterministic across
    runs and machines, and every violation names the split, the section and
    the family or competition in the axis key (for example
    `extraction.by_family.roster_transaction.exact`). Any axis that moved —
    regression or improvement alike — fails until the baseline is
    re-recorded with `-update` in the same pull request, making the baseline
    diff the reviewed record of the change.
  - **The cost is measured, not discovered.** Per-split wall-clock and peak
    memory are recorded in `testdata/corpus/README.md` (~22s + ~7s total,
    ~165 MiB peak on the reference machine) and printed by the job on every
    run. The gate lives in its own job so it does not hide behind the
    coverage gate; the fuzz and smoke jobs are untouched.
  - **The pinning test is in the suite.** `corpusgate102_test.go` re-runs
    the gate over both corpora inside `go test ./...` (~29s added to the root
    package), so a stale baseline fails locally with the CI message.
- **Corpus metrics reported through gireval and release thresholds set for the
  new axes** (ticket #101). The evaluation report gained two sections —
  `diagnostics` and `spans` — each scored overall, by league and by rule
  family, over the #97 labels, and the release gate now pins the per-family
  extraction axis and the diagnostics and evidence-span axes.
  - **A regression in one rule family fails the gate.** The gate reads a scoped
    metric path `<section>.<scope>[.<key>][.<block>].<ratio>`, so a threshold on
    `extraction.by_family.<family>.exact.recall` catches a family regression the
    overall average would hide. `TestT101OneFamilyRegressionFailsTheGate` drops
    one family's extracted events over the real pipeline and asserts the gate
    fails on that family's threshold — a negative test, not an inspection.
  - **The gate grew from 8 to 17 thresholds** (gate version 1 → 2): five
    per-family extraction recall floors plus `diagnostics.overall` and
    `spans.overall` precision and recall. A well-formed path whose scoped key the
    report lacks reads as *not measured* and fails the gate; a malformed path is
    an error, so a typo is never a silent zero.
  - **`testdata/eval/baseline.json` was regenerated.** The diff is purely
    additive — the two new sections (`diagnostics` 25/0/0, `spans` 28/0/0) —
    with every existing metric unchanged (extraction exact stays 21/0/0). Each
    threshold is justified by the measured baseline in CALIBRATION.md and
    RELEASE.md.
- **Pinned train/dev/test splits and cluster labels for the synthetic corpus**
  (ticket #100). `synthetic-v1.json` is now 97 articles in 56 stories across
  three disjoint splits — train 32 stories, dev 12, test 12 — and every article
  carries `annotation.cluster`, set to its story id.
  - **The splits are pinned, not conventional.** `evalcorpus.SplitFor` is a pure
    function of the story id, so no hand edit can move an article from one split
    to another, and `TestT100SplitsAreDisjoint` fails if a story appears in two.
  - **The deal stratifies by league.** A hash does not know about competitions:
    hashing 56 story ids left dev with no NCAA story and test with no UFL story,
    and a test split blind to a competition cannot report on it, which is what
    #103 does with it. `corpusgen.stratify` now names each story to land in the
    split its league's rotation calls for, searching numeric suffixes until the
    hash agrees. The rotation opens train, test, dev, so a thin league takes the
    coverage it can: UFL's four articles are two stories and cover train and
    test, and that exception is asserted rather than assumed.
  - **The corpus meets the coverage profile on all three axes.** Every league,
    every family and all 41 rules clear their targets; the nine family
    shortfalls #98 recorded are closed. It is one article longer than the
    profile's stated 96 because the two CFL-only rules are the whole of the
    `league_transaction` family, whose target is five — arithmetic the catalogue
    forces, recorded in `SYNTHETIC.md` rather than rounded away.
  - **Cluster labels cover the three shapes a matcher must get right.** 34
    positive pairs are the duplicates, the report-against-bulletin pairs are the
    near-duplicates, and `corpusgen.lookalikes` forces a same-club,
    different-person, different-fact pair into **every league** — five hard
    negatives where #98 had two, both accidental. The substitution happens
    before any article is rendered and before any label is built, so the text
    and the ground truth still agree.
  - **Regeneration is still the check.** `cmd/gencorpus -check` and
    `TestT100RegenerationIsByteIdentical` hold the committed file to the
    catalogues, templates and profile it claims to describe.

- **De-identification audit for the published corpora** (ticket #99).
  `internal/reidentify` audits a corpus for re-identification risk and performs
  no I/O: the corpus arrives as a value, the catalogue as an argument. It does
  **not** use a list of real players and coaches — a blacklist rejects the
  names on it and is silent about the rest of the language, and the library
  already holds a rule against carrying a people catalogue. It takes the
  complement instead: a proper noun is accounted for if it is a club, a role, a
  name the committed pseudonym pools can compose, or one of 120 reviewed words.
  Four codes: `url_resolvable`, `person_not_synthetic`, `name_not_synthetic`
  and `biographical_detail`, the last of which exists because a pseudonymised
  player attached to a real club and a real birthplace can still be found and no
  rename fixes it. `cmd/deidaudit` runs it, and `cmd/deidaudit -check` compares
  a corpus against the committed record in `testdata/corpus/DEIDENTIFIED.json`,
  matching findings **and** counts so that trading one finding for another is
  drift. CI runs it; the audit needs no network because the catalogues, the
  pools and the word list are embedded. Three false-positive guards carry as
  much weight as the checks: a pseudonym is matched as a whole (`Quarterback
  Chaunette U. Rosenbwell` is one run, `LaVoth` is one word), and a capital
  that only capitalises an ordinary word is not a name. `TestT99VocabularyStaysSmall`
  caps the word list at 120 entries so it cannot grow into the catalogue it
  replaced. See `testdata/corpus/DEIDENTIFICATION.md` for the decisions,
  including why game dates and scores are invented rather than perturbed.

### Changed

- **A month name is no longer a modal verb** (ticket #109). `planRE` is case
  insensitive and `\bmay\b` matched the month **May**, so any article whose
  text contained "May" graded `Planned` instead of `Asserted`: "The Jaguars
  beat the Packers 24-21 on May 5, 2026" reported a completed result as a
  future event, and the `Planned` grade blocked same-story matching against
  the asserted rendering of the same result. `statusOf` now strips the month
  readings of "may" — the word followed by a day or year number (`May 5`,
  `May 5, 2026`, `May 2026`) or preceded by a date preposition (`in May`,
  `on May`) — before grading. Go's RE2 has no lookahead, so the strip happens
  before the grade instead of inside `planRE`; the modal readings (`may
  sign`, `might waive`, `could waive`, `will face`) survive untouched, and a
  clause with both (`may sign … on May 5`) still grades planned.
  `ticket109_test.go` pins both tables and the same-story match.

- **`attributionRE` requires a word boundary before the marker** (ticket
  #108). The regex that classifies a person span as an attributed source was
  anchored only at its end, so it matched the literal `per` **inside** the
  catalogue role `long snapper`: "activated long snapper Rosal I. Tuttlewell"
  read the player as a quoted source, dropped him from `people()` and emitted
  `missing_person` instead of an event. The marker now needs `\b`, so only a
  real attribution (`per X`, `via X`, `according to X`) still excludes the
  span, and `TestT108RealAttributionStillExcludes` pins that.
  - **The generator hold is gone with it.** `internal/corpusgen` held `long
    snapper` out of its role pool while the defect existed ("remove the entry
    once that is fixed"); the hold is removed and `synthetic-v1.json` is
    regenerated with the same seed. Draws are keyed by (seed, story id, slot),
    so every article id, story and split is unchanged — 97 articles, 104
    events, 56 stories — and only role wording shifts. The corpusgate check
    passes with zero violations: no committed axis moved.

- **The library was fine-tuned against the scaled corpus** (ticket #103).
  Every extraction miss the first-batch triage enumerated is now fixed, and
  the scaled batch scores **P=R=F1=1.000** on extraction (exact and partial,
  14/14) and on pairwise same-story (2/2). The one remaining cluster miss is
  the eventless coach-article pair, whose articles are schema-v2 abstention
  cases (#97) with nothing to match on; it is recorded in
  `testdata/corpus/SCALED.md`, not papered over.
  - **A `{{descriptor}}` macro** (rules.json v1.6.0 → v1.7.0, taxonomy in
    lockstep) matches a bounded run of 1–4 descriptor tokens between a
    transaction verb and the person: "signed American offensive lineman X",
    "added former NFL starting quarterback Y". The token vocabulary is closed
    — descriptor adjectives, nationality/import markers, league acronyms,
    plural position words — carries no role word, so role chains stay with
    the person macro, and never matches a capitalized token outside the
    lists, so a person's first name can never be consumed. "new" is
    deliberately absent: it would split the location "New Orleans" into a
    descriptor plus a one-word "Orleans" capture.
  - **New clause shapes**: `contract_extension` ("agreed to a contract
    extension with"), `signed` (the bare "added" roster wording, team-ful and
    teamless), `hired` (the teamless "hiring X" gerund), `practice_return`
    ("takes full part in <team> practice"), `transfer_portal_exited` ("will
    come back to <team>") and `transfer_portal_entered` ("added X through the
    transfer portal", with the plain `signed` byproduct suppressed).
  - **League acronyms never validate as a person**: "Kings add former NFL
    starter X" no longer yields a person called "NFL".
  - **Status conflicts are asymmetric confirmation** (matching fingerprint
    v1 unchanged): two reports that grade the event the same way agree;
    only asserted-vs-other still conflicts. The #26 hard-conflict contract
    for asserted events is untouched (`TestT26ExplicitConflictRules` passes
    unmodified).
  - **Two scaled-corpus labels were wrong and are relabeled**, not papered
    over: the junior-college article `ar-56afa9c295b39f2b` was annotated
    `transfer_portal_entered` though it is a `recruiting`/`committed` article
    in all-negative pairs, and the pair `ar-a754cf73937ef841` ↔
    `ar-eb1e8c6e2b431cc5` was labeled `partial` although both articles share
    a story id and annotate the same single event — a label the
    "partial is never same-story" evaluation rule made unsatisfiable for any
    structured matcher.
  - **All three committed baselines were re-recorded**: `baseline.json`'s
    diff is metadata-only (taxonomy 1.7.0 and the config hash; every shipped
    corpus count is unchanged to the digit), while the two corpusgate
    baselines record the scaled-corpus improvements above. `ticket103_test.go`
    pins every fixed shape, including the two hard-negative shapes the
    descriptor work had to preserve.

- **`corpus.json` names are now drawn from the committed pseudonym pools**
  (ticket #99). Seven names a reader could match to real people — `Tyler Boyd`,
  `Ronnie Harrison Jr.`, `Malik Washington`, `Robert Jones`, `John Smith`,
  `Tom Baker`, `Ray Cole` — and one real stadium (`Arrowhead Stadium`, now a
  synthetic venue) are gone. The corpus README described those names as
  synthetic; they are not, and the audit now enforces that the claim is true.
  Engine metrics on the corpus are unchanged to the digit (extraction `tp=21`,
  `P=1.000 R=1.000 F1=1.000`; pairwise `1.000`; cluster `R=0.625 F1=0.769`;
  false merges `0`), which is what a corpus whose labels follow the text should
  do when its people are renamed.
- **`scaledcorpus.Pseudonym` gained `IsPseudonym`**, a closed-vocabulary check
  that reports whether a name is one the committed pools can compose. It tests
  the head/tail split rather than enumerating the cross product. The four name
  pools changed from arrays to slices to support it; the pool contents are
  unchanged, so no pseudonym in any corpus moves.
- **Reuse verified against a second consumer** (ticket #42).
  `testdata/consumer/phins-news-engine/` is a consumer-shaped program with its
  own wire field names, its own feed league codes and **two independently
  written adapters** — a streaming path that validates one record at a time, and
  a batch path that builds an intermediate shape, validates the batch as a unit
  and visits records in id order. `consumer42_test.go` copies it into a
  throwaway module outside the repository and builds it with `GOPROXY=off`, so a
  build that needs to fetch or reach an `internal/` package fails instead of
  succeeding. The adapters disagree about ordering on purpose and must still
  produce identical articles, events, decisions, clusters and diagnostics;
  `TestT42TwoAdaptersConvergeOnOneAPI` refuses to run if they ever agree about
  order, because then the check would be a fact about the fixture. The same run
  measures configuration injection (a tightened field limit refused by name,
  a narrowed window turning `same_story` into `separate`) and the symmetry of
  `Match` in both directions. `TestT42NoConsumerShapeEntersTheCore` checks the
  real dependency graph from `go list` for `net/http`, `database/*`, `os/exec`
  and consumer vocabulary, and `TestT42BoundaryCheckCanFail` proves the guard
  can fail. See ARCHITECTURE.md B15.
- **`MIGRATION.md`** — the migration steps and the compatibility findings. Five
  findings came out of building the second consumer: `Config.ConfigVersion` is
  empty after `DefaultConfig()` while `Engine.ConfigVersion()` returns the
  supported version; `Engine.Cluster` and `Engine.Group` return two different
  shapes for "clusters"; `Article.Source` is free text with no vocabulary;
  a limit error names the field checked first rather than the largest;
  and a story that extracts nothing reports *that* but not *why*. Each carries a
  recommendation, and the two that are checkable are pinned by test.

- **Shadow-mode comparison** (ticket #41). `internal/shadow`, re-exported on the
  facade, compares two groupings of one corpus and reports every disagreement
  without touching the publication path: `NewShadowGrouping`, `CompareShadow`,
  `DefaultShadowConfig`, `DefaultShadowCriteria`, `ShadowReport`,
  `ShadowDispute`, `ShadowCriteria`, `ShadowVerdict` and `ErrShadowNoGrouping`.
  The comparison is a pure function of two groupings — no I/O, no clock, no
  goroutines — the article set is the **union** of both so a silently dropped
  article is a dispute rather than an omission, and the dispute order comes from
  sorted article ids rather than map iteration, so a repeated run is
  byte-identical. Truncating the dispute listing never changes the exact counts,
  and `Report.Truncated` says how much was dropped.
- **Cutover criteria with an asymmetric bar** (`ShadowCriteria.Evaluate`,
  `DefaultShadowCriteria`): the shipped thresholds tolerate a bounded number of
  missed merges and **no** extra merges, because fusing two stories a reader was
  seeing separately is harder to undo than leaving two apart. `Evaluate` reports
  every breach it finds rather than stopping at the first, and `Verdict.CutOver`
  is evidence — the library publishes nothing and flips no switch.
- **`SHADOW.md`** — the rollout plan: the adapter boundary, what stays in the
  consumer's repository, the side-by-side metrics, the review process, the
  cutover criteria and rollback. `huddlescope41_test.go` is a runnable
  reference integration (a consumer-shaped record type, the mapper into the
  public API, and the named cases as tests) that imports nothing outside the
  standard library and the public package; `TestT41PublicAPIHasNoConsumerDependencies`
  pins that the module still carries no third-party requirement. See
  ARCHITECTURE.md B14.
- **Public API compatibility contract** (ticket #40). The exported surface is
  now a pinned document: `internal/apicontract` renders the exported
  declarations a consumer actually sees — including the methods of aliased
  types, which `go doc` hides — and `TestT40GoldenSurface` diffs it against
  `internal/apicontract/testdata/api-v1.txt`. Leaks (a signature naming an
  internal package type a consumer cannot write) must be zero. Interface method
  sets are contract. See `COMPATIBILITY.md` and ARCHITECTURE.md B13.
- **`APIContractVersion`** in the facade, naming the contract a build
  implements, so a consumer can log it, record it or refuse to run against a
  build whose contract it does not implement.
- **Wire-format pin** (`testdata/compat/v1.json`): the JSON field names of the
  19 types a consumer stores, plus a round-trip check over the committed
  fixtures in `testdata/golden/` and `schemas/v1/`. A renamed field is invisible
  to a consumer's compiler, so it is pinned here instead.
- **Consumer verification harness** (`consumer40_test.go`): a throwaway module
  outside this repository compiles and runs against the facade with the network
  off, runs twice and requires byte-identical output, cross-compiles with
  `CGO_ENABLED=0`, and is **refused** when it imports an `internal/` package.
- **Runnable compatibility examples** (`contract40_test.go`): contract version,
  sentinel-based error classification, configuration migration, limits as
  rejections rather than truncations, the stable diagnostic vocabulary, stable
  event fingerprints, the candidate index as a review aid, and inspectable
  provenance. Every example has an expected output.
- **Release evaluation gate** (`internal/release` gate, `girelease gate`): the
  documented v1 thresholds checked against the committed evaluation report, with
  every violation reported and exit code `7` on a shortfall. An undefined ratio
  fails rather than passes. The thresholds and the measured evidence are in
  `RELEASE.md`, and the release workflow runs the gate on the tagged commit.
- **`COMPATIBILITY.md`**: what the v1 contract guarantees, what counts as a
  breaking change, the configuration migration rules, the supported platforms,
  and — stated plainly — what is not guaranteed.

- **The evaluation corpus schema grew up** (ticket #97). An event can now name
  an `opponent`, a `score`, a `venue` and a `date`, and an annotation can
  record expected `diagnostics`, an expected `cluster` and evidence `spans`.
  The schema moved to **version 2** and v1 stays readable, because every added
  field is optional; both committed corpora were migrated anyway so the
  repository shows the new shape in use rather than only describing it.
  - **The vocabulary is no longer duplicated.** `evalcorpus` used to keep a
    four-family map and an `IsFamily` helper; both are gone. A family *is* a
    rule catalogue category and an action *is* a catalogue rule, so
    `Validate(c, cfg)` checks annotations against `internal/catalog/rules.json`
    and a rule added to the catalogue without corpus coverage becomes visible
    instead of silently absent. `Report(cfg)` follows the same shape.
  - **What an event must name is the rule's**, not a blanket requirement:
    `rule.Kind` decides, so a `person` rule still requires a person while the
    four `team_pair` rules — a game result has no person — require an
    opponent. A score requires a date, because a score with no date cannot be
    placed against another game. An empty kind falls back to
    `rules.DefaultKind`, the same default the rulebook applies; guessing
    differently would have let 36 of the 41 rules escape both checks.
  - **Abstention is now labelable.** A story the catalogue has no rule for
    keeps its text and carries `events: []` plus a diagnostic saying it has no
    structured event, rather than being forced onto the nearest rule. Three
    scaled-corpus articles were converted this way.
  - `schemas/v2/corpus.schema.json` publishes the shape and is indexed in
    `schemas/README.md`. It deliberately does **not** enumerate families or
    actions: the catalogue owns those, and a schema repeating them would be a
    second source of truth. `schema97_test.go` holds the document to the Go
    types it mirrors, including that its version enum equals the set
    `evalcorpus` can read.
  - `testdata/eval/baseline.json` was regenerated for the widened schema, and
    the committed corpus gained its first `team_pair` event: an NFL result with
    opponent, score, venue and date.

- **A deterministic synthetic corpus generator** (ticket #98).
  `internal/corpusgen` and `cmd/gencorpus` build an evaluation corpus from the
  committed rule catalogue, the embedded template set and a seed — and nothing
  else. The committed `testdata/corpus/synthetic-v1.json` holds **97 articles,
  104 labelled events and 56 stories covering all 41 catalogue rules in all 17
  families**, across NFL (61), NCAA (27), CFL (5) and UFL (4). Every league,
  every family and every rule clears its target, where the two hand-written
  corpora covered 6 rules each.
  - **Deterministic by construction.** Every slot is drawn from
    `FNV-1a(seed ‖ article id ‖ slot name)`, never a counter and never
    `math/rand`, which the runtime core does not use. Two runs are
    byte-identical, asserted by test. The article id carries no seed
    (`nfl-syn-signed-025-a` names a slot), so a re-seeded corpus stays
    comparable article-for-article.
  - **No I/O in the generator.** Templates are `//go:embed`-ed and the
    catalogue and coverage profile arrive as arguments, so the package is testable
    with zero filesystem access and CI needs no network. `internal/corpusgen`
    mirrors `internal/evalcorpus` here rather than inventing a second rule.
  - **`-check` compares rendered bytes.** `cmd/gencorpus -check <path>`
    regenerates in memory and fails when the committed file differs, reporting
    `not what the generator produces`. The seed is a constant in the CLI rather
    than a flag, so there is no way to verify a corpus against a seed nobody
    recorded. CI runs it next to `gencatalog -check`.
  - **`templates.json` is source, not data.** The template set is checked for
    exact equality against the catalogue, so a rule added without a template
    fails the build instead of silently going uncovered, and editing a template
    changes the corpus and trips `-check`.
  - **The rule deal is exact arithmetic over the profile, not a greedy fill.**
    The catalogue restricts 10 of the 41 rules to a single competition; a greedy
    fill handed the thin leagues the alphabetically first rules and never
    reached the restricted ones. The deal now breaks each rule into whole
    two-article stories plus a bulletin-only story when its minimum is odd,
    places confined rules in the one league the catalogue allows, and deals the
    remainder to the league with the most room left. `verifyPlan` fails the
    build if a rule, a family or a league comes in under, so a catalogue edit
    that makes the minimums unsatisfiable is a failure rather than a smaller
    corpus.
  - **The label follows the template, not the rule.** A template that never puts
    a club in the prose labels no club, and one that states no person labels no
    person. Fourteen events were relabelled this way once the generator was read
    back through the extractor: the engine was right not to make them.
  - **Measured** with `gireval -split all`: extraction **P=1.000 R=1.000
    F1=1.000** on exact and partial matching, pairwise **P=1.000 R=0.976** and
    cluster **P=1.000 R=0.872**, with **zero false merges**. Six grouping pairs
    are still missed and `testdata/corpus/SYNTHETIC.md` accounts for each: five
    are `partial` stories, which a co-membership clusterer keeps apart by
    definition, and one is a `planned` fixture the matcher refuses to pair.
  - **A strict test holds the corpus to its labels.**
    `TestT98CommittedCorpusExtractsEveryLabelledField` requires every field the
    annotation states — action, person, team, opponent, competition, status and
    date — to come back identical, and fails when the extractor asserts anything
    the article does not say. A second test runs the same check over a corpus
    generated in-process, so a drift in the templates cannot hide behind the
    committed file. Both were proved by mutation.
  - **The generator places events in January–April.** May is excluded on
    purpose: the extractor matches the month name as the modal verb *may*, so a
    May-dated article is graded `planned` however it is written (issue #109).
    The corpus will not encode a known defect as ground truth; the month list is
    a named variable beside the issue, so widening it once the fix lands is one
    edit and a regeneration.

### Changed

- **Two tests that pinned figures another ticket legitimately changes were
  turned into checks that the document agrees with the data** (#97). They had
  been correct and had gone stale within one ticket.
  `TestT94CorpusLimitsAreStatedHonestly` now reads the corpus README's figures
  instead of hard-coding them, and the release gate test derives its expected
  extraction count from the committed corpus rather than from a number quoted
  in prose.
- **The coverage profile covers all 17 catalogue categories** (#97). The four
  `team_pair` rules and three others were marked `blocked_by: "#97"`; they are
  now targeted, the "families outside the four the schema accepts" exclusion is
  removed, and the profile's rule block carries no blockers.

- **Five wrong 2026 NCAA FCS catalogue entries corrected** (ticket #64). The
  metadata was fixed at its source in `internal/cataloggen/enrichment.go` and
  the team files were regenerated — the committed JSON is never edited by hand,
  and `TestGeneratorDeterminism` fails if it drifts from the generator.

  | Program | Was | Now |
  | --- | --- | --- |
  | UIW | Texas A&M International Dustdevils, Laredo | Incarnate Word Cardinals, San Antonio |
  | Southeastern Louisiana | Fires | Lions, Hammond |
  | North Dakota | Fargo | Grand Forks |
  | Indiana State | South Bend | Terre Haute |
  | Western Carolina | Cullman | Cullowhee |

  The UIW entry was not a misspelled program: it named a **different**
  university, which is not in the 2026 FCS standings at all. Two canonical ids
  therefore changed, because `id` is derived from `school + " " + nickname`:
  `ncaa.texas_a_m_international_dustdevils` → `ncaa.incarnate_word_cardinals`
  and `ncaa.southeastern_louisiana_fires` → `ncaa.southeastern_louisiana_lions`.
  The three city corrections leave their ids untouched. No released artifact, test
  corpus, golden fixture or persisted record in this repository referenced either
  replaced id, so nothing stored needed rewriting; a consumer that hard-coded one
  will see it stop resolving, which is why the change and its replacement are
  recorded in `provenance.json` and in `internal/catalog/PROVENANCE.md`.
  Aliases introduced by the wrong identities (`Texas A&M International`,
  `Dustdevils`, `Fires`) are no longer indexed; `UIW` stays indexed, because it
  is the real short form of the University of the Incarnate Word.

  **Correcting the nickname creates one real ambiguity.** `Lions` now names two
  Southland programs — Southeastern Louisiana and East Texas A&M — so a bare
  `Lions`, even scoped to the Southland, resolves to **nothing** and is reported
  through `AmbiguousAliases` and the `ambiguous_team_alias` diagnostic, exactly
  as a bare `Tigers` does. Only the full names resolve, each to a distinct team.
  That is the intended trade: a wrong but deterministic guess about which Lions a
  consumer meant is worse than an honest ambiguity. Team membership is unchanged
  (Southland 10, FCS 127, NCAA 265).

  See `catalog64_test.go` and `internal/catalog/catalog64_test.go`.

- `girelease` gained a `gate` subcommand and exit code `7`. Unlike the other
  subcommands it writes its report to stdout whether it passes or fails, because
  the violations are the result a maintainer came to read; the exit code and the
  stderr document still carry the verdict.

- **Release contract** (`internal/release`): semantic version parsing and
  comparison, the supported build matrix, deterministic bundle packaging with
  per-bundle and combined SHA-256 checksums, a versioned release manifest and
  offline verification. See ticket #39.
- **Maintainer CLI** `cmd/girelease` with `package`, `verify`, `check`, `notes`
  and `version` commands, and its own documented exit-code contract. It never
  publishes, never creates a tag and never reaches the network. See ticket #39.
- **Release documentation**: `RELEASE.md` (versioning, the release procedure,
  what a release publishes, how to verify a download, rollback, catalogue and
  taxonomy update policy, the compatibility promise) and this changelog.
  See ticket #39.
- **Tag-triggered release workflow** (`.github/workflows/release.yml`). A `v*`
  tag re-runs every required check on that exact commit, proves the commit is on
  `main`, proves the tag resolves as a Go module from a clean consumer, builds
  Linux and macOS AMD64/ARM64 bundles with `CGO_ENABLED=0`, verifies them
  offline and creates a **draft** release. It never creates a tag and never
  publishes on its own. See ticket #39.

### Changed

- **CLI contract** (`cmd/gridiron-intelligence`): subcommands `extract`,
  `match`, `cluster`, `evaluate`, `version` and `help` replace the single
  `-mode` flag. The legacy `-mode` spelling still works. See ticket #38.
- **Documentation index** in `README.md`, plus a new `INTEGRATION.md` covering
  embedding the library, the cost model, batch workflows and the CLI contract.
  See ticket #38.

## Before the first tagged release

The repository has no tags yet, so there is no released version to describe.
The entries above record the contract as it stands on `main`; the first tag
moves them out of `Unreleased` and into a numbered section.

Every versioned contract below is already fixed and is what a `v1.0.0` release
would ship:

| Contract | Version | Where it is fixed |
| --- | --- | --- |
| Module | `go 1.23`, no third-party dependencies | `go.mod` |
| Configuration | `config_version: "1"` | `internal/domain` (`SupportedConfigVersion`) |
| Engine limits | `MaxFieldBytes`, `MaxArticleBytes`, `MaxEvents`, `MaxBatchArticles`, `MaxCandidates` | `internal/domain` (`DefaultLimits`) |
| Event taxonomy | semantic version in `internal/catalog/taxonomy.json` | `internal/taxonomy` |
| Event fingerprint | `fingerprint_version: "1"` | `internal/matching` |
| Evaluation corpus | `corpus_version: "2"` (v1 stays readable) | `internal/evalcorpus` |
| Catalogue JSON Schemas | `schemas/v1/` | `schemas/README.md` |
| Evaluation corpus schema | `schemas/v2/corpus.schema.json` | `internal/evalcorpus` |
| CLI envelope | `schema_version: "1"`, `cli_version: "1"` | `cmd/gridiron-intelligence` |
| Diagnostics | 12 stable codes, closed contract | `internal/diagnostics` |

These are the values a release manifest records, and the ones a consumer checks
before upgrading.