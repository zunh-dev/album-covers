// Package clipboard implements --copy by delegating to the platform's own
// clipboard utility (pbcopy, clip, or wl-copy/xclip/xsel), so the copied text
// outlives the covers process on X11 and Wayland.
package clipboard

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"unicode/utf16"
)

// Clipboard replaces the clipboard's contents with text.
type Clipboard interface {
	Copy(ctx context.Context, text string) error
}

// NoToolError reports that none of the platform's clipboard tools were found.
type NoToolError struct {
	Tools []string
	Hint  string
}

func (e *NoToolError) Error() string {
	next := "Leave out --copy to print the output instead."
	if e.Hint != "" {
		next = e.Hint + " Or leave out --copy to print the output instead."
	}
	return fmt.Sprintf("--copy found no clipboard tool: it looked for %s\n%s", joinAnd(e.Tools), next)
}

// ExecError reports that a clipboard tool ran but failed.
type ExecError struct {
	Tool   string
	Reason string
	Err    error
}

func (e *ExecError) Error() string {
	return fmt.Sprintf(
		"couldn't copy to the clipboard: %s failed (%s)\nLeave out --copy to print the output instead.",
		e.Tool, e.Reason,
	)
}

func (e *ExecError) Unwrap() error {
	return e.Err
}

// System copies text through the first installed platform clipboard tool.
type System struct {
	tools []tool
	hint  string
}

// Standard returns the clipboard configuration for the current operating system.
func Standard() *System {
	switch runtime.GOOS {
	case "darwin":
		return &System{
			// pbcopy reads text in the locale's encoding, which isn't UTF-8 when no
			// locale is set.
			tools: []tool{{
				program: "pbcopy",
				env:     []string{"LC_ALL=en_US.UTF-8"},
			}},
		}
	case "windows":
		return &System{
			// clip reads other text in the console's code page, which garbles accented letters.
			tools: []tool{{
				program: "clip",
				utf16:   true,
			}},
		}
	default:
		_, wayland := os.LookupEnv("WAYLAND_DISPLAY")
		return unixSystem(wayland)
	}
}

// unixSystem configures Linux and BSD tools: wl-copy first in a Wayland session,
// followed by the X11 tools (which also work via XWayland).
func unixSystem(wayland bool) *System {
	var tools []tool
	hint := "Install xclip with your package manager."
	if wayland {
		tools = append(tools, tool{
			program: "wl-copy",
			args:    []string{"--type", "text/plain;charset=utf-8"},
		})
		hint = "Install wl-clipboard or xclip with your package manager."
	}
	tools = append(tools,
		tool{program: "xclip", args: []string{"-selection", "clipboard"}},
		tool{program: "xsel", args: []string{"--clipboard", "--input"}},
	)
	return &System{tools: tools, hint: hint}
}

// Copy tries each configured clipboard tool in order.
func (s *System) Copy(ctx context.Context, text string) error {
	for _, t := range s.tools {
		err := t.run(ctx, text)
		if err == nil {
			return nil
		}
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			continue
		}
		return &ExecError{
			Tool:   t.program,
			Reason: err.Error(),
			Err:    err,
		}
	}

	names := make([]string, len(s.tools))
	for i, t := range s.tools {
		names[i] = t.program
	}
	return &NoToolError{Tools: names, Hint: s.hint}
}

type tool struct {
	program string
	args    []string
	env     []string
	utf16   bool // UTF-16LE with a byte order mark instead of UTF-8.
}

func (t tool) encode(text string) []byte {
	if !t.utf16 {
		return []byte(text)
	}
	units := utf16.Encode([]rune(text))
	buf := make([]byte, 0, (len(units)+1)*2)
	buf = binary.LittleEndian.AppendUint16(buf, 0xFEFF)
	for _, u := range units {
		buf = binary.LittleEndian.AppendUint16(buf, u)
	}
	return buf
}

// run executes the clipboard tool with text on stdin. Stdout and stderr are
// discarded (nil -> os.DevNull) because X11/Wayland clipboard tools fork a
// background daemon that keeps inherited pipes open.
func (t tool) run(ctx context.Context, text string) error {
	//nolint:gosec // G204: clipboard program and arguments come from a fixed platform list.
	cmd := exec.CommandContext(ctx, t.program, t.args...)
	if len(t.env) > 0 {
		cmd.Env = append(os.Environ(), t.env...)
	}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return err
	}

	_, writeErr := stdin.Write(t.encode(text))
	closeErr := stdin.Close()
	waitErr := cmd.Wait()
	// A non-zero exit status is more informative than a broken pipe on stdin.
	if waitErr != nil {
		return waitErr
	}
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

// joinAnd formats a slice as "a", "a and b", or "a, b and c".
func joinAnd(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	default:
		return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
	}
}
