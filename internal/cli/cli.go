// Package cli parses command-line flags and executes a covers invocation.
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/pflag"

	"github.com/zunh-dev/album-covers/internal/app"
	"github.com/zunh-dev/album-covers/internal/catalog"
	"github.com/zunh-dev/album-covers/internal/config"
	"github.com/zunh-dev/album-covers/internal/link"
	"github.com/zunh-dev/album-covers/internal/output"
	"github.com/zunh-dev/album-covers/internal/progress"
	"github.com/zunh-dev/album-covers/internal/setup"
	"github.com/zunh-dev/album-covers/internal/style"
	"github.com/zunh-dev/album-covers/internal/version"
)

const (
	exitOK        = 0
	exitFailure   = 1
	exitUsage     = 2
	exitInterrupt = 130
)

const helpText = `List an artist's albums with links to the albums and their cover art,
or print the cover link of one TIDAL album.

Usage: covers [OPTIONS] <LINK>
       covers setup

Commands:
  setup   Interactively configure TIDAL/Spotify credentials and catalog country

Arguments:
  <LINK>  Link to an artist on Spotify or TIDAL, or to an album on TIDAL (see the examples below)

Options:
  -i, --include <TYPES>  Also list other release types (comma-separated; for artist links)
                         [possible values: eps, singles, compilations, all]
  -c, --country <CODE>   Catalog country, a two-letter code like FI or DE; availability and
                         album links differ by country [default: config.toml / COVERS_COUNTRY, or else US]
  -f, --format <FORMAT>  Output format [default: text] [possible values: text, json]
      --json             Same as --format json
      --copy             Copy the output to the clipboard instead of printing it, and say what was copied
  -q, --quiet            Print only the albums or the cover, without progress or summary on stderr
      --color <WHEN>     When to use colors [default: auto] [possible values: auto, always, never]
  -h, --help             Print help
  -V, --version          Print version

Examples:
  covers setup
  covers https://tidal.com/artist/3974492
  covers --include eps,singles https://open.spotify.com/artist/4Z8W4fKeB5YxbusRsdQVPb
  covers --json https://tidal.com/artist/3974492 | jq -r '.albums[].cover.url'
  covers --json --copy https://tidal.com/artist/3974492    (copies instead of printing)
  covers https://tidal.com/album/6674220/u    (prints just the album's cover link)

Credentials and settings:
  Run ` + "`covers setup`" + ` to create ~/.config/album-covers/config.toml (with 0600
  permissions). Environment variables (TIDAL_CLIENT_ID, TIDAL_CLIENT_SECRET,
  SPOTIFY_CLIENT_ID, SPOTIFY_CLIENT_SECRET, COVERS_COUNTRY) override config.toml.
`

const setupHelpText = `Interactively configure catalog country and TIDAL/Spotify credentials,
and save them to ~/.config/album-covers/config.toml (permissions 0600).

Usage: covers setup [OPTIONS]

Options:
      --color <WHEN>  When to use colors [default: auto] [possible values: auto, always, never]
  -h, --help          Print help
`

// UsageError indicates invalid command-line arguments (exit code 2).
type UsageError struct {
	Message string
	Err     error
}

func (e *UsageError) Error() string {
	return e.Message
}

func (e *UsageError) Unwrap() error {
	return e.Err
}

// Parsed holds the validated CLI flags and arguments.
type Parsed struct {
	Options     app.Options
	Color       style.ColorChoice
	Setup       bool
	ShowHelp    bool
	ShowVersion bool
}

// Parse parses command-line arguments (excluding the program name).
func Parse(args []string) (Parsed, error) {
	if len(args) > 0 && args[0] == "setup" {
		return parseSetup(args[1:])
	}

	fs := pflag.NewFlagSet("covers", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var (
		includeVal  includeFlag
		countryVal  countryFlag
		formatVal   = formatFlag(output.FormatText)
		colorVal    = colorFlag(style.ColorAuto)
		jsonFlag    bool
		copyFlag    bool
		quietFlag   bool
		helpFlag    bool
		versionFlag bool
	)

	fs.VarP(&includeVal, "include", "i", "Also list other release types")
	fs.VarP(&countryVal, "country", "c", "Catalog country code")
	fs.VarP(&formatVal, "format", "f", "Output format")
	fs.BoolVar(&jsonFlag, "json", false, "Same as --format json")
	fs.BoolVar(&copyFlag, "copy", false, "Copy the output to the clipboard")
	fs.BoolVarP(&quietFlag, "quiet", "q", false, "Suppress progress and summary")
	fs.Var(&colorVal, "color", "When to use colors")
	fs.BoolVarP(&helpFlag, "help", "h", false, "Print help")
	fs.BoolVarP(&versionFlag, "version", "V", false, "Print version")

	if err := fs.Parse(args); err != nil {
		return Parsed{}, &UsageError{Message: err.Error(), Err: err}
	}

	if helpFlag {
		return Parsed{ShowHelp: true}, nil
	}
	if versionFlag {
		return Parsed{ShowVersion: true}, nil
	}

	if jsonFlag && fs.Changed("format") {
		return Parsed{}, &UsageError{
			Message: "the argument '--json' cannot be used with '--format <FORMAT>'",
		}
	}

	pos := fs.Args()
	if len(pos) == 0 {
		return Parsed{}, &UsageError{
			Message: "the following required arguments were not provided:\n  <LINK>\n\nUsage: covers [OPTIONS] <LINK>\n\nFor more information, try '--help'.",
		}
	}
	if len(pos) > 1 {
		return Parsed{}, &UsageError{
			Message: fmt.Sprintf("unexpected argument %q found\n\nUsage: covers [OPTIONS] <LINK>\n\nFor more information, try '--help'.", pos[1]),
		}
	}

	parsedLink, err := link.Parse(pos[0])
	if err != nil {
		return Parsed{}, &UsageError{
			Message: fmt.Sprintf("invalid value %q for '<LINK>': %s", pos[0], err),
			Err:     err,
		}
	}

	format := output.Format(formatVal)
	if jsonFlag {
		format = output.FormatJSON
	}

	return Parsed{
		Options: app.Options{
			Link:    parsedLink,
			Include: includeVal.include,
			Country: string(countryVal),
			Format:  format,
			Copy:    copyFlag,
			Quiet:   quietFlag,
		},
		Color: style.ColorChoice(colorVal),
	}, nil
}

func parseSetup(args []string) (Parsed, error) {
	fs := pflag.NewFlagSet("covers setup", pflag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var (
		colorVal = colorFlag(style.ColorAuto)
		helpFlag bool
	)
	fs.Var(&colorVal, "color", "When to use colors")
	fs.BoolVarP(&helpFlag, "help", "h", false, "Print help")

	if err := fs.Parse(args); err != nil {
		return Parsed{}, &UsageError{Message: err.Error(), Err: err}
	}
	if helpFlag {
		return Parsed{Setup: true, ShowHelp: true}, nil
	}
	if pos := fs.Args(); len(pos) > 0 {
		return Parsed{}, &UsageError{
			Message: fmt.Sprintf("unexpected argument %q found\n\nUsage: covers setup [OPTIONS]\n\nFor more information, try 'covers setup --help'.", pos[0]),
		}
	}
	return Parsed{
		Setup: true,
		Color: style.ColorChoice(colorVal),
	}, nil
}

// WriteHelp writes the CLI help message to w.
func WriteHelp(w io.Writer) error {
	_, err := io.WriteString(w, helpText)
	return err
}

// WriteSetupHelp writes the help message for `covers setup` to w.
func WriteSetupHelp(w io.Writer) error {
	_, err := io.WriteString(w, setupHelpText)
	return err
}

// Execute parses argv, runs the command, prints errors, and returns the process exit code.
func Execute(ctx context.Context, argv []string, in io.Reader, out, errOut io.Writer) int {
	parsed, err := Parse(argv)
	if err != nil {
		errPalette := style.Resolve(style.ColorAuto, errOut)
		_, _ = fmt.Fprintf(errOut, "%s %s\n", errPalette.Error("error:"), err)
		return exitUsage
	}

	if parsed.ShowHelp {
		var helpErr error
		if parsed.Setup {
			helpErr = WriteSetupHelp(out)
		} else {
			helpErr = WriteHelp(out)
		}
		if helpErr != nil && !isBrokenPipe(helpErr) {
			return exitFailure
		}
		return exitOK
	}
	if parsed.ShowVersion {
		if _, verErr := fmt.Fprintf(out, "covers %s\n", version.String()); verErr != nil && !isBrokenPipe(verErr) {
			return exitFailure
		}
		return exitOK
	}

	outPalette := style.Resolve(parsed.Color, out)
	errPalette := style.Resolve(parsed.Color, errOut)

	if parsed.Setup {
		if setupErr := setup.Run(in, out, config.UserConfigFile(), outPalette); setupErr != nil {
			if errors.Is(setupErr, setup.ErrCancelled) {
				return exitInterrupt
			}
			_, _ = fmt.Fprintf(errOut, "%s %s\n", errPalette.Error("error:"), setupErr)
			return exitFailure
		}
		return exitOK
	}

	cfg, err := app.StandardConfig()
	if err != nil {
		_, _ = fmt.Fprintf(errOut, "%s %s\n", errPalette.Error("error:"), err)
		return exitFailure
	}

	spinner := progress.NewSpinner(errOut, errPalette)
	err = app.Run(ctx, parsed.Options, cfg, app.Streams{
		Out:        out,
		Err:        errOut,
		OutPalette: outPalette,
		ErrPalette: errPalette,
		Progress:   spinner,
	})
	if err == nil {
		return exitOK
	}
	// `covers ... | head` closes the pipe early; that's not an error worth reporting.
	if isBrokenPipe(err) {
		return exitOK
	}
	if errors.Is(err, context.Canceled) {
		return exitInterrupt
	}
	_, _ = fmt.Fprintf(errOut, "%s %s\n", errPalette.Error("error:"), err)
	return exitFailure
}

// Custom pflag.Value implementations for strict validation and clear messages.

type includeFlag struct {
	include catalog.Include
	raw     []string
}

func (f *includeFlag) String() string {
	return strings.Join(f.raw, ",")
}

// Set implements pflag.Value.
func (f *includeFlag) Set(val string) error {
	for part := range strings.SplitSeq(val, ",") {
		switch part {
		case "eps", "ep":
			f.include.EPs = true
		case "singles", "single":
			f.include.Singles = true
		case "compilations", "compilation":
			f.include.Compilations = true
		case "all":
			f.include = catalog.IncludeAll
		default:
			return fmt.Errorf("invalid value %q (possible values: eps, singles, compilations, all)", part)
		}
		f.raw = append(f.raw, part)
	}
	return nil
}

// Type implements pflag.Value.
func (f *includeFlag) Type() string {
	return "TYPES"
}

type countryFlag string

func (f *countryFlag) String() string {
	return string(*f)
}

// Set implements pflag.Value.
func (f *countryFlag) Set(val string) error {
	code, ok := catalog.CountryCode(val)
	if !ok {
		return errors.New("expected two letters, like US or DE")
	}
	*f = countryFlag(code)
	return nil
}

// Type implements pflag.Value.
func (f *countryFlag) Type() string {
	return "CODE"
}

type formatFlag output.Format

func (f *formatFlag) String() string {
	return string(*f)
}

// Set implements pflag.Value.
func (f *formatFlag) Set(val string) error {
	parsed, err := output.ParseFormat(val)
	if err != nil {
		return err
	}
	*f = formatFlag(parsed)
	return nil
}

// Type implements pflag.Value.
func (f *formatFlag) Type() string {
	return "FORMAT"
}

type colorFlag style.ColorChoice

func (f *colorFlag) String() string {
	return string(*f)
}

// Set implements pflag.Value.
func (f *colorFlag) Set(val string) error {
	parsed, err := style.ParseColorChoice(val)
	if err != nil {
		return err
	}
	*f = colorFlag(parsed)
	return nil
}

// Type implements pflag.Value.
func (f *colorFlag) Type() string {
	return "WHEN"
}
