# What this project relies on, per Go module

When a module gets an update or major upgrade, compare its changelog against these notes.

## Runtime dependencies (shipped in `kansi`)

### `github.com/spf13/pflag` (`internal/cli`)
- `pflag.NewFlagSet("kansi", pflag.ContinueOnError)` with `SetOutput(io.Discard)` so all usage
  errors are formatted and routed cleanly through `cli.Execute` with exit code 2.
- Custom `pflag.Value` types for `-i/--include`, `-c/--country`, `-f/--format`, and `--color`.
- Flags interspersed before or after the positional `<LINK>` argument (e.g.
  `kansi spotify:artist:abc -i eps -q`).
- `fs.Changed("format")` to detect `--json` + `--format` conflict.
- Zero transitive dependencies; BSD-3-Clause license.
- Guarded by: `internal/cli/cli_test.go`, `cmd/kansi/main_test.go`.

### `github.com/BurntSushi/toml` (`internal/config`)
- `toml.Decode` + `meta.Undecoded()` to parse `config.toml` and reject unknown keys without
  echoing values.
- `toml.ParseError.Position.Line` to report syntax error line numbers without leaking secrets
  (never call `ErrorWithPosition()` / `ErrorWithUsage()` on user credential files).
- `toml.NewEncoder` to serialize `config.toml` cleanly in `SaveFile`.
- Zero transitive dependencies; MIT license.
- Guarded by: `internal/config/config_test.go`, `internal/setup/setup_test.go`, `cmd/kansi/main_test.go`.

### `golang.org/x/term` (`internal/style`, `internal/setup`)
- `term.IsTerminal(int(fd))` for cross-platform TTY detection (macOS, Linux, Windows), driving
  `--color=auto`, the stderr spinner in `internal/progress`, and secret masking in `kansi setup`.
- `term.ReadPassword(fd)` for hidden secret entry in `kansi setup`.
- Pulls only `golang.org/x/sys` (BSD-3-Clause).
- Check by hand after upgrades: run `script -q /dev/null go run ./cmd/kansi <link>` to verify
  color styling and spinner drawing/clearing in a real PTY.

## Test-only dependencies (never shipped in `kansi`)

### `github.com/google/go-cmp`
- `cmp.Diff` and `cmp.AllowUnexported` for readable structural test diffs.
- Zero transitive dependencies; BSD-3-Clause license.
