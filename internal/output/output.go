// Package output renders artist discographies and single-album results as
// human-readable text or pretty-printed JSON.
package output

import (
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"fmt"
	"io"
	"strings"

	"github.com/zunh-dev/album-covers/internal/albums"
	"github.com/zunh-dev/album-covers/internal/catalog"
	"github.com/zunh-dev/album-covers/internal/style"
)

// Format selects the output format.
type Format string

// Supported output formats.
const (
	FormatText Format = "text"
	FormatJSON Format = "json"
)

// ParseFormat parses a --format flag value.
func ParseFormat(value string) (Format, error) {
	switch Format(value) {
	case FormatText:
		return FormatText, nil
	case FormatJSON:
		return FormatJSON, nil
	default:
		return "", fmt.Errorf("invalid value %q for --format (possible values: text, json)", value)
	}
}

// Report holds everything needed to render an artist lookup.
type Report struct {
	Service catalog.Service `json:"provider"`
	Country string          `json:"country"`
	Artist  catalog.Artist  `json:"artist"`
	Include catalog.Include `json:"-"`
	Albums  []albums.Album  `json:"albums"`
}

// AlbumReport holds everything needed to render a single-album lookup.
type AlbumReport struct {
	Service catalog.Service `json:"provider"`
	Country string          `json:"country"`
	Album   albums.Album    `json:"album"`
}

func (r Report) count(category albums.Category) int {
	n := 0
	for _, a := range r.Albums {
		if a.Category == category {
			n++
		}
	}
	return n
}

func (r Report) counts() []string {
	var parts []string
	for _, cat := range albums.AllCategories() {
		if n := r.count(cat); n > 0 {
			parts = append(parts, cat.Count(n))
		}
	}
	return parts
}

// WriteText writes the albums grouped by category:
//
//	Studio albums (2)
//
//	  2011  Revelator  [Hi-Res]
//	        album  https://tidal.com/album/90411175/u
//	        cover  https://resources.tidal.com/images/…/1280x1280.jpg
func WriteText(w io.Writer, report Report, p style.Palette) error {
	firstGroup := true
	for _, cat := range albums.AllCategories() {
		n := report.count(cat)
		if n == 0 {
			continue
		}
		if !firstGroup {
			if _, err := io.WriteString(w, "\n"); err != nil {
				return err
			}
		}
		firstGroup = false

		if _, err := fmt.Fprintf(w, "%s%s\n\n", p.Heading(cat.Heading()), p.Dim(fmt.Sprintf(" (%d)", n))); err != nil {
			return err
		}
		for _, a := range report.Albums {
			if a.Category != cat {
				continue
			}
			if _, err := fmt.Fprintf(w, "  %s  %s", p.Year(fmt.Sprintf("%-4s", a.Year())), a.Title); err != nil {
				return err
			}
			for i, b := range a.Badges {
				gap := " "
				if i == 0 {
					gap = "  "
				}
				if _, err := fmt.Fprintf(w, "%s%s", gap, p.Badge("["+b.Label()+"]")); err != nil {
					return err
				}
			}
			if _, err := io.WriteString(w, "\n"); err != nil {
				return err
			}
			if _, err := fmt.Fprintf(w, "        %s  %s\n", p.Dim("album"), a.URL); err != nil {
				return err
			}
			if _, err := fmt.Fprintf(w, "        %s  %s\n", p.Dim("cover"), a.Cover.URL); err != nil {
				return err
			}
		}
	}
	return nil
}

// WriteSummary writes a one-line summary such as
// "Radiohead on TIDAL (US): 9 studio albums, 2 live albums",
// or explains that nothing was found.
func WriteSummary(w io.Writer, report Report, p style.Palette) error {
	if _, err := fmt.Fprintf(w, "%s on %s (%s)", p.Heading(report.Artist.Name), report.Service.Name(), report.Country); err != nil {
		return err
	}
	if len(report.Albums) == 0 {
		if _, err := io.WriteString(w, ": no releases with cover art found.\n"); err != nil {
			return err
		}
		if report.Include != catalog.IncludeAll {
			if _, err := fmt.Fprintf(w, "%s\n", p.Dim("Hint: use --include all to list EPs, singles and compilations too.")); err != nil {
				return err
			}
		}
		return nil
	}
	_, err := fmt.Fprintf(w, ": %s\n", strings.Join(report.counts(), ", "))
	return err
}

// WriteCopied confirms what --copy put on the clipboard for an artist lookup.
func WriteCopied(w io.Writer, report Report, p style.Palette) error {
	_, err := fmt.Fprintf(
		w,
		"Copied %s by %s to the clipboard.\n",
		joinAnd(report.counts()),
		p.Heading(report.Artist.Name),
	)
	return err
}

// WriteCopiedAlbum confirms what --copy put on the clipboard for an album lookup.
func WriteCopiedAlbum(w io.Writer, report AlbumReport, format Format, p style.Palette) error {
	quoted := p.Heading("“" + report.Album.Title + "”")
	if format == FormatJSON {
		_, err := fmt.Fprintf(w, "Copied %s to the clipboard.\n", quoted)
		return err
	}
	_, err := fmt.Fprintf(w, "Copied the cover link of %s to the clipboard.\n", quoted)
	return err
}

// WriteCover writes only the album's cover URL followed by a newline.
func WriteCover(w io.Writer, report AlbumReport) error {
	_, err := fmt.Fprintf(w, "%s\n", report.Album.Cover.URL)
	return err
}

// WriteJSON writes value as a single pretty-printed JSON document followed by a newline.
func WriteJSON(w io.Writer, value any) error {
	if err := json.MarshalWrite(w, value, jsontext.WithIndent("  ")); err != nil {
		return err
	}
	_, err := io.WriteString(w, "\n")
	return err
}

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
