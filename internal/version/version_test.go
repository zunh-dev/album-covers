package version

import "testing"

func TestResolve(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name         string
		injected     string
		buildVersion string
		want         string
	}{
		{name: "injected takes precedence", injected: "v0.5.0", buildVersion: "v0.4.0", want: "0.5.0"},
		{name: "injected without v prefix", injected: "0.5.0", buildVersion: "(devel)", want: "0.5.0"},
		{name: "falls back to build info", injected: "", buildVersion: "v0.5.0", want: "0.5.0"},
		{name: "ignores devel marker", injected: "", buildVersion: "(devel)", want: "dev"},
		{name: "empty defaults to dev", injected: "", buildVersion: "", want: "dev"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := resolve(tc.injected, tc.buildVersion); got != tc.want {
				t.Fatalf("resolve(%q, %q) = %q, want %q", tc.injected, tc.buildVersion, got, tc.want)
			}
		})
	}
}
