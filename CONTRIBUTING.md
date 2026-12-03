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
4. Run tests locally:
   ```sh
   go test ./...
   go test -race ./...
   go vet ./...
   ```
5. Submit a pull request with a clear description

### Code Style

- Follow Go formatting standards (`go fmt`)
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
