// Package app ties the pieces together: credentials -> provider -> selection -> output.
package app

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"

	"github.com/zunh-dev/album-covers/internal/albums"
	"github.com/zunh-dev/album-covers/internal/catalog"
	"github.com/zunh-dev/album-covers/internal/clipboard"
	"github.com/zunh-dev/album-covers/internal/credentials"
	"github.com/zunh-dev/album-covers/internal/httpclient"
	"github.com/zunh-dev/album-covers/internal/link"
	"github.com/zunh-dev/album-covers/internal/output"
	"github.com/zunh-dev/album-covers/internal/progress"
	"github.com/zunh-dev/album-covers/internal/providers"
	"github.com/zunh-dev/album-covers/internal/providers/spotify"
	"github.com/zunh-dev/album-covers/internal/providers/tidal"
	"github.com/zunh-dev/album-covers/internal/style"
)

// NoCoverArtError reports that an album exists on the service but has no still cover image.
type NoCoverArtError struct {
	Service catalog.Service
	ID      string
}

func (e *NoCoverArtError) Error() string {
	return fmt.Sprintf("%s has no cover art for the album with ID %s", e.Service.Name(), e.ID)
}

// Options holds the per-invocation user flags and parsed target link.
type Options struct {
	Link    link.Link
	Include catalog.Include
	Country string // Empty means COVERS_COUNTRY, or else catalog.DefaultCountry.
	Format  output.Format
	Copy    bool
	Quiet   bool
}

// Config holds everything that differs between production and tests.
type Config struct {
	Credentials *credentials.Sources
	Spotify     providers.Endpoints
	Tidal       providers.Endpoints
	Retry       httpclient.RetryPolicy
	Transport   http.RoundTripper // Optional; nil uses net/http's default transport.
	Clipboard   clipboard.Clipboard
}

// StandardConfig constructs the production Config using real endpoints,
// standard credential locations, and the system clipboard.
func StandardConfig() (Config, error) {
	sources, err := credentials.Standard()
	if err != nil {
		return Config{}, err
	}
	return Config{
		Credentials: sources,
		Spotify:     spotify.Endpoints(),
		Tidal:       tidal.Endpoints(),
		Retry:       httpclient.DefaultRetryPolicy(),
		Clipboard:   clipboard.Standard(),
	}, nil
}

// Streams holds the output writers, color palettes, and progress reporter for one run.
type Streams struct {
	Out        io.Writer
	Err        io.Writer
	OutPalette style.Palette
	ErrPalette style.Palette
	Progress   progress.Progress
}

type fetchedResult struct {
	artist *output.Report
	album  *output.AlbumReport
}

// Run looks up opts.Link and writes the result to streams.Out (or copies it to
// cfg.Clipboard when opts.Copy is set). Summaries and progress go to streams.Err
// and streams.Progress.
func Run(ctx context.Context, opts Options, cfg Config, streams Streams) error {
	country := opts.Country
	if country == "" {
		fromEnv, err := cfg.Credentials.Country()
		if err != nil {
			return err
		}
		if fromEnv != "" {
			country = fromEnv
		} else {
			country = catalog.DefaultCountry
		}
	}

	service := opts.Link.Service
	creds, err := cfg.Credentials.Credentials(service)
	if err != nil {
		return err
	}

	prog := streams.Progress
	if opts.Quiet || prog == nil {
		prog = progress.Nop{}
	}

	client := httpclient.New(service, cfg.Retry, prog, httpclient.WithTransport(cfg.Transport))

	prog.Start(service)
	defer prog.Finish()
	fetched, err := fetch(ctx, opts, cfg, client, creds, country)
	prog.Finish()
	if err != nil {
		return err
	}

	format := opts.Format
	if format == "" {
		format = output.FormatText
	}

	if opts.Copy {
		return copyResult(ctx, opts, cfg.Clipboard, fetched, format, streams)
	}

	if fetched.artist != nil && format == output.FormatText && !opts.Quiet {
		if err := output.WriteSummary(streams.Err, *fetched.artist, streams.ErrPalette); err != nil {
			return err
		}
		if len(fetched.artist.Albums) > 0 {
			if _, err := io.WriteString(streams.Err, "\n"); err != nil {
				return err
			}
		}
	}

	return writeResult(streams.Out, fetched, format, streams.OutPalette)
}

func fetch(
	ctx context.Context,
	opts Options,
	cfg Config,
	client *httpclient.Client,
	creds credentials.Credentials,
	country string,
) (fetchedResult, error) {
	switch opts.Link.Kind {
	case link.KindArtist:
		query := providers.Query{
			ArtistID: opts.Link.ID,
			Country:  country,
			Include:  opts.Include,
		}
		var (
			cat catalog.Catalog
			err error
		)
		switch opts.Link.Service {
		case catalog.ServiceSpotify:
			cat, err = spotify.FetchCatalog(ctx, client, cfg.Spotify, creds, query)
		case catalog.ServiceTidal:
			cat, err = tidal.FetchCatalog(ctx, client, cfg.Tidal, creds, query)
		default:
			return fetchedResult{}, fmt.Errorf("unsupported service: %s", opts.Link.Service)
		}
		if err != nil {
			return fetchedResult{}, err
		}
		return fetchedResult{
			artist: &output.Report{
				Service: opts.Link.Service,
				Country: country,
				Artist:  cat.Artist,
				Include: opts.Include,
				Albums:  albums.Select(cat.Releases, opts.Include),
			},
		}, nil

	case link.KindTidalAlbum:
		rel, err := tidal.FetchAlbum(ctx, client, cfg.Tidal, creds, opts.Link.ID, country)
		if err != nil {
			return fetchedResult{}, err
		}
		album, ok := albums.FromRelease(rel)
		if !ok {
			return fetchedResult{}, &NoCoverArtError{
				Service: catalog.ServiceTidal,
				ID:      opts.Link.ID,
			}
		}
		return fetchedResult{
			album: &output.AlbumReport{
				Service: catalog.ServiceTidal,
				Country: country,
				Album:   album,
			},
		}, nil

	default:
		return fetchedResult{}, fmt.Errorf("unsupported link kind: %d", opts.Link.Kind)
	}
}

func writeResult(w io.Writer, fetched fetchedResult, format output.Format, palette style.Palette) error {
	switch {
	case fetched.artist != nil && format == output.FormatText:
		return output.WriteText(w, *fetched.artist, palette)
	case fetched.artist != nil && format == output.FormatJSON:
		return output.WriteJSON(w, *fetched.artist)
	case fetched.album != nil && format == output.FormatText:
		return output.WriteCover(w, *fetched.album)
	case fetched.album != nil && format == output.FormatJSON:
		return output.WriteJSON(w, *fetched.album)
	default:
		return fmt.Errorf("unsupported format: %s", format)
	}
}

func copyResult(
	ctx context.Context,
	opts Options,
	cb clipboard.Clipboard,
	fetched fetchedResult,
	format output.Format,
	streams Streams,
) error {
	if fetched.artist != nil && len(fetched.artist.Albums) == 0 {
		if !opts.Quiet {
			return output.WriteSummary(streams.Err, *fetched.artist, streams.ErrPalette)
		}
		return nil
	}

	var buf bytes.Buffer
	if err := writeResult(&buf, fetched, format, style.Plain()); err != nil {
		return err
	}
	if err := cb.Copy(ctx, buf.String()); err != nil {
		return err
	}

	if !opts.Quiet {
		if fetched.artist != nil {
			return output.WriteCopied(streams.Err, *fetched.artist, streams.ErrPalette)
		}
		return output.WriteCopiedAlbum(streams.Err, *fetched.album, format, streams.ErrPalette)
	}
	return nil
}
