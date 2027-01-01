package alarms

import (
	"fmt"
	"sort"
	"time"
)

const (
	dateLayout = "2006-01-02"
	// A weekly rule always has an occurrence within seven days; skip dates can push the next
	// unskipped one out by at most maxSkipDates days.
	nextFireSearchDays = 7 + maxSkipDates + 7
)

// Fire is one scheduled occurrence of one rule.
type Fire struct {
	At      time.Time
	Rule    int
	Date    string // local calendar date the rule was written for (the dedupe date)
	Skipped bool   // the alarm lists Date in SkipDates
	Key     string // alarm|rule|date|HH:MM: one ring per key, ever
}

func (a Alarm) skips(date string) bool {
	for _, d := range a.SkipDates {
		if d == date {
			return true
		}
	}
	return false
}

// Location resolves the zone an alarm runs in: its own, else def.
func (a Alarm) Location(def *time.Location) *time.Location {
	if a.Timezone != "" {
		if l, err := cachedLocation(a.Timezone); err == nil {
			return l
		}
	}
	return def
}

func ruleMatchesDay(r Rule, day time.Time) bool {
	if r.Date != "" {
		return r.Date == day.Format(dateLayout)
	}
	for _, d := range r.Days {
		if weekdayOf[d] == day.Weekday() {
			return true
		}
	}
	return false
}

// ruleInstant is the instant rule r fires on the local calendar day of day. A local time that does
// not exist that day (spring-forward gap) resolves to the same absolute instant it would have had
// before the clocks moved, i.e. the alarm fires at the first moment after the gap.
func ruleInstant(r Rule, day time.Time, loc *time.Location) (time.Time, bool) {
	if !ruleMatchesDay(r, day) {
		return time.Time{}, false
	}
	h, m, err := parseHM(r.Time)
	if err != nil {
		return time.Time{}, false
	}
	at := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, loc)
	if at.Hour() != h || at.Minute() != m {
		// The wall time does not exist today (DST gap). Go resolves it with the offset AFTER the jump,
		// which lands an hour early, before the gap. Re-resolve with the offset BEFORE the jump.
		_, off := at.Add(-6 * time.Hour).Zone()
		wall := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, time.UTC)
		at = wall.Add(-time.Duration(off) * time.Second).In(loc)
	}
	return at, true
}

// Candidates lists every occurrence with from < At <= to, in time order. Skipped occurrences are
// included and flagged so callers can report them. The range is bounded to one year.
func (a Alarm) Candidates(from, to time.Time, def *time.Location) []Fire {
	loc := a.Location(def)
	if !to.After(from) || to.Sub(from) > 366*24*time.Hour {
		return nil
	}
	first := from.In(loc).AddDate(0, 0, -1)
	last := to.In(loc).AddDate(0, 0, 1)
	var out []Fire
	for day := time.Date(first.Year(), first.Month(), first.Day(), 12, 0, 0, 0, loc); !day.After(last); day = day.AddDate(0, 0, 1) {
		for i, r := range a.Rules {
			at, ok := ruleInstant(r, day, loc)
			if !ok || !at.After(from) || at.After(to) {
				continue
			}
			date := day.Format(dateLayout)
			out = append(out, Fire{
				At: at, Rule: i, Date: date, Skipped: a.skips(date),
				Key: fmt.Sprintf("%s|%d|%s|%s", a.ID, i, date, r.Time),
			})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].At.Before(out[j].At) })
	return out
}

// NextFire is the earliest unskipped occurrence strictly after t.
func (a Alarm) NextFire(t time.Time, def *time.Location) (Fire, bool) {
	loc := a.Location(def)
	if !hasDays(a) {
		return a.nextDateOnlyFire(t, loc)
	}
	horizonDays := nextFireSearchDays
	if hasDateRule(a) {
		horizonDays = 366
	}
	limit := t.Add(time.Duration(horizonDays) * 24 * time.Hour)
	first := t.In(loc).AddDate(0, 0, -1)
	day := time.Date(first.Year(), first.Month(), first.Day(), 12, 0, 0, 0, loc)
	var best Fire
	found, foundStep := false, 0
	for step := 0; step <= horizonDays+2; step++ {
		if found && step > foundStep+1 {
			break
		}
		if f, ok := a.bestDayFire(day, t, limit, loc); ok && (!found || f.At.Before(best.At)) {
			if !found {
				foundStep = step
			}
			best, found = f, true
		}
		day = day.AddDate(0, 0, 1)
	}
	return best, found
}

func (a Alarm) bestDayFire(day, from, limit time.Time, loc *time.Location) (Fire, bool) {
	date := day.Format(dateLayout)
	if a.skips(date) {
		return Fire{}, false
	}
	var best Fire
	found := false
	for i, r := range a.Rules {
		at, ok := ruleInstant(r, day, loc)
		if !ok || !at.After(from) || at.After(limit) {
			continue
		}
		if !found || at.Before(best.At) {
			best = Fire{At: at, Rule: i, Date: date, Key: fmt.Sprintf("%s|%d|%s|%s", a.ID, i, date, r.Time)}
			found = true
		}
	}
	return best, found
}

func (a Alarm) nextDateOnlyFire(t time.Time, loc *time.Location) (Fire, bool) {
	limit := t.Add(366 * 24 * time.Hour)
	var best Fire
	found := false
	for i, r := range a.Rules {
		if r.Date == "" || a.skips(r.Date) {
			continue
		}
		parsed, err := time.ParseInLocation(dateLayout, r.Date, loc)
		if err != nil {
			continue
		}
		noon := time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 12, 0, 0, 0, loc)
		at, ok := ruleInstant(r, noon, loc)
		if !ok || !at.After(t) || at.After(limit) {
			continue
		}
		if !found || at.Before(best.At) {
			best = Fire{At: at, Rule: i, Date: r.Date, Key: fmt.Sprintf("%s|%d|%s|%s", a.ID, i, r.Date, r.Time)}
			found = true
		}
	}
	return best, found
}

func hasDateRule(a Alarm) bool {
	for _, r := range a.Rules {
		if r.Date != "" {
			return true
		}
	}
	return false
}

// Due lists the occurrences that should ring now: at or before now, no older than grace, not
// skipped, and not older than the alarm's last edit (editing a time must never retroactively fire).
func (a Alarm) Due(now time.Time, grace time.Duration, def *time.Location) []Fire {
	from := now.Add(-grace)
	if a.UpdatedAt.After(from) {
		from = a.UpdatedAt
	}
	var out []Fire
	for _, f := range a.Candidates(from.Add(-time.Nanosecond), now, def) {
		if !f.Skipped && !f.At.Before(from) {
			out = append(out, f)
		}
	}
	return out
}

// Missed lists occurrences between since and now-grace that were never fired: the pod was down or
// paused. Occurrences before the alarm's last edit are not "missed".
func (a Alarm) Missed(since, now time.Time, grace time.Duration, def *time.Location) []Fire {
	from := since
	if a.UpdatedAt.After(from) {
		from = a.UpdatedAt
	}
	cut := now.Add(-grace)
	if !cut.After(from) {
		return nil
	}
	var out []Fire
	for _, f := range a.Candidates(from.Add(-time.Nanosecond), cut, def) {
		if !f.Skipped && !f.At.Before(from) {
			out = append(out, f)
		}
	}
	return out
}
