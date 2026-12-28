package analysis

import (
	"slices"
	"testing"

	"github.com/ethangardner/gomaat/v2/internal/model"
	"github.com/ethangardner/gomaat/v2/internal/testhelpers"
)

// shared fixture for all churn tests
var churnCommits = []model.Commit{
	{Rev: "r1", Date: "2024-01-01", Author: "Alice", Entity: "foo.go", LocAdded: 10, LocDeleted: 5},
	{Rev: "r1", Date: "2024-01-01", Author: "Alice", Entity: "bar.go", LocAdded: 3, LocDeleted: 1},
	{Rev: "r2", Date: "2024-01-02", Author: "Bob", Entity: "foo.go", LocAdded: 2, LocDeleted: 8},
}

func TestAbsChurn(t *testing.T) {
	results := AbsChurn(churnCommits, model.Options{})
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	// sorted by date asc
	if results[0].Key != "2024-01-01" || results[0].Added != 13 || results[0].Deleted != 6 || results[0].Commits != 1 {
		t.Errorf("result 0: got %v, want {2024-01-01 13 6 1}", results[0])
	}
	if results[1].Key != "2024-01-02" || results[1].Added != 2 || results[1].Deleted != 8 || results[1].Commits != 1 {
		t.Errorf("result 1: got %v, want {2024-01-02 2 8 1}", results[1])
	}

	assertFormattedRows(t, FormatAbsChurn(results, model.Options{}), "date", 3)
}

func TestAbsChurnEmpty(t *testing.T) {
	results := AbsChurn(nil, model.Options{})
	assertEmptyResults(t, results)
}

func TestAuthorChurn(t *testing.T) {
	results := AuthorChurn(churnCommits, model.Options{})
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	// sorted by author asc: Alice before Bob
	if results[0].Key != "Alice" || results[0].Added != 13 || results[0].Deleted != 6 || results[0].Commits != 1 {
		t.Errorf("Alice result: got %v, want {Alice 13 6 1}", results[0])
	}
	if results[1].Key != "Bob" || results[1].Added != 2 || results[1].Deleted != 8 || results[1].Commits != 1 {
		t.Errorf("Bob result: got %v, want {Bob 2 8 1}", results[1])
	}

	assertFormattedRows(t, FormatAuthorChurn(results, model.Options{}), "author", 3)
}

func TestAuthorChurnEmpty(t *testing.T) {
	results := AuthorChurn(nil, model.Options{})
	assertEmptyResults(t, results)
}

func TestEntityChurn(t *testing.T) {
	results := EntityChurn(churnCommits, model.Options{})
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	// sorted by added desc: foo.go (12) before bar.go (3)
	if results[0].Key != "foo.go" || results[0].Added != 12 || results[0].Deleted != 13 || results[0].Commits != 2 {
		t.Errorf("foo.go result: got %v, want {foo.go 12 13 2}", results[0])
	}
	if results[1].Key != "bar.go" || results[1].Added != 3 || results[1].Deleted != 1 || results[1].Commits != 1 {
		t.Errorf("bar.go result: got %v, want {bar.go 3 1 1}", results[1])
	}

	assertFormattedRows(t, FormatEntityChurn(results, model.Options{}), "entity", 3)
}

func TestEntityChurnTiesBrokenByKey(t *testing.T) {
	commits := []model.Commit{
		{Entity: "zebra.go", LocAdded: 5},
		{Entity: "apple.go", LocAdded: 5},
	}
	results := EntityChurn(commits, model.Options{})
	if len(results) != 2 || results[0].Key != "apple.go" || results[1].Key != "zebra.go" {
		t.Errorf("expected tie broken alphabetically (apple.go, zebra.go), got %v", results)
	}
}

func TestEntityChurnEmpty(t *testing.T) {
	results := EntityChurn(nil, model.Options{})
	assertEmptyResults(t, results)
}

func TestEntityOwnership(t *testing.T) {
	results := EntityOwnership(churnCommits, model.Options{})
	// 3 (entity,author) pairs: bar.go/Alice, foo.go/Alice, foo.go/Bob
	if len(results) != 3 {
		t.Fatalf("expected 3 results, got %d", len(results))
	}
	// sorted entity asc, then author asc
	if results[0].Entity != "bar.go" || results[0].Author != "Alice" || results[0].Added != 3 || results[0].Deleted != 1 {
		t.Errorf("bar.go/Alice result: got %v, want {bar.go Alice 3 1}", results[0])
	}

	assertFormattedRows(t, FormatEntityOwnership(results, model.Options{}), "entity", 4)
}

func TestEntityOwnershipSumsAnAuthorsCommits(t *testing.T) {
	commits := []model.Commit{
		{Rev: "r1", Author: "Alice", Entity: "foo.go", LocAdded: 10, LocDeleted: 5},
		{Rev: "r2", Author: "Alice", Entity: "foo.go", LocAdded: 4, LocDeleted: 2},
	}
	got := EntityOwnership(commits, model.Options{})
	if want := []EntityOwnershipResult{{"foo.go", "Alice", 14, 7}}; !slices.Equal(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestEntityOwnershipSortedByEntityThenAuthor(t *testing.T) {
	want := []string{"bar.go Alice", "foo.go Alice", "foo.go Bob"}
	testhelpers.AssertStableOrder(t, "by entity then author", want,
		func() []EntityOwnershipResult { return EntityOwnership(churnCommits, model.Options{}) },
		func(r EntityOwnershipResult) string { return r.Entity + " " + r.Author })
}

func TestEntityOwnershipEmpty(t *testing.T) {
	results := EntityOwnership(nil, model.Options{})
	assertEmptyResults(t, results)
}

func TestMainDev(t *testing.T) {
	results := MainDev(churnCommits, model.Options{})
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	// sorted by entity: bar.go, foo.go
	// bar.go: Alice 3/3 = 100%
	if results[0].Entity != "bar.go" || results[0].Contributor != "Alice" || results[0].Count != 3 || results[0].Total != 3 || results[0].Ownership != 100.0 {
		t.Errorf("bar.go result: got %v, want {bar.go Alice 3 3 100.00}", results[0])
	}
	// foo.go: Alice (10 added) beats Bob (2 added), 10/12 ≈ 83.33%
	if results[1].Entity != "foo.go" || results[1].Contributor != "Alice" || results[1].Ownership < 83.3 || results[1].Ownership > 83.4 {
		t.Errorf("foo.go result: got %v, want entity=foo.go dev=Alice ownership ≈ 83.33", results[1])
	}

	assertFormattedRows(t, FormatMainDev(results, model.Options{}), "entity", 3)
}

func TestMainDevPicksContributor(t *testing.T) {
	tests := []struct {
		name    string
		rule    string
		commits []model.Commit
		want    string
	}{
		{
			name: "tied authors",
			rule: "with the alphabetically first tied author",
			commits: []model.Commit{
				{Author: "Carol", Entity: "foo.go", LocAdded: 5},
				{Author: "Alice", Entity: "foo.go", LocAdded: 5},
				{Author: "Bob", Entity: "foo.go", LocAdded: 5},
			},
			want: "Alice",
		},
		{
			// The top author comes last: small maps iterate in insertion
			// order from a random start, so the top author is rarely seen
			// first, which is the one order that hides a broken comparison.
			name: "unequal counts",
			rule: "with the author who added the most lines",
			commits: []model.Commit{
				{Author: "Alice", Entity: "foo.go", LocAdded: 2},
				{Author: "Bob", Entity: "foo.go", LocAdded: 10},
			},
			want: "Bob",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			testhelpers.AssertStableOrder(t, tt.rule, []string{tt.want},
				func() []ContributorResult { return MainDev(tt.commits, model.Options{}) },
				func(r ContributorResult) string { return r.Contributor })
		})
	}
}

func TestMainDevEmpty(t *testing.T) {
	results := MainDev(nil, model.Options{})
	assertEmptyResults(t, results)
}

func TestRefactoringMainDev(t *testing.T) {
	results := RefactoringMainDev(churnCommits, model.Options{})
	if len(results) != 2 {
		t.Fatalf("expected 2 results, got %d", len(results))
	}
	// foo.go: Bob deleted 8, Alice deleted 5 → Bob is refactoring main dev, 8/13 ≈ 61.54%
	if results[1].Entity != "foo.go" || results[1].Contributor != "Bob" || results[1].Ownership < 61.5 || results[1].Ownership > 61.6 {
		t.Errorf("foo.go result: got %v, want entity=foo.go dev=Bob ownership ≈ 61.54", results[1])
	}

	assertFormattedRows(t, FormatRefactoringMainDev(results, model.Options{}), "entity", 3)
}

func TestRefactoringMainDevEmpty(t *testing.T) {
	results := RefactoringMainDev(nil, model.Options{})
	assertEmptyResults(t, results)
}
