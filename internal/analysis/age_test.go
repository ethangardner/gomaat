package analysis

import (
	"slices"
	"testing"
	"time"

	"github.com/ethangardner/gomaat/v2/internal/model"
)

func TestMonthsBetween(t *testing.T) {
	tests := []struct {
		from     string
		to       string
		expected int
	}{
		{"2024-01-01", "2024-07-01", 6},
		{"2024-01-01", "2025-01-01", 12},
		{"2024-01-01", "2024-01-31", 0}, // same month
		{"2024-06-01", "2024-01-01", 0}, // future from → clamp to 0
		{"2024-01-31", "2024-02-01", 0}, // boundary crossed, no month elapsed
		{"2024-01-15", "2024-02-14", 0}, // one day short
		{"2024-01-15", "2024-02-15", 1},
		{"2023-12-31", "2024-04-06", 3},  // from code-maat's own tests
		{"2024-01-31", "2024-02-28", 0},  // leap year: the 28th isn't month end
		{"2024-01-31", "2024-02-29", 1},  // month end stands in for the missing 31st
		{"2023-01-31", "2023-02-28", 1},  // same, non-leap
		{"2024-02-29", "2025-02-28", 12}, // leap day to month end a year later
		{"2024-03-31", "2024-04-30", 1},
		{"2024-01-30", "2024-03-29", 1}, // short of the 30th in a 31-day month
		{"2023-11-30", "2024-12-31", 13},
	}
	for _, tt := range tests {
		from, _ := time.Parse("2006-01-02", tt.from)
		to, _ := time.Parse("2006-01-02", tt.to)
		got := monthsBetween(from, to)
		if got != tt.expected {
			t.Errorf("monthsBetween(%s, %s) = %d, want %d", tt.from, tt.to, got, tt.expected)
		}
	}
}

func TestAge(t *testing.T) {
	now := time.Date(2024, 7, 1, 0, 0, 0, 0, time.UTC)
	commits := []model.Commit{
		{Entity: "new.go", Date: "2024-06-01"}, // 1 month
		{Entity: "old.go", Date: "2024-01-01"}, // 6 months
	}
	opts := model.Options{AgeTimeNow: now}
	results := Age(commits, opts)

	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	// sorted youngest first
	if results[0].Entity != "new.go" || results[0].AgeMonths != 1 {
		t.Errorf("result 0: got %v, want {new.go 1}", results[0])
	}
	if results[1].Entity != "old.go" || results[1].AgeMonths != 6 {
		t.Errorf("result 1: got %v, want {old.go 6}", results[1])
	}

	assertFormattedRows(t, FormatAge(results, opts), "entity", 3)
}

func TestAgeEmpty(t *testing.T) {
	opts := model.Options{AgeTimeNow: time.Date(2024, 7, 1, 0, 0, 0, 0, time.UTC)}
	results := Age(nil, opts)
	assertEmptyResults(t, results)
}

func TestAgeDefaultsToNowWhenTimeNowUnset(t *testing.T) {
	commits := []model.Commit{{Entity: "foo.go", Date: time.Now().Format("2006-01-02")}}
	results := Age(commits, model.Options{})
	if len(results) != 1 || results[0].AgeMonths != 0 {
		t.Errorf("expected today's commit to have age 0 using real time.Now(), got %v", results)
	}
}

func TestAgeSkipsUnparseableDate(t *testing.T) {
	now := time.Date(2024, 7, 1, 0, 0, 0, 0, time.UTC)
	commits := []model.Commit{
		{Entity: "good.go", Date: "2024-06-01"},
		{Entity: "bad.go", Date: "not-a-date"},
	}
	results := Age(commits, model.Options{AgeTimeNow: now})
	if len(results) != 1 || results[0].Entity != "good.go" {
		t.Errorf("expected bad.go to be skipped, got %v", results)
	}
}

func TestAgeUsesLatestDate(t *testing.T) {
	// Entity appears in multiple commits; age should reflect the most recent one
	now := time.Date(2024, 7, 1, 0, 0, 0, 0, time.UTC)
	commits := []model.Commit{
		{Entity: "foo.go", Date: "2024-01-01"}, // older
		{Entity: "foo.go", Date: "2024-06-01"}, // newer → 1 month ago
	}
	opts := model.Options{AgeTimeNow: now}
	results := Age(commits, opts)
	if results[0].AgeMonths != 1 {
		t.Errorf("expected age 1 (most recent commit), got %d", results[0].AgeMonths)
	}

	rows := FormatAge(results, opts)
	if rows[1][1] != "1" {
		t.Errorf("expected formatted age 1, got %q", rows[1][1])
	}
}

func TestAgeReferenceDateCutoff(t *testing.T) {
	midnight := time.Date(2024, 7, 1, 0, 0, 0, 0, time.UTC)
	// 08:00 on July 1 here is still June 30 in UTC.
	eastMorning := time.Date(2024, 7, 1, 8, 0, 0, 0, time.FixedZone("UTC+13", 13*60*60))
	tests := []struct {
		name  string
		now   time.Time
		dates []string
		want  []AgeResult
	}{
		{"day before counts", midnight, []string{"2024-06-30"}, []AgeResult{{"foo.go", 0}}},
		{"reference day is ignored", midnight, []string{"2024-07-01"}, []AgeResult{}},
		{"later change doesn't hide an earlier one", midnight, []string{"2024-08-01", "2024-05-01"}, []AgeResult{{"foo.go", 2}}},
		{"latest change wins in a newest-first log", midnight, []string{"2024-06-01", "2024-01-01"}, []AgeResult{{"foo.go", 1}}},
		{"unparseable date doesn't hide a valid one", midnight, []string{"not-a-date", "2024-05-01"}, []AgeResult{{"foo.go", 2}}},
		{"today counts once the day has started", eastMorning, []string{"2024-07-01"}, []AgeResult{{"foo.go", 0}}},
		{"tomorrow is ignored", eastMorning, []string{"2024-07-02"}, []AgeResult{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var commits []model.Commit
			for _, date := range tt.dates {
				commits = append(commits, model.Commit{Entity: "foo.go", Date: date})
			}
			if got := Age(commits, model.Options{AgeTimeNow: tt.now}); !slices.Equal(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}
