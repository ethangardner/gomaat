package cli

import (
	"runtime/debug"
	"strings"
)

// defaultVersion is reported when neither -ldflags nor the build info has a version.
const defaultVersion = "dev"

// version is overridden at release build time via -ldflags (see .goreleaser.yml).
var version = defaultVersion

// resolveVersion returns stamped if -ldflags set it. Otherwise it returns the
// main module version that the Go toolchain recorded, which is what
// `go install <module>@<version>` leaves in the binary. The leading "v" is
// dropped to match release builds. It returns defaultVersion if there is no
// recorded version.
func resolveVersion(stamped string, readBuildInfo func() (*debug.BuildInfo, bool)) string {
	if stamped != defaultVersion {
		return stamped
	}
	info, ok := readBuildInfo()
	if !ok || info.Main.Version == "" || info.Main.Version == "(devel)" {
		return defaultVersion
	}
	return strings.TrimPrefix(info.Main.Version, "v")
}
