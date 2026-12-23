---
name: update-dependencies
description: Update this project's Go module dependencies, including major-version upgrades. Covers surveying what is outdated, routine minor/patch updates with go get, major version path upgrades guided by changelogs, and the full verification pass (fmt, golangci-lint, race tests, govulncheck, go-licenses, build, live check). Use whenever the user wants to update or upgrade Go modules, go.mod or go.sum, asks what is outdated, mentions a govulncheck vulnerability or go-licenses failure, or has a Dependabot pull request failing CI.
---

# Update dependencies

The goal is the newest versions of every Go module with `covers` behavior unchanged and every
check green. Updates proceed in small, verified steps so regressions are immediately obvious.

## Background

- `go.mod` pins exact minimum versions; `go.sum` records cryptographic checksums.
- Major upgrades in Go v2+ modules change the import path suffix (`/v2`, `/v3`).
- `go.mod` stays lean: developer tools (`golangci-lint`, `govulncheck`, `go-licenses`) are not
  added as `tool` directives so `go install github.com/zunh-dev/album-covers/cmd/covers@latest`
  and `go-licenses` stay minimal.
- Dependabot opens weekly PRs for compatible module updates and GitHub Actions.

## Workflow

### 1. Start from a clean state

Run `git status --short`. If there are unrelated uncommitted changes, inform the user first.
Confirm `go test -race ./...` passes before touching `go.mod`.

### 2. Survey

```sh
.claude/skills/update-dependencies/scripts/outdated.sh
```

Show the user the plan: direct and indirect updates, any major upgrades, and any vulnerabilities
flagged by `govulncheck ./...`.

### 3. Compatible updates

```sh
go get -u ./...
go mod tidy
```

Inspect `git diff go.mod` for any newly added transitive dependencies. Check
[references/module-notes.md](references/module-notes.md) for behaviors the codebase relies on,
then run the verification pass (step 5).

### 4. Major upgrades, one module at a time

For any v2+ major upgrade:

1. Read the release notes and compare against [references/module-notes.md](references/module-notes.md).
2. Update the import paths and `go get <module>/vN@latest && go mod tidy`.
3. Migrate call sites cleanly while keeping CLI behavior, flags, exit codes, and error messages
   identical.
4. Run the verification pass (step 5).

### 5. Verify

```sh
go mod verify
go mod tidy -diff
golangci-lint fmt --diff
golangci-lint run
go test -race -count=1 ./...
go test -tags=live -c -o /dev/null ./internal/app
govulncheck ./...
go-licenses check ./cmd/covers --disallowed_types=forbidden,restricted,reciprocal,unknown
go build -trimpath -o /tmp/covers ./cmd/covers && /tmp/covers --version && rm -f /tmp/covers
```

- **Live check.** After changes touching `x/term` or HTTP/TLS behavior, also run
  `go test -tags=live -v ./internal/app -run TestLiveTidal` if TIDAL credentials are configured.

### 6. Report

Summarize:
- updated modules (`from → to`);
- any code or license changes;
- verification results (including whether live tests ran).
