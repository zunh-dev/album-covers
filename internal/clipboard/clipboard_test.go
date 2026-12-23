package clipboard

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestWaylandSessionsTryWlCopyFirst(t *testing.T) {
	t.Parallel()

	programs := func(s *System) []string {
		out := make([]string, len(s.tools))
		for i, item := range s.tools {
			out[i] = item.program
		}
		return out
	}

	if diff := cmp.Diff([]string{"wl-copy", "xclip", "xsel"}, programs(unixSystem(true))); diff != "" {
		t.Fatalf("wayland tools mismatch (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]string{"xclip", "xsel"}, programs(unixSystem(false))); diff != "" {
		t.Fatalf("x11 tools mismatch (-want +got):\n%s", diff)
	}
}

func TestClipEncodingUTF16WithBOM(t *testing.T) {
	t.Parallel()

	got := (tool{program: "clip", utf16: true}).encode("Rós\n")
	want := []byte{0xFF, 0xFE, 'R', 0, 0xF3, 0, 's', 0, '\n', 0}
	if !bytes.Equal(got, want) {
		t.Fatalf("utf16 encode = %x, want %x", got, want)
	}

	if got := (tool{program: "pbcopy"}).encode("Rós"); string(got) != "Rós" {
		t.Fatalf("utf8 encode = %q, want %q", got, "Rós")
	}
}

func TestMissingToolsAreSkippedAndReported(t *testing.T) {
	t.Parallel()

	system := &System{
		tools: []tool{
			{program: "covers-test-no-such-tool-1"},
			{program: "covers-test-no-such-tool-2"},
		},
		hint: "Install one.",
	}
	err := system.Copy(t.Context(), "text")
	want := "--copy found no clipboard tool: it looked for covers-test-no-such-tool-1 and covers-test-no-such-tool-2\n" +
		"Install one. Or leave out --copy to print the output instead."
	if err == nil || err.Error() != want {
		t.Fatalf("got:\n%v\n\nwant:\n%s", err, want)
	}
}

func TestFirstInstalledToolReceivesText(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}

	file := filepath.Join(t.TempDir(), "clipboard.txt")
	system := &System{
		tools: []tool{
			{program: "covers-test-no-such-tool"},
			{program: "sh", args: []string{"-c", `cat > "$0"`, file}},
		},
	}
	if err := system.Copy(t.Context(), "Sigur Rós\n"); err != nil {
		t.Fatalf("Copy: %v", err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "Sigur Rós\n" {
		t.Fatalf("got %q, want %q", string(data), "Sigur Rós\n")
	}
}

func TestFailingToolIsReported(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("uses sh")
	}

	system := &System{
		tools: []tool{
			{program: "sh", args: []string{"-c", "exit 3"}},
		},
	}
	err := system.Copy(t.Context(), "text")
	want := "couldn't copy to the clipboard: sh failed (exit status 3)\n" +
		"Leave out --copy to print the output instead."
	if err == nil || err.Error() != want {
		t.Fatalf("got:\n%v\n\nwant:\n%s", err, want)
	}
}
