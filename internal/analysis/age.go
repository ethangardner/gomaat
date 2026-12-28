package analysis

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"time"

	"github.com/ethangardner/gomaat/v2/internal/model"
)

type AgeResult struct {
	Entity    string
	AgeMonths int
}

// Age calculates whole months elapsed since last modification for each entity,
// as of opts.AgeTimeNow (zero: the current time). Like code-maat, it ignores
// changes dated on or after that moment, so an entity with no earlier change is
// left out. A change is dated midnight, so one made today counts by default but
// one made on an explicit reference date doesn't. By default one dated tomorrow
// counts too, since a teammate's time zone can be a day ahead. Changes with an unparseable
// date are skipped with a warning on stderr.
func Age(commits []model.Commit, opts model.Options) []AgeResult {
	now := opts.AgeTimeNow
	cutoff := now
	if now.IsZero() {
		now = time.Now()
		cutoff = now.AddDate(0, 0, 1)
	}
	// Compare calendar days, not instants: change dates carry no time zone, so
	// east of UTC an instant comparison would drop today's changes until the
	// UTC day catches up.
	lastDay := cutoff.Add(-time.Nanosecond).Format(time.DateOnly)

	lastDate := map[string]time.Time{}
	for _, c := range commits {
		t, err := time.Parse(time.DateOnly, c.Date)
		if err != nil {
			fmt.Fprintf(os.Stderr, "warning: skipping %q: unparseable date %q\n", c.Entity, c.Date)
			continue
		}
		if c.Date <= lastDay && t.After(lastDate[c.Entity]) {
			lastDate[c.Entity] = t
		}
	}

	results := make([]AgeResult, 0, len(lastDate))
	for entity, t := range lastDate {
		results = append(results, AgeResult{entity, monthsBetween(t, now)})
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

// monthsBetween returns the number of whole months elapsed from from to to.
// Callers should pass a from no later than to, as Age does by dropping later
// changes first; the clamp to 0 is a deliberate safety net, so a gap in that
// filter can't produce a negative age. Like code-maat (via Joda-Time), it treats
// the last day of a shorter month as completing it: Jan 31 to Feb 28 is 1 month
// in a non-leap year.
func monthsBetween(from, to time.Time) int {
	months := (to.Year()-from.Year())*12 + int(to.Month()) - int(from.Month())
	// Day 0 of the next month is the last day of this one.
	lastDay := time.Date(to.Year(), to.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if to.Day() < min(from.Day(), lastDay) {
		months--
	}
	return max(months, 0)
}
