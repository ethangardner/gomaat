package cli

import (
	"runtime/debug"
	"testing"
)

func TestResolveVersion(t *testing.T) {
	tests := []struct {
		name    string
		stamped string
		info    *debug.BuildInfo
		want    string
	}{
		{"ldflags version wins over build info", "1.2.0", &debug.BuildInfo{Main: debug.Module{Version: "v1.1.0"}}, "1.2.0"},
		{"go install of a tag matches the release format", defaultVersion, &debug.BuildInfo{Main: debug.Module{Version: "v1.2.0"}}, "1.2.0"},
		{"build without VCS info", defaultVersion, &debug.BuildInfo{Main: debug.Module{Version: "(devel)"}}, defaultVersion},
		{"build info without a main module version", defaultVersion, &debug.BuildInfo{}, defaultVersion},
		{"no build info", defaultVersion, nil, defaultVersion},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := resolveVersion(tt.stamped, func() (*debug.BuildInfo, bool) {
				return tt.info, tt.info != nil
			})
			if got != tt.want {
				t.Errorf("resolveVersion(%q) = %q, want %q", tt.stamped, got, tt.want)
			}
		})
	}
}
