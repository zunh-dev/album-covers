package style

import (
	"bytes"
	"testing"
)

func TestResolve(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		choice  ColorChoice
		isTTY   bool
		noColor bool
		want    bool
	}{
		{"auto on tty", ColorAuto, true, false, true},
		{"auto on pipe", ColorAuto, false, false, false},
		{"auto with NO_COLOR", ColorAuto, true, true, false},
		{"always overrides pipe and NO_COLOR", ColorAlways, false, true, true},
		{"never overrides tty", ColorNever, true, false, false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := resolve(tc.choice, tc.isTTY, tc.noColor).Enabled(); got != tc.want {
				t.Fatalf("resolve(%q, %v, %v) = %v, want %v", tc.choice, tc.isTTY, tc.noColor, got, tc.want)
			}
		})
	}
}

func TestIsTerminalNonFile(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	if IsTerminal(&buf) {
		t.Fatal("bytes.Buffer should not be a terminal")
	}
}

func TestPaletteFormatting(t *testing.T) {
	t.Parallel()

	plain := Plain()
	if got := plain.Heading("Studio albums"); got != "Studio albums" {
		t.Fatalf("plain Heading = %q", got)
	}

	ansi := ANSI()
	if got := ansi.Heading("Studio albums"); got != "\x1b[1mStudio albums\x1b[0m" {
		t.Fatalf("ansi Heading = %q", got)
	}
	if got := ansi.Dim(" (2)"); got != "\x1b[2m (2)\x1b[0m" {
		t.Fatalf("ansi Dim = %q", got)
	}
	if got := ansi.Year("2015"); got != "\x1b[36m2015\x1b[0m" {
		t.Fatalf("ansi Year = %q", got)
	}
	if got := ansi.Badge("[Hi-Res]"); got != "\x1b[35m[Hi-Res]\x1b[0m" {
		t.Fatalf("ansi Badge = %q", got)
	}
	if got := ansi.Error("error:"); got != "\x1b[1;31merror:\x1b[0m" {
		t.Fatalf("ansi Error = %q", got)
	}
}

func TestParseColorChoice(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{"auto", "always", "never"} {
		got, err := ParseColorChoice(raw)
		if err != nil || string(got) != raw {
			t.Fatalf("ParseColorChoice(%q) = (%q, %v)", raw, got, err)
		}
	}
	if _, err := ParseColorChoice("bogus"); err == nil {
		t.Fatal("expected error for invalid color choice")
	}
}
