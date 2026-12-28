package cli

import (
	"reflect"
	"runtime"
	"testing"
)

// On Windows "\" in an --exclude pattern is a path separator. Elsewhere it's a
// glob escape and a legal file name character, so it must be left alone.
const backslashSeparates = runtime.GOOS == "windows"

func TestBuildPathspecArgs(t *testing.T) {
	var backslashDirArgs []string
	if backslashSeparates {
		backslashDirArgs = []string{"--", ":(top)", ":(top,exclude,literal)src/gen/"}
	}

	tests := []struct {
		name     string
		includes []string
		excludes []string
		want     []string
	}{
		{"nil excludes", nil, nil, nil},
		{"empty excludes", nil, []string{}, nil},
		{"only glob patterns", nil, []string{"*.pb.go"}, nil},
		{"single dir pattern", nil, []string{"vendor/"}, []string{"--", ":(top)", ":(top,exclude,literal)vendor/"}},
		{
			"multiple dir patterns",
			nil,
			[]string{"vendor/", "data/"},
			[]string{"--", ":(top)", ":(top,exclude,literal)vendor/", ":(top,exclude,literal)data/"},
		},
		{
			"mixed dir and glob patterns",
			nil,
			[]string{"vendor/", "*.pb.go"},
			[]string{"--", ":(top)", ":(top,exclude,literal)vendor/"},
		},
		{"backslash dir pattern", nil, []string{`src\gen\`}, backslashDirArgs},
		{"includes only", []string{"src/a.go"}, nil, []string{"--", "src/a.go"}},
		{"includes with only glob excludes", []string{"src/"}, []string{"*.pb.go"}, []string{"--", "src/"}},
		{
			"includes replace the default :(top) when excluding",
			[]string{"src/", "cmd/"},
			[]string{"src/gen/"},
			[]string{"--", "src/", "cmd/", ":(top,exclude,literal)src/gen/"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := buildPathspecArgs(tt.includes, tt.excludes)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("buildPathspecArgs(%v, %v) = %v, want %v", tt.includes, tt.excludes, got, tt.want)
			}
		})
	}
}

func TestPathMatchesAnyExclude(t *testing.T) {
	tests := []struct {
		path     string
		excludes []string
		want     bool
	}{
		{"vendor/foo.go", []string{"vendor/"}, true},
		{"src/foo.go", []string{"vendor/"}, false},
		{"src/foo.pb.go", []string{"*.pb.go"}, true},
		{"src/foo.go", []string{"*.pb.go"}, false},
		{"src/foo.go", []string{}, false},
		{"vendor/foo.go", []string{"*.pb.go", "vendor/"}, true},
		{"src/foo.pb.go", []string{"*.pb.go", "vendor/"}, true},
		{"src/foo.go", []string{"*.pb.go", "vendor/"}, false},
	}

	for _, tt := range tests {
		got := pathMatchesAnyExclude(tt.path, tt.excludes)
		if got != tt.want {
			t.Errorf("pathMatchesAnyExclude(%q, %v) = %v, want %v", tt.path, tt.excludes, got, tt.want)
		}
	}
}

func TestMatchesExcludePattern(t *testing.T) {
	tests := []struct {
		path    string
		pattern string
		want    bool
	}{
		{"vendor/github.com/foo/bar.go", "vendor/", true},
		{"vendor/foo.go", "vendor/", true},
		{"src/vendor/foo.go", "vendor/", false},
		{"src/api/types.pb.go", "*.pb.go", true},
		{"src/api/types.go", "*.pb.go", false},
		{"src/generated/types.pb.go", "src/generated/*.pb.go", true},
		{"src/other/types.pb.go", "src/generated/*.pb.go", false},
		// "*" must stop at "/" on Windows too, where the OS separator differs.
		{"src/generated/deep/types.pb.go", "src/generated/*.pb.go", false},
		{"go.sum", "go.sum", true},
		{"go.mod", "go.sum", false},
		{"vendor/foo.go", `vendor\`, backslashSeparates},
		{"src/generated/types.pb.go", `src\generated\*.pb.go`, backslashSeparates},
		{"src/generated/deep/types.pb.go", `src\generated\*.pb.go`, false},
		{"src/*.go", `src/\*.go`, !backslashSeparates},
	}

	for _, tt := range tests {
		got := matchesExcludePattern(tt.path, tt.pattern)
		if got != tt.want {
			t.Errorf("matchesExcludePattern(%q, %q) = %v, want %v", tt.path, tt.pattern, got, tt.want)
		}
	}
}
