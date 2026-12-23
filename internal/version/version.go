// Package version resolves the running binary's version string.
package version

import (
	"runtime/debug"
	"strings"
)

// Version is set at build time via -ldflags "-X github.com/zunh-dev/album-covers/internal/version.Version=...".
var Version string

// String returns the version without a leading "v", falling back to Go build
// metadata (for `go install ...@vX.Y.Z`) and finally "dev".
func String() string {
	var buildVersion string
	if info, ok := debug.ReadBuildInfo(); ok {
		buildVersion = info.Main.Version
	}
	return resolve(Version, buildVersion)
}

func resolve(injected, buildVersion string) string {
	if v := strings.TrimPrefix(strings.TrimSpace(injected), "v"); v != "" {
		return v
	}
	if buildVersion != "" && buildVersion != "(devel)" {
		return strings.TrimPrefix(buildVersion, "v")
	}
	return "dev"
}
