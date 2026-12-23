// Package style handles terminal color policy (auto, always, never, NO_COLOR)
// and minimal ANSI text styling.
package style

import (
	"fmt"
	"io"
	"math"
	"os"

	"golang.org/x/term"
)

// ColorChoice controls when ANSI styles are emitted.
type ColorChoice string

// Supported color policies.
const (
	ColorAuto   ColorChoice = "auto"
	ColorAlways ColorChoice = "always"
	ColorNever  ColorChoice = "never"
)

// ParseColorChoice parses a --color flag value.
func ParseColorChoice(value string) (ColorChoice, error) {
	switch ColorChoice(value) {
	case ColorAuto:
		return ColorAuto, nil
	case ColorAlways:
		return ColorAlways, nil
	case ColorNever:
		return ColorNever, nil
	default:
		return "", fmt.Errorf("invalid value %q for --color (possible values: auto, always, never)", value)
	}
}

// Palette formats text with ANSI escape sequences when enabled, or returns the
// text unchanged when disabled.
type Palette struct {
	enabled bool
}

// Plain returns a Palette that emits no ANSI escape sequences.
func Plain() Palette {
	return Palette{enabled: false}
}

// ANSI returns a Palette that emits ANSI escape sequences.
func ANSI() Palette {
	return Palette{enabled: true}
}

// Resolve chooses ANSI or plain styling for w based on choice, terminal
// detection, and the NO_COLOR convention (https://no-color.org/).
func Resolve(choice ColorChoice, w io.Writer) Palette {
	return resolve(choice, IsTerminal(w), os.Getenv("NO_COLOR") != "")
}

func resolve(choice ColorChoice, isTTY, noColor bool) Palette {
	switch choice {
	case ColorAlways:
		return ANSI()
	case ColorNever:
		return Plain()
	case ColorAuto:
		return Palette{enabled: isTTY && !noColor}
	default:
		return Plain()
	}
}

// IsTerminal reports whether w is backed by an interactive terminal.
func IsTerminal(w io.Writer) bool {
	type fder interface {
		Fd() uintptr
	}
	f, ok := w.(fder)
	if !ok {
		return false
	}
	fd := f.Fd()
	if fd > math.MaxInt {
		return false
	}
	return term.IsTerminal(int(fd))
}

// Enabled reports whether ANSI escape sequences are emitted.
func (p Palette) Enabled() bool {
	return p.enabled
}

// Heading formats s in bold.
func (p Palette) Heading(s string) string {
	return p.wrap("\x1b[1m", s)
}

// Dim formats s in dimmed text.
func (p Palette) Dim(s string) string {
	return p.wrap("\x1b[2m", s)
}

// Year formats s in cyan.
func (p Palette) Year(s string) string {
	return p.wrap("\x1b[36m", s)
}

// Badge formats s in magenta.
func (p Palette) Badge(s string) string {
	return p.wrap("\x1b[35m", s)
}

// Error formats s in bold red.
func (p Palette) Error(s string) string {
	return p.wrap("\x1b[1;31m", s)
}

func (p Palette) wrap(code, s string) string {
	if !p.enabled {
		return s
	}
	return code + s + "\x1b[0m"
}
