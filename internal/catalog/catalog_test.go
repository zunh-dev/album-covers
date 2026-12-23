package catalog

import "testing"

func TestCountryCode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		input string
		want  string
		ok    bool
	}{
		{"US", "US", true},
		{"fi", "FI", true},
		{"De", "DE", true},
		{"", "", false},
		{"U", "", false},
		{"USA", "", false},
		{"U1", "", false},
		{"ÄÖ", "", false},
	}

	for _, tc := range tests {
		got, ok := CountryCode(tc.input)
		if ok != tc.ok || got != tc.want {
			t.Errorf("CountryCode(%q) = (%q, %v), want (%q, %v)", tc.input, got, ok, tc.want, tc.ok)
		}
	}
}

func TestImageArea(t *testing.T) {
	t.Parallel()

	if got := (Image{URL: "a"}).Area(); got != 0 {
		t.Fatalf("unknown size area = %d, want 0", got)
	}
	if got := (Image{URL: "a", Width: new(uint32(640)), Height: new(uint32(640))}).Area(); got != 409600 {
		t.Fatalf("640x640 area = %d, want 409600", got)
	}
}

func TestIncludeContains(t *testing.T) {
	t.Parallel()

	if !IncludeAlbums.Contains(ReleaseAlbum) {
		t.Fatal("IncludeAlbums should contain albums")
	}
	if IncludeAlbums.Contains(ReleaseEP) || IncludeAlbums.Contains(ReleaseSingle) || IncludeAlbums.Contains(ReleaseCompilation) {
		t.Fatal("IncludeAlbums should not contain extras")
	}
	for _, rt := range []ReleaseType{ReleaseAlbum, ReleaseEP, ReleaseSingle, ReleaseCompilation} {
		if !IncludeAll.Contains(rt) {
			t.Fatalf("IncludeAll should contain %v", rt)
		}
	}
}
