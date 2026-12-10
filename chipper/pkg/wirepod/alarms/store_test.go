package alarms

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMarkFiredFailureDoesNotLoseRetryOrPriorKeys(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "store")
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	if err := s.MarkFired("old", now.Add(-time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir, dir+"-saved"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("block directory"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkFired("new", now.Add(100*time.Hour), now.Add(100*time.Hour)); err == nil {
		t.Fatal("expected storage error")
	}
	if s.Fired("new") || !s.Fired("old") {
		t.Fatal("failed write changed in-memory fire records")
	}
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(dir+"-saved", dir); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkFired("new", now, now); err != nil {
		t.Fatalf("retry failed: %v", err)
	}
	if !s.Fired("new") {
		t.Fatal("retry not recorded")
	}
}

func TestStoreRoundTripAndAtomicFiles(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	a, err := s.Put(Alarm{Name: "Work", Enabled: true, Rules: []Rule{{Days: []string{"Monday", "FRI"}, Time: "06:45"}}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(a.ID, "a_") || a.CreatedAt != now || a.Tone != "classic" || a.Snooze.Max != 3 {
		t.Fatalf("defaults/ids: %+v", a)
	}
	if got := strings.Join(a.Rules[0].Days, ","); got != "mon,fri" {
		t.Fatalf("days not canonicalised: %s", got)
	}
	s2, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, ok := s2.Get(a.ID)
	if !ok || b.Name != "Work" || !b.UpdatedAt.Equal(now) {
		t.Fatalf("reload: %+v ok=%v", b, ok)
	}
	for _, name := range []string{configFileName} {
		st, err := os.Stat(filepath.Join(dir, name))
		if err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("%s mode %v err %v", name, st, err)
		}
	}
	leftovers, _ := filepath.Glob(filepath.Join(dir, ".*tmp-*"))
	if len(leftovers) != 0 {
		t.Fatalf("temp files left behind: %v", leftovers)
	}
}

func TestStoreUpdateKeepsCreatedAtAndRejectsUnknownID(t *testing.T) {
	s, _ := OpenStore(t.TempDir())
	t0 := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	a, _ := s.Put(weekdayAlarm("Work", "06:45", "00112233"), t0)
	a.Name = "Work 2"
	t1 := t0.Add(time.Hour)
	b, err := s.Put(a, t1)
	if err != nil || !b.CreatedAt.Equal(t0) || !b.UpdatedAt.Equal(t1) {
		t.Fatalf("update: %+v %v", b, err)
	}
	if _, err = s.Put(Alarm{ID: "a_deadbeef", Name: "x", Rules: a.Rules}, t1); err != ErrNotFound {
		t.Fatalf("unknown id must be ErrNotFound, got %v", err)
	}
	if _, err = s.Put(Alarm{ID: "../etc", Name: "x", Rules: a.Rules}, t1); err == nil {
		t.Fatal("a hostile id must be rejected")
	}
	if err = s.Delete("a_deadbeef"); err != ErrNotFound {
		t.Fatal(err)
	}
	if err = s.Delete(a.ID); err != nil || len(s.Alarms()) != 0 {
		t.Fatalf("delete: %v", err)
	}
}

func TestStoreCorruptFileIsKeptAsideNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	bad := []byte(`{"alarms": [ {"name": "oops"`)
	if err := os.WriteFile(filepath.Join(dir, configFileName), bad, 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.LoadError() == "" || !strings.Contains(s.LoadError(), configFileName) {
		t.Fatalf("load error must name the file: %q", s.LoadError())
	}
	matches, _ := filepath.Glob(filepath.Join(dir, configFileName+".corrupt-*"))
	if len(matches) != 1 {
		t.Fatalf("corrupt copy not preserved: %v", matches)
	}
	if kept, _ := os.ReadFile(matches[0]); string(kept) != string(bad) {
		t.Fatal("corrupt copy was altered")
	}
	if len(s.Alarms()) != 0 {
		t.Fatal("starts empty")
	}
}

func TestStoreLimitsAndFiredPruning(t *testing.T) {
	s, _ := OpenStore(t.TempDir())
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	for i := range maxAlarms {
		if _, err := s.Put(weekdayAlarm("A"+string(rune('a'+i%26))+string(rune('a'+i/26)), "06:45", "00112233"), now); err != nil {
			t.Fatalf("alarm %d: %v", i, err)
		}
	}
	if _, err := s.Put(weekdayAlarm("one too many", "06:45", "00112233"), now); err == nil {
		t.Fatal("the alarm limit must hold")
	}
	if err := s.MarkFired("old", now.Add(-100*time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkFired("new", now, now); err != nil {
		t.Fatal(err)
	}
	if s.Fired("old") || !s.Fired("new") {
		t.Fatalf("pruning wrong: old=%v new=%v", s.Fired("old"), s.Fired("new"))
	}
}

func TestEventsAreCapped(t *testing.T) {
	s, _ := OpenStore(t.TempDir())
	for i := range maxEvents + 20 {
		_ = s.AddEvent(Event{Kind: "x", Detail: string(rune('a' + i%26))})
	}
	if n := len(s.Events()); n != maxEvents {
		t.Fatalf("events = %d", n)
	}
}

func TestNormalizeRejections(t *testing.T) {
	base := func() Alarm { return weekdayAlarm("Work", "06:45", "00112233") }
	bad := map[string]func(a *Alarm){
		"empty name":      func(a *Alarm) { a.Name = "  " },
		"bad time":        func(a *Alarm) { a.Rules[0].Time = "25:00" },
		"bad time format": func(a *Alarm) { a.Rules[0].Time = "6:45" },
		"no days or date": func(a *Alarm) { a.Rules[0].Days = nil },
		"days and date":   func(a *Alarm) { a.Rules[0].Date = "2026-12-25" },
		"bad date":        func(a *Alarm) { a.Rules[0].Days = nil; a.Rules[0].Date = "2026-02-30" },
		"bad day":         func(a *Alarm) { a.Rules[0].Days = []string{"funday"} },
		"no rules":        func(a *Alarm) { a.Rules = nil },
		"bad esn":         func(a *Alarm) { a.Robots = []string{"not-hex!"} },
		"bad tz":          func(a *Alarm) { a.Timezone = "Mars/Olympus" },
		"huge volume":     func(a *Alarm) { a.Volume = 150 },
		"short repeat":    func(a *Alarm) { a.Ring.RepeatSec = 3 },
		"long ring":       func(a *Alarm) { a.Ring.MaxSec = 99999 },
		"control in msg":  func(a *Alarm) { a.Message = "hi\x07" },
		"long message":    func(a *Alarm) { a.Message = strings.Repeat("x", maxMessageRunes+1) },
		"snooze too long": func(a *Alarm) { a.Snooze.Minutes = 90 },
		"path tone":       func(a *Alarm) { a.Tone = "../../etc/passwd" },
		"bad skip date":   func(a *Alarm) { a.SkipDates = []string{"tomorrow"} },
		"too many robots": func(a *Alarm) {
			a.Robots = make([]string, 17)
			for i := range a.Robots {
				a.Robots[i] = "0011223" + string(rune('0'+i%10))
			}
		},
	}
	for name, mutate := range bad {
		a := base()
		mutate(&a)
		if _, err := Normalize(a); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := Normalize(base()); err != nil {
		t.Fatalf("baseline rejected: %v", err)
	}
}

func TestNormalizeESN(t *testing.T) {
	for in, want := range map[string]string{"00112233": "00112233", " vic:00112233 ": "00112233", "44556677": "44556677"} {
		if got, err := NormalizeESN(in); err != nil || got != want {
			t.Errorf("%q -> %q %v", in, got, err)
		}
	}
	for _, in := range []string{"", "xyz", "00112233; rm -rf", "123"} {
		if _, err := NormalizeESN(in); err == nil {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestExpandMessage(t *testing.T) {
	loc := mustLoc(t, "America/Toronto")
	a := Alarm{Name: "Work"}
	at := time.Date(2026, 12, 7, 11, 45, 0, 0, time.UTC)
	got := ExpandMessage("Hi {name}, it is {time} on {day} {date}. {unknown} **bold** {snoozes}", a, at, loc, 2)
	if got != "Hi Work, it is 6:45 AM on Monday December 7. bold 2" {
		t.Fatalf("got %q", got)
	}
}
