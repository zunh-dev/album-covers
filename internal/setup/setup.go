// Package setup implements the interactive `covers setup` command that writes
// config.toml with restricted (0600) permissions.
package setup

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"runtime"
	"strings"

	"golang.org/x/term"

	"github.com/zunh-dev/album-covers/internal/catalog"
	"github.com/zunh-dev/album-covers/internal/config"
	"github.com/zunh-dev/album-covers/internal/style"
)

// ErrCancelled is returned when setup is aborted before saving (for example on EOF).
var ErrCancelled = errors.New("setup cancelled")

// Run interactively prompts for catalog country and TIDAL/Spotify credentials
// and atomically saves config.toml at configPath with 0600 permissions.
func Run(in io.Reader, out io.Writer, configPath string, palette style.Palette) error {
	if configPath == "" {
		return errors.New("could not determine the user config directory")
	}

	existing, err := config.LoadFile(configPath)
	if err != nil {
		return err
	}

	p := newPrompter(in, out)

	if _, writeErr := fmt.Fprintf(out, "Configuring %s\n", palette.Heading(configPath)); writeErr != nil {
		return writeErr
	}
	if _, writeErr := fmt.Fprintf(out, "%s\n\n", palette.Dim("Press Enter to keep an existing value (or skip).")); writeErr != nil {
		return writeErr
	}

	country, err := promptCountry(p, out, existing.Country)
	if err != nil {
		return err
	}

	tidalCfg, err := promptService(p, out, catalog.ServiceTidal, existing.Service(catalog.ServiceTidal), palette)
	if err != nil {
		return err
	}

	spotifyCfg, err := promptService(p, out, catalog.ServiceSpotify, existing.Service(catalog.ServiceSpotify), palette)
	if err != nil {
		return err
	}

	updated := config.File{
		Country: country,
		Tidal:   tidalCfg,
		Spotify: spotifyCfg,
	}
	if saveErr := config.SaveFile(configPath, updated); saveErr != nil {
		return saveErr
	}

	if runtime.GOOS == "windows" {
		_, err = fmt.Fprintf(out, "\nSaved %s.\n", configPath)
		return err
	}
	_, err = fmt.Fprintf(out, "\nSaved %s (permissions 0600).\n", configPath)
	return err
}

func promptCountry(p *prompter, out io.Writer, current string) (string, error) {
	hint := catalog.DefaultCountry
	if current != "" {
		hint = current
	}
	for {
		val, err := p.readLine(fmt.Sprintf("Catalog country (two-letter code like FI or US) [%s]: ", hint))
		if err != nil {
			return "", err
		}
		if val == "" {
			return current, nil
		}
		code, ok := catalog.CountryCode(val)
		if ok {
			return code, nil
		}
		if _, err := io.WriteString(out, "Expected two letters, like FI or US.\n"); err != nil {
			return "", err
		}
	}
}

func promptService(
	p *prompter,
	out io.Writer,
	service catalog.Service,
	current config.ServiceConfig,
	palette style.Palette,
) (*config.ServiceConfig, error) {
	if _, err := fmt.Fprintf(out, "\n%s %s\n", palette.Heading(service.Name()), palette.Dim("("+service.DeveloperDashboard()+")")); err != nil {
		return nil, err
	}

	idPrompt := "  Client ID: "
	if current.ClientID != "" {
		idPrompt = fmt.Sprintf("  Client ID [%s]: ", current.ClientID)
	}
	clientID, err := p.readLine(idPrompt)
	if err != nil {
		return nil, err
	}
	if clientID == "" {
		clientID = current.ClientID
	}

	secretPrompt := "  Client Secret: "
	if current.ClientSecret != "" {
		secretPrompt = "  Client Secret [set]: "
	}
	clientSecret, err := p.readSecret(secretPrompt)
	if err != nil {
		return nil, err
	}
	if clientSecret == "" {
		clientSecret = current.ClientSecret
	}

	if clientID == "" && clientSecret == "" {
		return nil, nil
	}
	return &config.ServiceConfig{
		ClientID:     clientID,
		ClientSecret: clientSecret,
	}, nil
}

type prompter struct {
	reader *bufio.Reader
	out    io.Writer
	ttyFD  int
	isTTY  bool
}

func newPrompter(in io.Reader, out io.Writer) *prompter {
	fd, isTTY := terminalFD(in)
	return &prompter{
		reader: bufio.NewReader(in),
		out:    out,
		ttyFD:  fd,
		isTTY:  isTTY,
	}
}

func (p *prompter) readLine(prompt string) (string, error) {
	if _, err := io.WriteString(p.out, prompt); err != nil {
		return "", err
	}
	line, err := p.reader.ReadString('\n')
	if err != nil && (!errors.Is(err, io.EOF) || line == "") {
		if errors.Is(err, io.EOF) {
			return "", ErrCancelled
		}
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func (p *prompter) readSecret(prompt string) (string, error) {
	if !p.isTTY {
		return p.readLine(prompt)
	}
	if _, err := io.WriteString(p.out, prompt); err != nil {
		return "", err
	}
	raw, err := term.ReadPassword(p.ttyFD)
	// ReadPassword suppresses the newline echo, so always advance to the next line.
	_, _ = fmt.Fprintln(p.out)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return "", ErrCancelled
		}
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}

func terminalFD(r io.Reader) (int, bool) {
	type fder interface {
		Fd() uintptr
	}
	f, ok := r.(fder)
	if !ok {
		return 0, false
	}
	fd := f.Fd()
	if fd > math.MaxInt {
		return 0, false
	}
	intFD := int(fd)
	return intFD, term.IsTerminal(intFD)
}
