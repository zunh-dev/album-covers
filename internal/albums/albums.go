// Package albums turns a raw catalog into the filtered, deduplicated,
// classified, and chronologically sorted list of albums to print.
//
// Select is pure and deterministic:
//
//  1. Drop releases the artist only appears on, and release types the user did
//     not ask for.
//  2. Pick the largest cover of each release (releases without one are dropped).
//  3. Split albums into studio and live recordings by title.
//  4. Drop duplicates: services often list the same album several times
//     (regional editions, "Deluxe" or "Remastered" re-releases on the same day,
//     and on TIDAL one copy per audio format). The copy with the best audio
//     stays: hi-res, then lossless, then Dolby Atmos; on a tie, the first one
//     listed wins.
//  5. Sort by release date, then by ASCII-lowercased title.
//
// Text handling is ASCII-only on purpose: the heuristics only look for English
// keywords, and other characters pass through untouched.
package albums

import (
	"cmp"
	"fmt"
	"iter"
	"slices"
	"strings"

	"github.com/zunh-dev/album-covers/internal/catalog"
)

// Category is the output group of an album.
type Category string

// Album categories in display order.
const (
	CategoryStudioAlbum Category = "studio_album"
	CategoryLiveAlbum   Category = "live_album"
	CategoryEP          Category = "ep"
	CategorySingle      Category = "single"
	CategoryCompilation Category = "compilation"
)

// AllCategories returns every category in output order.
func AllCategories() []Category {
	return []Category{
		CategoryStudioAlbum,
		CategoryLiveAlbum,
		CategoryEP,
		CategorySingle,
		CategoryCompilation,
	}
}

// Heading returns the group's heading in text output.
func (c Category) Heading() string {
	switch c {
	case CategoryStudioAlbum:
		return "Studio albums"
	case CategoryLiveAlbum:
		return "Live albums"
	case CategoryEP:
		return "EPs"
	case CategorySingle:
		return "Singles"
	case CategoryCompilation:
		return "Compilations"
	default:
		return string(c)
	}
}

// Count formats a pluralized count, such as "1 studio album" or "2 EPs".
func (c Category) Count(n int) string {
	var one, many string
	switch c {
	case CategoryStudioAlbum:
		one, many = "studio album", "studio albums"
	case CategoryLiveAlbum:
		one, many = "live album", "live albums"
	case CategoryEP:
		one, many = "EP", "EPs"
	case CategorySingle:
		one, many = "single", "singles"
	case CategoryCompilation:
		one, many = "compilation", "compilations"
	default:
		one, many = string(c), string(c)
	}
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}

// Badge tags an album's audio formats next to its title (TIDAL only).
type Badge string

// Supported audio quality badges.
const (
	BadgeLossless Badge = "lossless"
	BadgeHiRes    Badge = "hires"
	BadgeAtmos    Badge = "atmos"
)

// Label returns the badge text shown in text output.
func (b Badge) Label() string {
	switch b {
	case BadgeLossless:
		return "Lossless"
	case BadgeHiRes:
		return "Hi-Res"
	case BadgeAtmos:
		return "Atmos"
	default:
		return string(b)
	}
}

// BadgesForFormats returns the best stereo quality (hi-res implies lossless),
// followed by Atmos if a Dolby Atmos mix is present.
func BadgesForFormats(f catalog.Formats) []Badge {
	badges := make([]Badge, 0, 2)
	switch {
	case f.HiRes:
		badges = append(badges, BadgeHiRes)
	case f.Lossless:
		badges = append(badges, BadgeLossless)
	}
	if f.Atmos {
		badges = append(badges, BadgeAtmos)
	}
	return badges
}

// Album is a selected release ready for output.
type Album struct {
	Title       string        `json:"title"`
	ReleaseDate string        `json:"release_date"`
	Category    Category      `json:"category"`
	Badges      []Badge       `json:"badges"`
	URL         string        `json:"url"`
	Cover       catalog.Image `json:"cover"`
}

// FromRelease builds an Album from a single release using its largest cover.
// It returns false if the release has no cover images.
func FromRelease(r catalog.Release) (Album, bool) {
	cover, ok := BestCover(r.Images)
	if !ok {
		return Album{}, false
	}
	return Album{
		Title:       r.Title,
		ReleaseDate: r.ReleaseDate,
		Category:    Categorize(r),
		Badges:      BadgesForFormats(r.Formats),
		URL:         r.URL,
		Cover:       cover,
	}, true
}

// Year returns the release year (the first four characters of ReleaseDate).
func (a Album) Year() string {
	if len(a.ReleaseDate) >= 4 {
		return a.ReleaseDate[:4]
	}
	return a.ReleaseDate
}

type dedupeKey struct {
	title       string
	releaseDate string
	category    Category
}

type keptAlbum struct {
	formats catalog.Formats
	album   Album
}

// Select applies filtering, cover selection, classification, deduplication,
// and chronological sorting to a raw release list.
func Select(releases []catalog.Release, include catalog.Include) []Album {
	seen := make(map[dedupeKey]int, len(releases))
	kept := make([]keptAlbum, 0, len(releases))

	for _, r := range releases {
		if !r.ByArtist || !include.Contains(r.ReleaseType) {
			continue
		}
		album, ok := FromRelease(r)
		if !ok {
			continue
		}
		key := dedupeKey{
			title:       NormalizeTitle(album.Title),
			releaseDate: album.ReleaseDate,
			category:    album.Category,
		}
		if idx, exists := seen[key]; exists {
			if formatPreference(r.Formats) > formatPreference(kept[idx].formats) {
				kept[idx] = keptAlbum{formats: r.Formats, album: album}
			}
			continue
		}
		seen[key] = len(kept)
		kept = append(kept, keptAlbum{formats: r.Formats, album: album})
	}

	out := make([]Album, len(kept))
	for i := range kept {
		out[i] = kept[i].album
	}
	slices.SortFunc(out, compareChronological)
	return out
}

// formatPreference ranks audio copies: hi-res > lossless > Dolby Atmos.
// So a hi-res or lossless stereo copy beats an Atmos-only copy.
func formatPreference(f catalog.Formats) int {
	score := 0
	if f.HiRes {
		score |= 4
	}
	if f.Lossless {
		score |= 2
	}
	if f.Atmos {
		score |= 1
	}
	return score
}

// BestCover returns the image with the largest area, keeping the first image
// on ties or when dimensions are unknown.
func BestCover(images []catalog.Image) (catalog.Image, bool) {
	if len(images) == 0 {
		return catalog.Image{}, false
	}
	best := images[0]
	bestArea := best.Area()
	for _, img := range images[1:] {
		if area := img.Area(); area > bestArea {
			best = img
			bestArea = area
		}
	}
	return best, true
}

// Categorize maps a release onto its output group.
func Categorize(r catalog.Release) Category {
	switch r.ReleaseType {
	case catalog.ReleaseAlbum:
		if IsLikelyLive(r.Title) {
			return CategoryLiveAlbum
		}
		return CategoryStudioAlbum
	case catalog.ReleaseEP:
		return CategoryEP
	case catalog.ReleaseSingle:
		return CategorySingle
	case catalog.ReleaseCompilation:
		return CategoryCompilation
	default:
		return CategoryStudioAlbum
	}
}

// NormalizeTitle normalizes a title for duplicate detection: lowercases ASCII
// letters, removes closed (...) and [...] qualifiers, turns en and em dashes
// into '-', and collapses ASCII whitespace.
func NormalizeTitle(title string) string {
	var out strings.Builder
	out.Grow(len(title))
	pendingSpace := false

	for seg := range segments(title) {
		if seg.qualifier {
			pendingSpace = true
			continue
		}
		for _, r := range seg.text {
			if isASCIIWhitespace(r) {
				pendingSpace = true
				continue
			}
			if pendingSpace && out.Len() > 0 {
				out.WriteByte(' ')
			}
			pendingSpace = false
			switch {
			case r == '\u2013' || r == '\u2014':
				out.WriteByte('-')
			case r >= 'A' && r <= 'Z':
				out.WriteByte(byte(r + ('a' - 'A')))
			default:
				out.WriteRune(r)
			}
		}
	}
	return out.String()
}

// IsLikelyLive guesses whether an album title names a live recording.
//
// The main title counts as live when it contains one of the words live,
// unplugged, concert, session(s), or the phrase "on stage".
//
// A (...) or [...] qualifier counts only when it starts with live or unplugged,
// or mentions unplugged or "in concert". So "Hits (Live)" is live, but
// "Hits (Deluxe Edition with Live Bonus Tracks)" is not.
func IsLikelyLive(title string) bool {
	previous := ""
	for seg := range segments(title) {
		if seg.qualifier {
			continue
		}
		for word := range words(seg.text) {
			if isAnyFold(word, "live", "unplugged", "concert", "session", "sessions") ||
				(strings.EqualFold(previous, "on") && strings.EqualFold(word, "stage")) {
				return true
			}
			previous = word
		}
	}

	for seg := range segments(title) {
		if !seg.qualifier {
			continue
		}
		first := true
		prev := ""
		for word := range words(seg.text) {
			if first {
				if isAnyFold(word, "live", "unplugged") {
					return true
				}
				first = false
				prev = word
				continue
			}
			if strings.EqualFold(word, "unplugged") ||
				(strings.EqualFold(prev, "in") && strings.EqualFold(word, "concert")) {
				return true
			}
			prev = word
		}
	}
	return false
}

func isAnyFold(word string, candidates ...string) bool {
	for _, c := range candidates {
		if strings.EqualFold(word, c) {
			return true
		}
	}
	return false
}

func isASCIIWhitespace(r rune) bool {
	return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '\f'
}

// words yields runs of ASCII word characters ([A-Za-z0-9_]).
func words(text string) iter.Seq[string] {
	return func(yield func(string) bool) {
		start := -1
		for i := range len(text) {
			c := text[i]
			if isWordByte(c) {
				if start < 0 {
					start = i
				}
				continue
			}
			if start >= 0 {
				if !yield(text[start:i]) {
					return
				}
				start = -1
			}
		}
		if start >= 0 {
			yield(text[start:])
		}
	}
}

func isWordByte(c byte) bool {
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '_'
}

type segment struct {
	text      string
	qualifier bool
}

// segments splits a title into plain text and closed (...) / [...] qualifiers.
// An unclosed bracket stays plain text.
func segments(title string) iter.Seq[segment] {
	return func(yield func(segment) bool) {
		rest := title
		for rest != "" {
			searchFrom := 0
			matched := false
			for searchFrom < len(rest) {
				offset := strings.IndexAny(rest[searchFrom:], "([")
				if offset < 0 {
					break
				}
				open := searchFrom + offset
				closeByte := byte(')')
				if rest[open] == '[' {
					closeByte = ']'
				}
				length := strings.IndexByte(rest[open+1:], closeByte)
				if length >= 0 {
					if open > 0 {
						if !yield(segment{text: rest[:open]}) {
							return
						}
					}
					inner := rest[open+1 : open+1+length]
					rest = rest[open+1+length+1:]
					if !yield(segment{text: inner, qualifier: true}) {
						return
					}
					matched = true
					break
				}
				searchFrom = open + 1
			}
			if !matched {
				yield(segment{text: rest})
				return
			}
		}
	}
}

func compareChronological(a, b Album) int {
	if c := cmp.Compare(a.ReleaseDate, b.ReleaseDate); c != 0 {
		return c
	}
	return compareASCIILower(a.Title, b.Title)
}

func compareASCIILower(a, b string) int {
	n := min(len(a), len(b))
	for i := range n {
		ca, cb := toASCIILower(a[i]), toASCIILower(b[i])
		if ca != cb {
			return cmp.Compare(ca, cb)
		}
	}
	return cmp.Compare(len(a), len(b))
}

func toASCIILower(b byte) byte {
	if b >= 'A' && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}
