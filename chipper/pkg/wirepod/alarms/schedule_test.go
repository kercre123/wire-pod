package alarms

import (
	"testing"
	"time"
)

func utc(y int, m time.Month, d, h, mi int) time.Time {
	return time.Date(y, m, d, h, mi, 0, 0, time.UTC)
}

// Calendar facts used below are derived independently of the code under test:
//   2026-12-07 is a Monday (EST, UTC-5). 2027-03-14 is the spring-forward Sunday in Toronto: clocks
//   jump 02:00 EST -> 03:00 EDT at 07:00 UTC. 2026-11-01 is the fall-back Sunday: clocks go
//   02:00 EDT -> 01:00 EST at 06:00 UTC, so local 01:30 happens at 05:30 UTC (EDT) and 06:30 UTC (EST).

func TestNextFirePerDayRules(t *testing.T) {
	loc := mustLoc(t, "America/Toronto")
	a := Alarm{ID: "a_1", Enabled: true, Rules: []Rule{
		{Days: []string{"mon", "tue", "wed", "thu", "fri"}, Time: "06:45"},
		{Days: []string{"sat", "sun"}, Time: "09:30"},
	}}
	cases := []struct {
		name string
		from time.Time
		want time.Time
		rule int
	}{
		{"monday before the weekday rule", utc(2026, 12, 7, 10, 0), utc(2026, 12, 7, 11, 45), 0},          // 05:00 EST -> 06:45 EST = 11:45Z
		{"monday after the weekday rule", utc(2026, 12, 7, 12, 0), utc(2026, 12, 8, 11, 45), 0},           // next is Tuesday
		{"friday evening rolls to saturday rule", utc(2026, 12, 11, 23, 0), utc(2026, 12, 12, 14, 30), 1}, // Sat 09:30 EST = 14:30Z
		{"sunday after the weekend rule", utc(2026, 12, 13, 15, 0), utc(2026, 12, 14, 11, 45), 0},
	}
	for _, c := range cases {
		f, ok := a.NextFire(c.from, loc)
		if !ok || !f.At.Equal(c.want) || f.Rule != c.rule {
			t.Errorf("%s: got %v rule %d ok=%v, want %v rule %d", c.name, f.At.UTC(), f.Rule, ok, c.want, c.rule)
		}
	}
}

func TestNextFireIsStrictlyAfter(t *testing.T) {
	loc := mustLoc(t, "America/Toronto")
	a := Alarm{ID: "a_1", Enabled: true, Rules: []Rule{{Days: []string{"mon"}, Time: "06:45"}}}
	at := utc(2026, 12, 7, 11, 45)
	f, _ := a.NextFire(at, loc)
	if !f.At.Equal(utc(2026, 12, 14, 11, 45)) {
		t.Fatalf("from the exact instant the next fire must be a week later, got %v", f.At.UTC())
	}
}

func TestSpringForwardGapFiresAtFirstInstantAfterGap(t *testing.T) {
	loc := mustLoc(t, "America/Toronto")
	a := Alarm{ID: "a_1", Enabled: true, Rules: []Rule{{Days: []string{"sun"}, Time: "02:30"}}}
	f, ok := a.NextFire(utc(2027, 3, 13, 12, 0), loc)
	want := utc(2027, 3, 14, 7, 30) // 02:30 EST = 07:30Z = 03:30 EDT
	if !ok || !f.At.Equal(want) {
		t.Fatalf("got %v want %v", f.At.UTC(), want)
	}
	if got := f.At.In(loc).Format("15:04"); got != "03:30" {
		t.Fatalf("local wall time should read 03:30 after the gap, got %s", got)
	}
}

func TestFallBackFiresOncePerDate(t *testing.T) {
	loc := mustLoc(t, "America/Toronto")
	a := Alarm{ID: "a_1", Enabled: true, Rules: []Rule{{Days: []string{"sun"}, Time: "01:30"}}}
	fires := a.Candidates(utc(2026, 11, 1, 3, 0), utc(2026, 11, 1, 9, 0), loc)
	if len(fires) != 1 {
		t.Fatalf("01:30 happens twice on fall-back day but the alarm must fire once, got %d", len(fires))
	}
	if first := utc(2026, 11, 1, 5, 30); !fires[0].At.Equal(first) {
		t.Fatalf("expected the first 01:30 (05:30Z), got %v", fires[0].At.UTC())
	}
}

func TestDueIgnoresEditsThatWouldFireRetroactively(t *testing.T) {
	loc := mustLoc(t, "America/Toronto")
	now := utc(2026, 12, 7, 14, 5) // 09:05 EST
	a := Alarm{ID: "a_1", Enabled: true, UpdatedAt: now.Add(-time.Minute),
		Rules: []Rule{{Days: []string{"mon"}, Time: "09:00"}}}
	if due := a.Due(now, 10*time.Minute, loc); len(due) != 0 {
		t.Fatalf("an alarm edited after its time today must not ring retroactively: %+v", due)
	}
	a.UpdatedAt = now.Add(-time.Hour)
	if due := a.Due(now, 10*time.Minute, loc); len(due) != 1 {
		t.Fatalf("an older alarm within grace must be due, got %d", len(due))
	}
	if due := a.Due(now.Add(20*time.Minute), 10*time.Minute, loc); len(due) != 0 {
		t.Fatalf("beyond grace must not be due, got %d", len(due))
	}
}

func TestSkipDatesAndOneShot(t *testing.T) {
	loc := mustLoc(t, "America/Toronto")
	a := Alarm{ID: "a_1", Enabled: true, SkipDates: []string{"2026-12-08"},
		Rules: []Rule{{Days: []string{"tue", "wed"}, Time: "07:00"}}}
	f, ok := a.NextFire(utc(2026, 12, 7, 12, 0), loc)
	if !ok || f.Date != "2026-12-09" {
		t.Fatalf("skipped Tuesday must roll to Wednesday, got %+v", f)
	}
	one := Alarm{ID: "a_2", Enabled: true, Rules: []Rule{{Date: "2026-12-25", Time: "08:00"}}}
	f, ok = one.NextFire(utc(2026, 12, 7, 12, 0), loc)
	if !ok || !f.At.Equal(utc(2026, 12, 25, 13, 0)) {
		t.Fatalf("one-shot wrong: %+v", f)
	}
	if _, ok = one.NextFire(utc(2026, 12, 26, 0, 0), loc); ok {
		t.Fatal("a past one-shot has no next fire")
	}
}

func TestMissedLists(t *testing.T) {
	loc := mustLoc(t, "America/Toronto")
	a := Alarm{ID: "a_1", Enabled: true, UpdatedAt: utc(2026, 12, 1, 0, 0),
		Rules: []Rule{{Days: []string{"mon"}, Time: "06:45"}}}
	now := utc(2026, 12, 7, 20, 0) // Monday afternoon, long past the 06:45 grace
	missed := a.Missed(now.Add(-24*time.Hour), now, 10*time.Minute, loc)
	if len(missed) != 1 || !missed[0].At.Equal(utc(2026, 12, 7, 11, 45)) {
		t.Fatalf("missed = %+v", missed)
	}
}
