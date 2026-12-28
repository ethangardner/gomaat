package grouper

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/ethangardner/gomaat/v2/internal/model"
	"github.com/ethangardner/gomaat/v2/internal/testhelpers"
)

func TestLoad(t *testing.T) {
	spec := `
# comment line
src/api   => API
src/core  => Core
^src/gen/ => Generated
`
	groups, err := load(strings.NewReader(spec))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(groups) != 3 {
		t.Fatalf("expected 3 groups, got %d", len(groups))
	}
}

func TestLoadInvalidRegex(t *testing.T) {
	_, err := load(strings.NewReader("^[invalid => Bad"))
	if err == nil {
		t.Fatal("expected error for invalid regex, got nil")
	}
}

func TestApply(t *testing.T) {
	spec := "src/api => API\nsrc/core => Core\n"
	groups, _ := load(strings.NewReader(spec))

	commits := []model.Commit{
		{Entity: "src/api/handler.go"},
		{Entity: "src/core/engine.go"},
		{Entity: "vendor/lib/foo.go"}, // no match → excluded
	}
	result := Apply(commits, groups)

	if len(result) != 2 {
		t.Fatalf("expected 2 commits after grouping, got %d", len(result))
	}
	if result[0].Entity != "API" {
		t.Errorf("expected entity 'API', got %q", result[0].Entity)
	}
	if result[1].Entity != "Core" {
		t.Errorf("expected entity 'Core', got %q", result[1].Entity)
	}
}

func TestApplyPlainPath(t *testing.T) {
	tests := []struct {
		name   string
		rule   string
		entity string
		want   bool
	}{
		{"file under directory", "src/api", "src/api/handler.go", true},
		{"file under directory, trailing slash", "src/api/", "src/api/handler.go", true},
		{"file under directory, several trailing slashes", "src/api//", "src/api/handler.go", true},
		{"exact file", "src/main.go", "src/main.go", true},
		{"sibling sharing a prefix", "src/api", "src/apiv2/handler.go", false},
		{"file sharing a prefix", "src/main.go", "src/main.go.bak", false},
		{"parent directory", "src/api", "src/handler.go", false},
		{"directory nested under another", "src/api", "lib/src/api/handler.go", false},
		{"dot is literal", "src/main.go", "src/main_go", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			groups, err := load(strings.NewReader(tt.rule + " => G\n"))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			got := len(Apply([]model.Commit{{Entity: tt.entity}}, groups)) == 1
			if got != tt.want {
				t.Errorf("rule %q matching %q = %v, want %v", tt.rule, tt.entity, got, tt.want)
			}
		})
	}
}

func TestApplyFirstMatchingRuleWins(t *testing.T) {
	const narrow, broad = "src/api => API\n", "src/ => All\n"
	tests := []struct {
		name string
		spec string
		want string
	}{
		{"narrow rule first", narrow + broad, "API"},
		{"broad rule first", broad + narrow, "All"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			groups, err := load(strings.NewReader(tt.spec))
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			result := Apply([]model.Commit{{Entity: "src/api/handler.go"}}, groups)
			if len(result) != 1 || result[0].Entity != tt.want {
				t.Errorf("expected 1 commit mapped to %q, got %v", tt.want, result)
			}
		})
	}
}

func TestApplyRegexPattern(t *testing.T) {
	spec := "^src/gen/ => Generated\n"
	groups, _ := load(strings.NewReader(spec))

	commits := []model.Commit{
		{Entity: "src/gen/proto.go"},
		{Entity: "src/other/foo.go"},
	}
	result := Apply(commits, groups)

	if len(result) != 1 || result[0].Entity != "Generated" {
		t.Errorf("expected 1 commit mapped to 'Generated', got %v", result)
	}
}

func TestLoadFile(t *testing.T) {
	path := testhelpers.WriteTempFile(t, "groups.txt", "src/api => API\n")

	groups, err := LoadFile(path)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(groups) != 1 {
		t.Errorf("expected 1 group, got %d", len(groups))
	}
}

func TestLoadFileNotFound(t *testing.T) {
	_, err := LoadFile(filepath.Join(t.TempDir(), "does-not-exist.txt"))
	if err == nil {
		t.Fatal("expected error for missing group file, got nil")
	}
}

func TestLoadMissingArrow(t *testing.T) {
	_, err := load(strings.NewReader("src/api API\n"))
	if err == nil {
		t.Fatal("expected error for line missing '=>', got nil")
	}
	if !strings.Contains(err.Error(), "invalid group spec line") {
		t.Errorf("expected error to mention invalid group spec line, got: %v", err)
	}
}

func TestApplyEmptyGroups(t *testing.T) {
	commits := []model.Commit{{Entity: "anything.go"}}
	result := Apply(commits, nil)
	if len(result) != 1 {
		t.Errorf("empty groups should return all commits unchanged, got %d", len(result))
	}
}
