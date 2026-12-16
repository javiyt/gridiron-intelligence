package gridironintelligence_test

// Consumer examples for the v1 compatibility contract (ticket #40).
//
// The examples in example38_test.go show how to *use* the library. These show
// how to use it in a way that keeps *working*: which value tells you the
// contract you are compiled against, how an error is classified, how a config
// from an older producer is read, and which behaviours are pinned rather than
// incidental.
//
// Every example here has an expected output, so `go test` fails when a snippet
// stops compiling or when a documented behaviour changes. That is the point:
// COMPATIBILITY.md is a claim, and these are the checks behind it.

import (
	"errors"
	"fmt"
	"strings"

	gi "github.com/javiyt/gridiron-intelligence"
)

// ExampleAPIContractVersion shows how a consumer reads the contract it is
// compiled against. The version is a property of the package, not of an engine,
// so a program can log it, record it, or refuse to run against a build whose
// contract it does not implement.
func ExampleAPIContractVersion() {
	fmt.Println("api contract:  ", gi.APIContractVersion)
	e, err := gi.New(gi.DefaultConfig())
	if err != nil {
		panic(err)
	}
	// The configuration shape is a separate, independently versioned contract.
	fmt.Println("config version:", e.ConfigVersion())
	fmt.Println("limits bounded:", e.Limits().MaxEvents > 0)
	// Output:
	// api contract:   v1
	// config version: 1
	// limits bounded: true
}

// Example_errorsAreClassifiedBySentinel shows the one rule that makes error handling
// stable: test with errors.Is against a sentinel, never against the message.
// Messages are prose and may be reworded; sentinels are contract.
func Example_errorsAreClassifiedBySentinel() {
	e, _ := gi.New(gi.DefaultConfig())

	_, err := e.Extract(gi.Article{
		ID:          "a",
		Competition: gi.NFL,
		// No title, no description and no content: there is nothing to read.
		PublishedAt: t38Day,
	})
	fmt.Println("missing text:", errors.Is(err, gi.ErrMissingText))

	_, err = e.Extract(gi.Article{
		ID:          "a",
		Competition: gi.Competition("MLB"), // a league the catalogue does not know
		Title:       "Dolphins make a move",
		Content:     "The Miami Dolphins placed Malik Washington on injured reserve.",
		PublishedAt: t38Day,
	})
	fmt.Println("bad competition:", errors.Is(err, gi.ErrInvalidCompetition))
	// Output:
	// missing text: true
	// bad competition: true
}

// Example_configMigrationPolicy shows the migration policy. A configuration written by
// an older producer omits config_version; the reader treats an omitted version
// as the version it supports and says so, rather than guessing or failing.
func Example_configMigrationPolicy() {
	c := gi.DefaultConfig()
	fmt.Println("omitted version reads as:", c.EffectiveConfigVersion())

	c.ConfigVersion = "99"
	_, err := gi.New(c)
	fmt.Println("unknown version rejected:", errors.Is(err, gi.ErrUnsupportedConfigVersion))
	// Output:
	// omitted version reads as: 1
	// unknown version rejected: true
}

// Example_limitsAreRejections shows that a limit is a rejection, never a
// truncation. A consumer that needs every event can tell the difference between
// "the input was too large" and "here is a partial answer".
func Example_limitsAreRejections() {
	c := gi.DefaultConfig()
	// A deliberately small bound on one text field: the title fits, the
	// content does not.
	c.Limits = gi.Limits{MaxFieldBytes: 64}
	e, err := gi.New(c)
	if err != nil {
		panic(err)
	}

	f, err := e.Extract(t38Article("a", gi.NFL,
		"Dolphins place Malik Washington on injured reserve",
		"The Miami Dolphins placed wide receiver Malik Washington on injured reserve.", t38Day))
	if err != nil {
		// A rejection carries a typed error naming the field it rejected, plus
		// the sentinel that classifies it. Both are contract.
		var limit *gi.ValidationError
		fmt.Println("rejected by a limit:", errors.As(err, &limit))
		fmt.Println("sentinel:", errors.Is(err, gi.ErrLimitExceeded))
		fmt.Println("field:", limit.Field)
		return
	}
	fmt.Println("events:", len(f.Events))
	// Output:
	// rejected by a limit: true
	// sentinel: true
	// field: content
}

// Example_limitsNeverTruncate shows the other half of the same policy: the
// same call under the shipped limits succeeds and returns every event, so a
// consumer can tell a rejection from a partial answer.
func Example_limitsNeverTruncate() {
	e, _ := gi.New(gi.DefaultConfig())
	f, err := e.Extract(t38Article("a", gi.NFL,
		"Dolphins place Malik Washington on injured reserve",
		"The Miami Dolphins placed wide receiver Malik Washington on injured reserve.", t38Day))
	if err != nil {
		panic(err)
	}
	fmt.Println("events:", len(f.Events))
	fmt.Println("bounded by:", e.Limits().MaxFieldBytes > 0)
	// Output:
	// events: 1
	// bounded by: true
}

// ExampleDiagnosticCodes shows the stable diagnostic vocabulary. A consumer
// maps codes, not prose, so a reworded message does not break its handling.
// The list is ordered, so a consumer can store it and diff it across builds.
func ExampleDiagnosticCodes() {
	codes := gi.DiagnosticCodes()
	fmt.Println("codes:", len(codes))
	ordered := true
	for i := 1; i < len(codes); i++ {
		if codes[i-1] > codes[i] {
			ordered = false
		}
	}
	fmt.Println("ordered:", ordered)
	fmt.Println("first:", codes[0])
	fmt.Println("has missing_event_date:", containsCode(codes, gi.CodeMissingEventDate))
	// Output:
	// codes: 12
	// ordered: true
	// first: ambiguous_team_alias
	// has missing_event_date: true
}

// containsCode reports whether a code list holds one code.
func containsCode(codes []gi.DiagnosticCode, want gi.DiagnosticCode) bool {
	for _, c := range codes {
		if c == want {
			return true
		}
	}
	return false
}

// ExampleFingerprint shows the stable event identity a consumer stores. The
// digest is only stable when the event is fully resolved; an unresolved event
// reports that instead of inventing an identity.
func ExampleFingerprint() {
	a := t38Article("a", gi.NFL,
		"Dolphins place Malik Washington on injured reserve",
		"The Miami Dolphins placed wide receiver Malik Washington on injured reserve.", t38Day)
	a.EventDate = "2026-12-01"

	e, _ := gi.New(gi.DefaultConfig())
	f, err := e.Extract(a)
	if err != nil {
		panic(err)
	}
	for _, ev := range f.Events {
		id, ok := gi.Fingerprint(ev)
		fmt.Println("stable:", ok)
		fmt.Println("length:", len(id))
	}

	// The same article without the date hint produces no stable identity.
	b := t38Article("b", gi.NFL,
		"Dolphins place Malik Washington on injured reserve",
		"The Miami Dolphins placed wide receiver Malik Washington on injured reserve.", t38Day)
	g, err := e.Extract(b)
	if err != nil {
		panic(err)
	}
	for _, ev := range g.Events {
		_, ok := gi.Fingerprint(ev)
		fmt.Println("unresolved is not stable:", !ok)
	}
	// Output:
	// stable: true
	// length: 64
	// unresolved is not stable: true
}

// Example_candidateIndexIsAReviewAid shows the index as the contract intends:
// a bounded retrieval aid for a human reviewer, never a source of automatic
// matches. Retrieve excludes the querying article, so an index of one article
// returns nothing.
func Example_candidateIndexIsAReviewAid() {
	index := gi.NewBoundedCandidateIndex(gi.CandidateIndexConfig{Capacity: 8, TopK: 3})

	e, _ := gi.New(gi.DefaultConfig())
	a := t38Article("a", gi.NFL,
		"Dolphins place Malik Washington on injured reserve",
		"The Miami Dolphins placed wide receiver Malik Washington on injured reserve.", t38Day)
	a.EventDate = "2026-12-01"
	f, err := e.Extract(a)
	if err != nil {
		panic(err)
	}

	index.Add(f)
	fmt.Println("querying the article just added:", reviewAids(index, f))

	b := t38Article("b", gi.NFL,
		"Malik Washington to injured reserve for Miami",
		"Miami Dolphins wide receiver Malik Washington was placed on injured reserve.", t38Day)
	b.EventDate = "2026-12-01"
	g, err := e.Extract(b)
	if err != nil {
		panic(err)
	}
	index.Add(g)
	fmt.Println("indexed:", index.Len())
	fmt.Println("candidates for a:", reviewAids(index, f))
	// Output:
	// querying the article just added: 0
	// indexed: 2
	// candidates for a: 1
}

// reviewAids reports how many stored articles a reviewer should look at for one
// extracted article. Taking gi.CandidateIndex as the parameter type is the
// point: the facade name is the type a consumer writes, so code written against
// it keeps compiling when the implementation changes.
func reviewAids(index gi.CandidateIndex, f gi.Features) int {
	return len(index.Retrieve(f, 3))
}

// Example_provenanceIsInspectiable shows how a consumer answers "which
// catalogue and taxonomy produced this result" without parsing prose. The
// digests are pure functions of the configuration, so the same inputs always
// yield the same record and a stored record can be compared later.
func Example_provenanceIsInspectiable() {
	e, _ := gi.New(gi.DefaultConfig())
	p := e.Provenance()
	fmt.Println("config version:", p.ConfigVersion)
	fmt.Println("fingerprint scheme:", p.FingerprintVersion)
	// The taxonomy version is a documented constant with a stable prefix.
	fmt.Println("taxonomy major:", strings.Split(p.TaxonomyVersion, ".")[0])
	// A truncated catalogue would be visible here without hashing anything.
	fmt.Println("catalogue sizes bounded:", p.Teams > 0 && p.Rules > 0 && p.Roles > 0)
	// The digests are stable across two engines built from one configuration.
	again, _ := gi.New(gi.DefaultConfig())
	fmt.Println("reproducible:", again.Provenance().ConfigSHA256 == p.ConfigSHA256)
	fmt.Println("digest length:", len(p.ConfigSHA256))
	// Output:
	// config version: 1
	// fingerprint scheme: 1
	// taxonomy major: 1
	// catalogue sizes bounded: true
	// reproducible: true
	// digest length: 64
}
