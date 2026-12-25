package analysis

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/ethangardner/gomaat/internal/model"
)

type AgeResult struct {
	Entity    string
	AgeMonths int
}

// Age calculates whole months elapsed since last modification for each entity.
func Age(commits []model.Commit, opts model.Options) []AgeResult {
	lastDate := map[string]string{}
	for _, c := range commits {
		cur, ok := lastDate[c.Entity]
		if !ok || c.Date > cur {
			lastDate[c.Entity] = c.Date
		}
	}

	now := opts.AgeTimeNow
	if now.IsZero() {
		now = time.Now()
	}

	results := make([]AgeResult, 0, len(lastDate))
	for entity, dateStr := range lastDate {
		t, err := time.Parse("2006-01-02", dateStr)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: skipping %q: unparseable date %q\n", entity, dateStr)
			continue
		}
		months := monthsBetween(t, now)
		results = append(results, AgeResult{entity, months})
	}
	slices.SortFunc(results, func(a, b AgeResult) int {
		return cmp.Or(cmp.Compare(a.AgeMonths, b.AgeMonths), cmp.Compare(a.Entity, b.Entity))
	})

	return results
}

func FormatAge(results []AgeResult, _ model.Options) [][]string {
	return formatRows([]string{"entity", "age-months"}, results, func(r AgeResult) []string {
		return []string{r.Entity, fmt.Sprint(r.AgeMonths)}
	})
}

// monthsBetween returns the number of whole months elapsed from from to to, or
// 0 if from is later. Like code-maat (via Joda-Time), it treats the last day of
// a shorter month as completing it: Jan 31 to Feb 28 is 1 month in a non-leap
// year.
func monthsBetween(from, to time.Time) int {
	months := (to.Year()-from.Year())*12 + int(to.Month()) - int(from.Month())
	// Day 0 of the next month is the last day of this one.
	lastDay := time.Date(to.Year(), to.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if to.Day() < min(from.Day(), lastDay) {
		months--
	}
	return max(months, 0)
}
