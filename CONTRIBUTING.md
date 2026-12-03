# Contributing to gridiron-intelligence

Thank you for your interest in contributing to gridiron-intelligence! Before contributing, please read these guidelines.

## Project Scope

gridiron-intelligence is an **experimental** deterministic Go library for American football event extraction, matching, and conservative story clustering. It supports NFL, NCAA, CFL, and UFL competition identifiers.

### Mandatory Requirements

- **English-language input only**: All text processing assumes English content. Other languages are not supported.
- **Mandatory competition specification**: Every article must declare its competition (NFL, NCAA, CFL, UFL). The library does not infer this.
- **No person or coach catalogue**: The library does not maintain or look up player, coach, or team rosters. Use provided seed data in `catalog/` but do not expect these to be comprehensive.
- **No LLM usage**: The library is entirely deterministic. No machine learning or large language models are used.
- **No persistence or scraping dependencies**: The library is stateless and does not store data. It does not support web scraping. Consumers handle persistence, scraping, and data collection outside the library.

## How to Contribute

### Reporting Bugs

Open an issue on GitHub with:
- Clear description of the bug
- Steps to reproduce
- Expected and actual behavior
- Version information (Go version, platform)

### Suggesting Features

Open an issue with:
- Problem statement
- Proposed solution
- Use case or example
- Any relevant references

### Submitting Pull Requests

1. Fork the repository
2. Create a branch from `main`
3. Make your changes
4. Run the local quality checks (mirrors CI):
   ```sh
   test -z "$(gofmt -l .)"
   go vet ./...
   go test -race ./...
   go test -coverprofile=coverage.out .   # core package: must stay >= 85%
   ```
5. Submit a pull request with a clear description

### Code Style

- Follow Go formatting standards (`gofmt`)

## Quality Gates

CI runs on every pull request and push to `main`:

- **Quality job**: `gofmt` verification, `go vet`, full test suite with `-race`, and a statement-coverage gate of at least **85% for the core package** (repository root).
  - Intentional exclusion: `cmd/gridiron-intelligence` is a thin CLI wrapper (flag parsing and stdin/stdout JSON plumbing) and is not subject to the coverage gate; all behavior is tested through the core library.
- **Lint job**: pinned `golangci-lint` with `errcheck` on top of the standard linters (see `.golangci.yaml`).
- **Security job**: pinned `gosec` static analysis and `go mod verify`. The project has no external Go dependencies today; `go mod verify` guards against dependency tampering if modules are added later.
- **Build matrix**: Linux (`ubuntu-latest`, amd64) and macOS (`macos-latest`, ARM64) native builds with tests, plus cross-compilation checks for `linux/arm64`, `linux/amd64`, `darwin/arm64`, and `darwin/amd64`.

All third-party actions are pinned to commit SHAs (the version tag is kept in a trailing comment), workflows run with least-privilege permissions (`contents: read`), and Dependabot is configured for the `gomod` and `github-actions` ecosystems.
- Write clear, concise comments
- Add tests for new functionality
- Keep functions focused and small
- Document complex logic

### Pull Request Process

1. Ensure all tests pass
2. Update documentation if needed
3. Include a description of changes
4. Reference any related issues
5. Wait for maintainer review

## Code of Conduct

Be respectful and inclusive in all interactions. Constructive feedback is appreciated.

## Questions?

Open an issue for any questions about contributing.
