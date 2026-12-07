# Contributing to FastView

Thanks for your interest in contributing to FastView!

## Guidelines

- **Pure Go (`CGO_ENABLED=0`)**: Keep all code and dependencies pure Go so Linux, macOS, and Windows binaries cross-compile cleanly without CGO toolchains.
- **Simple and focused**: Prefer small, straightforward changes over heavy abstractions.
- **Tests**: Add or update unit tests and headless `ui.NewTester` tests for new behavior.

## Local Workflow

```sh
go vet ./...
go test -count=1 ./...
CGO_ENABLED=0 go build -o bin/fastview .
```

## Pull Requests & Issues

1. Check existing [GitHub Issues](https://github.com/SaifOmar/FastView/issues) before starting a larger feature or adapter.
2. Fork the repository and create a topic branch off `main`.
3. Run `go vet ./...` and `go test -count=1 ./...` before opening a pull request.
4. Keep PRs scoped to one issue or fix with a concise description of the change.

## License

By contributing to FastView, you agree that your contributions will be licensed under the [MIT License](LICENSE).
