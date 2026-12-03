# Security Policy

## Supported Versions

This library is experimental and not intended for production use. There is no official support policy.

## Reporting a Vulnerability

gridiron-intelligence is currently a proof of concept with no security team. If you discover a vulnerability:

1. Open an issue on GitHub to report the vulnerability
2. Provide clear reproduction steps
3. Describe the potential impact
4. Include any suggested fixes

## Known Security Considerations

- **No input validation beyond basic rules**: The library assumes input text is clean and pre-processed. Malformed input may cause regex compilation errors.
- **No rate limiting or throttling**: The library is designed for batch processing, not high-volume or network-bound scenarios.
- **No sanitization**: Output may contain extracted names and teams as provided in input. Consumers should sanitize output for external use.
- **Deterministic but not perfect**: The library may produce false positives or false negatives in event extraction. Results should always be verified before use in automated systems.
- **Go version requirements**: Uses Go 1.23+. Running on unsupported Go versions may cause security or compatibility issues.

## Disclaimer

gridiron-intelligence is provided AS IS without warranty. Use at your own risk. The library is not intended for:
- High-volume production systems
- Automated decision-making without human review
- Systems requiring guaranteed accuracy or completeness
- Processing sensitive or personal data without additional security measures
