// Package gridironintelligence is an experimental deterministic Go library
// for American football news event extraction, matching and conservative
// story clustering. It supports NFL, NCAA, CFL and UFL competition
// identifiers. No player or coach catalogue, LLM, external service,
// database or third-party dependency is required.
//
// This root package is the public API: a thin facade over the internal
// packages of the core. All implementation lives under internal/ in a
// hexagonal layout — domain, normalization, validation, catalog, rules,
// extraction, matching, observed and engine (see ARCHITECTURE.md). Everything
// is deterministic: no I/O, no clocks, no randomness, no external services
// and no learned models.
//
// The optional observed-person context index (NewBoundedObservedPersonIndex,
// NoopObservedPersonIndex) is a separate, consumer-owned component (boundary
// B8): a bounded store of caller-supplied, time-bounded observations used as
// hints only to disambiguate short person mentions. It is never consulted by
// the extraction core — core extraction is identical with it disabled — and
// it takes explicit time arguments, so the core never reads the wall clock.
package gridironintelligence
