# Contributing

## Setup

Install [Go](https://go.dev/dl/) (the minimum Go version and pinned patch toolchain are declared
in `go.mod`).

For linting, vulnerability scanning, and license checks, install:

```sh
go install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@v2.16.0
go install golang.org/x/vuln/cmd/govulncheck@latest
go install github.com/google/go-licenses/v2@v2.0.1
```

## Everyday commands

```sh
go run ./cmd/kansi https://tidal.com/artist/3974492    # run from source
go test -race ./...                                     # all offline tests
golangci-lint run                                       # lints + static analysis + gosec + modernize
golangci-lint fmt                                       # format (gofmt -s + goimports)
govulncheck ./...                                       # call-graph vulnerability scan
go-licenses check ./cmd/kansi --disallowed_types=forbidden,restricted,reciprocal,unknown
go test -tags=live -v ./internal/app -run TestLive      # against the real APIs (needs credentials)
```

CI (`.github/workflows/ci.yml`) runs on [Blacksmith](https://www.blacksmith.sh/) runners and
checks module tidiness, `golangci-lint` (including formatting), tests with `-race` on Linux,
macOS and Windows, live-test compilation, binary smoke tests, `go mod verify`, `govulncheck`,
and `go-licenses`.

## Website

The promo page and command reference live in `site/`. The directory is ready to serve as
static files, with no build step or external runtime dependencies. Preview it locally with
`python3 -m http.server 4318 --bind 127.0.0.1 --directory site` and open
[localhost](http://127.0.0.1:4318/).

Keep the sample output in sync with `docs/demo.svg` and the JSON examples in the README.
Check the four examples, command copying, install tabs, setup details and both themes at
desktop and mobile widths. With JavaScript off, all commands and install methods remain visible.
Geist and Geist Mono are bundled with their OFL licenses. The original lake illustration
is a generated asset. The vinyl record is CSS.

Cloudflare Workers Builds watches `zunh-dev/kansi`. Every push to `main` automatically
deploys [kansi.zunh.dev](https://kansi.zunh.dev/). Pushes to other branches create
previews. Check the Cloudflare build for the commit before reviewing its preview.

The `kansi` Worker runs from the repository root with an empty build command. Cloudflare
runs `npx -y wrangler@4 deploy` for production and `npx -y wrangler@4 preview` for branches.
`wrangler.jsonc` publishes only `site/` and includes the empty `previews` block required
for branch previews.

Before switching the install instructions from `@main` to `@latest`, verify the latest
release has all six Kansi archives and `go install github.com/zunh-dev/kansi/cmd/kansi@latest`
resolves the renamed module.

## Releasing

Releases are built and published by `.github/workflows/release.yml` when a version tag is pushed.

1. Make sure `main` is up to date and CI has passed on the commit you want to release.
2. Tag the commit on `main` and push the tag:
   ```sh
   git switch main && git pull
   git tag -a v0.5.0 -m "kansi 0.5.0"
   git push origin v0.5.0
   ```
3. The workflow checks that the tag's release isn't published yet, that the tag is valid semver,
   that the tagged commit is on `main`, and that CI passed on it (waiting if CI is still running).
   It then builds static (`CGO_ENABLED=0`, `-trimpath`) `kansi` binaries for Linux (amd64 and
   arm64), macOS (arm64 and amd64), and Windows (amd64 and arm64), injects the version via
   `-ldflags`, smoke-tests each runnable binary (macOS amd64 under Rosetta), attests each archive's
   build provenance, and publishes the release with `SHA256SUMS` and notes generated from merged
   pull requests.
4. To add your own notes, edit the release once it's published. The title and notes of an
   immutable release can still be changed.

If the workflow fails before it publishes, nothing has been released yet. Fix the cause, then
delete the tag and push it again on the right commit:

```sh
git push origin :refs/tags/v0.5.0 && git tag -d v0.5.0
```

Don't publish the release yourself on GitHub's release page, even when the workflow failed.
A release published there is immutable at once: it has no binaries, and its tag can't be moved
or reused. While it is the Latest release, the README's install links return 404. If that
happens anyway, mark the previous release as Latest (`gh release edit v0.4.0 --latest`), add a
note to the empty release, and release the next version.

A tag with a pre-release suffix, such as `v0.5.0-rc.1`, is published as a pre-release. Only the
newest stable version becomes the Latest release, so a fix for an older line doesn't replace it.
If the publish job fails, re-run it: it picks up the draft release from the failed attempt.

Pull requests that change the release workflow, `go.mod`, or `go.sum` run the builds as a dry run,
so an update that breaks a release target shows up before the next tag. The dry run doesn't attest
or publish.

Archive names contain no version (`kansi-<os>-<arch>.tar.gz`, or `.zip` for Windows), so
`releases/latest/download/…` links in the README always point at the newest release. The README
in each archive links to the other repository files on GitHub.
Only repository admins can create `v*` tags, and published releases are immutable.

## Keeping up to date

Dependabot opens weekly pull requests for Go module updates and GitHub Actions updates.
Major module upgrades and Go toolchain updates can be done with the two Claude Code skills,
which also serve as plain checklists:

- `.claude/skills/update-dependencies/` covers Go module updates and major upgrades.
  `scripts/outdated.sh` lists outdated direct dependencies; `references/module-notes.md` lists
  what the code relies on in each module.
- `.claude/skills/update-go-toolchain/` covers the `go` and `toolchain` directives in `go.mod`,
  `golangci-lint` upgrades, and `go fix` / `modernize`.

## How it works

```text
cmd/kansi ──▶ cli ──▶ app ──▶ config ──▶ providers/{spotify,tidal} ──▶ albums.Select ──▶ output
                │       │     (env,        (over httpclient,             (filter, dedupe,  (text or
                │       │      config.toml) with retries)                 classify, sort)   JSON)
                │       └──▶ clipboard (--copy) / progress (spinner & retry notices)
                └──▶ setup (interactive `kansi setup` writing config.toml with 0600 permissions)
```

| Package                   | Responsibility                                                                               |
| ------------------------- | -------------------------------------------------------------------------------------------- |
| `cmd/kansi`              | Thin binary entrypoint: signal-aware `context.Context` and `os.Exit` with `cli.Execute`.      |
| `internal/cli`            | Flag parsing (`pflag`), `setup` subcommand routing, usage validation (exit code 2), help/version text, broken-pipe check. |
| `internal/setup`          | Interactive `kansi setup` prompts (with masked TTY secret input) writing `config.toml` atomically with `0600` permissions. |
| `internal/app`            | `Run`: orchestrates one invocation from config to output or clipboard. `Config` injects everything that differs between production and tests. |
| `internal/link`           | Artist and TIDAL album link parsing and validation.                                          |
| `internal/catalog`        | Service-neutral domain types (`Service`, `Artist`, `Release`, `Image`, `Formats`, `Include`). |
| `internal/config`         | Layered config and credential lookup (env → per-user `config.toml`), TOML load/save, and secret-safe formatting/errors. |
| `internal/providers`      | Shared OAuth 2.0 client-credentials token flow and error mapping; `spotify` and `tidal` subpackages turn each API into `catalog.Catalog`. |
| `internal/httpclient`     | Context-aware HTTP client with 429/5xx retries (`Retry-After` + exponential backoff), `encoding/json/v2` decoding, and readable error extraction. |
| `internal/albums`         | Pure selection pipeline: best cover, live-album heuristic, deduplication (keeping best audio quality), audio badges, chronological sorting. |
| `internal/output`         | Text and `encoding/json/v2` JSON rendering, summary lines, and `--copy` confirmations.       |
| `internal/clipboard`      | `--copy` via platform utilities (`pbcopy`, `clip` with UTF-16LE BOM, `wl-copy`/`xclip`/`xsel`). |
| `internal/progress`       | TTY Braille spinner and non-TTY retry notices on stderr.                                     |
| `internal/style`          | Color policy (`auto`/`always`/`never`, TTY detection via `x/term`, `NO_COLOR`) and minimal ANSI styles. |
| `internal/version`        | Version resolution (`-ldflags` > `debug.ReadBuildInfo` > `"dev"`).                           |

Provider notes (request flow, page sizes, rate limits, quirks) live in the package docs of
`internal/providers/spotify/spotify.go` and `internal/providers/tidal/tidal.go`.

## Tests

- **Unit tests** live next to the code (`*_test.go`) and run in parallel (`t.Parallel()`).
- **HTTP, provider, and end-to-end app tests** use in-memory `http.RoundTripper` handlers backed
  by `net/http/httptest` and recorded responses in `testdata/fixtures/`. They verify request
  paths, query parameters, headers, and retry behavior without touching the network.
- **`cmd/kansi/main_test.go`** builds and runs the real `kansi` binary to verify CLI flags,
  exit codes, and error messages.
- **`internal/progress/progress_test.go`** uses Go's `testing/synctest` for deterministic,
  instant spinner tests with zero real sleeps.
- **`internal/app/live_test.go`** (`//go:build live`) talks to the real services on request via
  `go test -tags=live -v ./internal/app -run TestLive`.

Fixtures are trimmed copies of real responses with a fictional artist ("The Test Pilots"). When an
API changes, record a fresh response, trim it, and keep the IDs consistent with the tests.

## Conventions

- Keep `golangci-lint run` and `golangci-lint fmt --diff` completely clean.
- Use Go 1.27 standard library features (`encoding/json/v2`, `errors.AsType`, `testing/synctest`,
  `strings.SplitSeq`, `slices`, `maps`, `new(expr)`).
- Propagate `context.Context` through all network and subprocess calls.
- Errors that reach the user have complete, friendly messages.
- Never print or log credential values. `config.Credentials` and `config.ServiceConfig` redact the
  secret in `String`, `GoString`, and `LogValue`, and TOML parse errors omit offending line text.
- No network access in regular tests; use `httptest` handlers and `testdata/fixtures/`.
- Keep `README.md` written for end users; put developer documentation here.
