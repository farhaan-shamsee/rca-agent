# Contributing to RCA Agent

Thank you for your interest in contributing to RCA Agent! This document provides guidelines for contributing.

## Reporting Issues

- Use [GitHub Issues](https://github.com/farhaan-shamsee/rca-agent/issues) to report bugs or request features.
- Include steps to reproduce, expected behavior, and actual behavior.
- For bugs, include your Go version (`go version`) and OS.

## Submitting Changes

1. Fork the repository and create a branch from `main`.
2. Make your changes and ensure tests pass:
   ```bash
   make all    # runs go vet, go test -race, and build
   ```
3. Add tests for new functionality.
4. Open a pull request with a clear description of the change.

## Code Style

- Follow standard Go conventions (`go fmt`, `go vet`).
- Use table-driven tests where appropriate.
- Keep functions focused and interfaces small.

## Development Setup

```bash
# Clone and build
git clone https://github.com/farhaan-shamsee/rca-agent.git
cd rca-agent
make build

# Run tests
make test

# Run all checks
make all
```

## License

By contributing, you agree that your contributions will be licensed under the [Apache License 2.0](LICENSE).
