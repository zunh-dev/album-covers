---
description: Project conventions for the album-covers Go CLI.
globs: "*.go, go.mod, .golangci.yml, README.md, CONTRIBUTING.md"
alwaysApply: true
---

`covers` is a small Go 1.27 CLI that prints album and cover links for a Spotify or TIDAL artist
(or the cover link for one TIDAL album). `CONTRIBUTING.md` describes the architecture; the
provider packages document each API's quirks.

- Minimum Go version and pinned patch toolchain live in `go.mod` (`go` and `toolchain`). Prefer
  idiomatic Go 1.27 stdlib features (`encoding/json/v2`, `errors.AsType`, `testing/synctest`,
  `strings.SplitSeq`, `slices`, `maps`, `new(expr)`).
- `cmd/covers/main.go` stays thin. `internal/app.Run` receives everything that differs between
  production and tests through `app.Config` (credentials, endpoints, retry policy, HTTP transport,
  clipboard) and `app.Streams`.
- Propagate `context.Context` through all HTTP requests, retry sleeps, and clipboard subprocesses.
- Never call real APIs from regular tests. Use in-memory `net/http/httptest` transports with
  recorded responses in `testdata/fixtures/`. Live checks belong in `internal/app/live_test.go`
  behind `//go:build live`.
- Errors the user may see are typed errors with complete, friendly messages. Usage errors exit 2;
  runtime errors exit 1; broken stdout pipes exit 0 silently.
- Credentials and default country come from environment variables or the per-user `config.toml`
  (`~/.config/album-covers/config.toml` on macOS/Linux honoring `XDG_CONFIG_HOME`,
  `%APPDATA%\album-covers\config.toml` on Windows), configurable via `covers setup`. Never print
  or log secrets, never commit real ones, and never echo offending TOML line text in parse errors.
- Keep `README.md` for end users; developer documentation goes in `CONTRIBUTING.md`.
- Keep runtime dependencies minimal and permissively licensed (checked by `go-licenses`).
- Before committing: `golangci-lint fmt`, `golangci-lint run`, `go test -race ./...`,
  `go mod tidy -diff`, `govulncheck ./...`, and
  `go-licenses check ./cmd/covers --disallowed_types=forbidden,restricted,reciprocal,unknown`.
- Updating Go modules or the Go toolchain: follow `.claude/skills/update-dependencies/SKILL.md`
  and `.claude/skills/update-go-toolchain/SKILL.md`.

## Common commands

```sh
go run ./cmd/covers "<artist link>"
go test -race ./...
golangci-lint run
golangci-lint fmt
govulncheck ./...
go-licenses check ./cmd/covers --disallowed_types=forbidden,restricted,reciprocal,unknown
go test -tags=live -v ./internal/app -run TestLive
```
