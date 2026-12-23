---
name: update-go-toolchain
description: Update the Go version and pinned toolchain in go.mod, keep golangci-lint and CI aligned, and apply modern Go idioms with go fix / modernize. Use whenever the user wants a newer Go release, mentions a Go stdlib CVE in govulncheck, asks to update toolchain or golangci-lint, or wants to adopt newer Go language or stdlib features.
---

# Update the Go toolchain

This project tracks Go versions in two lines of `go.mod`:

| Directive | Example | Meaning | When to change |
| --------- | ------- | ------- | -------------- |
| `go` | `go 1.27` | Minimum Go language and standard library version required to build `covers`. | When adopting a new language/stdlib feature or a dependency requires it. |
| `toolchain` | `toolchain go1.27.5` | Exact patched Go toolchain used by CI (`actions/setup-go` reads `go.mod`) and local dev. | On every new Go patch or minor release (especially security fixes flagged by `govulncheck`). |

## Patch or minor Go update

1. **Start clean:** `git status --short` and `go test -race ./...`.
2. **Update `go.mod`:**
   - Patch release (e.g. `1.27.5 → 1.27.6`): `go mod edit -toolchain=go1.27.6`.
   - Minor release (e.g. `1.27 → 1.28`): `go mod edit -go=1.28 -toolchain=go1.28.0`.
3. **Check `golangci-lint` compatibility:**
   - Ensure the pinned `golangci-lint` version in `.github/workflows/ci.yml` and `CONTRIBUTING.md`
     supports the new Go release; bump it if needed.
4. **Apply modernizers (for minor releases):**
   - Run `go fix ./...` and `golangci-lint run` to pick up new `modernize` / `vet` analyzers.
5. **Verify:**
   ```sh
   go mod tidy -diff
   golangci-lint fmt --diff
   golangci-lint run
   go test -race -count=1 ./...
   go test -tags=live -c -o /dev/null ./internal/app
   govulncheck ./...
   go-licenses check ./cmd/covers --disallowed_types=forbidden,restricted,reciprocal,unknown
   ```
6. **Check `README.md`** if the minimum Go version in "Install with Go" changed.
7. **Report** the version bump, any new lint/modernize changes, and verification results.
