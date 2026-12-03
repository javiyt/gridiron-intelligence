// Package gridironintelligence is an experimental deterministic Go library
// for American football news event extraction, matching and conservative
// story clustering. It supports NFL, NCAA, CFL and UFL competition
// identifiers. No player or coach catalogue, LLM, external service,
// database or third-party dependency is required.
//
// This root package is the public API: a thin facade over the internal
// packages of the core. All implementation lives under internal/ in a
// hexagonal layout — domain, normalization, validation, catalog, rules,
// extraction, matching and engine (see ARCHITECTURE.md). Everything is
// deterministic: no I/O, no clocks, no randomness, no external services
// and no learned models.
package gridironintelligence
