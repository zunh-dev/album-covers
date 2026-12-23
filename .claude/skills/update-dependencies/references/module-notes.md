# What this project relies on, per Go module

When a module gets an update or major upgrade, compare its changelog against these notes.

## Runtime dependencies (shipped in `covers`)

### `github.com/spf13/pflag` (`internal/cli`)
- `pflag.NewFlagSet("covers", pflag.ContinueOnError)` with `SetOutput(io.Discard)` so all usage
  errors are formatted and routed cleanly through `cli.Execute` with exit code 2.
- Custom `pflag.Value` types for `-i/--include`, `-c/--country`, `-f/--format`, and `--color`.
- Flags interspersed before or after the positional `<LINK>` argument (e.g.
  `covers spotify:artist:abc -i eps -q`).
- `fs.Changed("format")` to detect `--json` + `--format` conflict.
- Zero transitive dependencies; BSD-3-Clause license.
- Guarded by: `internal/cli/cli_test.go`, `cmd/covers/main_test.go`.

### `golang.org/x/term` (`internal/style`)
- `term.IsTerminal(int(fd))` for cross-platform TTY detection (macOS, Linux, Windows), driving
  `--color=auto` and the stderr spinner in `internal/progress`.
- Pulls only `golang.org/x/sys` (BSD-3-Clause).
- Check by hand after upgrades: run `script -q /dev/null go run ./cmd/covers <link>` to verify
  color styling and spinner drawing/clearing in a real PTY.

## Test-only dependencies (never shipped in `covers`)

### `github.com/google/go-cmp`
- `cmp.Diff` and `cmp.AllowUnexported` for readable structural test diffs.
- Zero transitive dependencies; BSD-3-Clause license.
