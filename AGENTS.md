# Repository Guidelines

## Project Structure & Module Organization

This repository is a small Go module for `github.com/jonaylor89/LoadBalancer`. The application code lives in `main.go` and defines the backend pool, health checks, retry handling, and HTTP reverse proxy entrypoint. `go.mod` pins the module to Go 1.13. Runtime packaging is handled by `Dockerfile`, and `docker-compose.yml` provides a local load-balancer plus three sample backend services. CI definitions live under `.github/workflows/`. There are currently no checked-in assets or test files.

## Build, Test, and Development Commands

- `go build -v .`: builds the local `main` package, matching the Go CI workflow.
- `go run . --backends=http://localhost:3031,http://localhost:3032`: runs the load balancer on the default port `3030`.
- `go run . --port=8080 --backends=http://localhost:3031`: runs on a custom port.
- `go test ./...`: runs all Go tests; this is currently expected to report no test files until tests are added.
- `docker build -t simple-lb .`: builds the multi-stage container image.
- `docker compose up --build`: starts the load balancer and sample `strm/helloworld-http` backends from Compose.

## Coding Style & Naming Conventions

Use `gofmt` on all Go changes before committing. Keep indentation tab-based as produced by `gofmt`. Follow existing Go naming: exported types and methods use PascalCase (`ServerPool`, `HealthCheck`), unexported helpers use camelCase (`isBackendAlive`, `healthCheck`). Prefer small functions that keep load-balancing, health-checking, and proxy error handling responsibilities clear.

## Testing Guidelines

Add Go tests beside the code as `*_test.go` files. Prefer table-driven tests for pool selection, retry counters, and backend status transitions. For HTTP behavior, use `net/http/httptest` rather than external services. Run `go test ./...` before opening a PR, and include any manual Docker Compose verification when touching container or networking behavior.

## Commit & Pull Request Guidelines

Recent history uses short, direct commit messages such as `Update README.md` and `update go version`; keep commits concise and focused. Pull requests should include a brief summary, the commands run (`go test ./...`, `docker compose up --build` when relevant), and any linked issue or TODO item. Include logs or screenshots only when they clarify runtime behavior.

## Security & Configuration Tips

Do not commit secrets or private backend URLs. Treat `--backends` values as deployment configuration, and prefer local example hosts in documentation. When changing retry or health-check timing, document the operational effect in the PR because those values affect traffic routing and backend recovery.
