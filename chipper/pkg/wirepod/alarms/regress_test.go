package alarms

// Regression tests for the defects the 2026-12-07 polyad confirmed. Each test names the finding it
// pins (C-numbers are the synthesis's) and fails with the defect present (see mutate_alarms.py).

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

// Monday 2026-12-07 22:30 EST (= 03:30Z Tuesday): "tomorrow" is Tuesday the 8th.
var monNight = time.Date(2026, 12, 8, 3, 30, 0, 0, time.UTC)

func TestC2CancelWhileRingingSilencesButKeepsFutureDays(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	saved := r.add(weekdayAlarm("Work", "06:45", "00112233"))
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ring", func() bool { return r.prov.ringCount() >= 1 })
	for _, say := range []string{"turn off the 6:45 alarm", "cancel the six forty five alarm", "cancel my 6 45 alarm", "delete the alarm"} {
		r2 := newRig(t, monMorning, "00112233")
		r2.start()
		a := r2.add(weekdayAlarm("Work", "06:45", "00112233"))
		r2.settle(31*time.Second, time.Second)
		waitFor(t, "ring", func() bool { return r2.prov.ringCount() >= 1 })
		reply, handled := r2.eng.HandleVoice("00112233", say)
		if !handled || reply != "Okay. Alarm off." {
			t.Errorf("%q -> %q handled=%v", say, reply, handled)
		}
		waitFor(t, "ring stopped", func() bool { return !r2.eng.Active("00112233") })
		if got, _ := r2.store.Get(a.ID); !got.Enabled {
			t.Errorf("%q switched the recurring alarm off for every future day", say)
		}
		n := r2.prov.ringCount()
		r2.settle(90*time.Second, time.Second)
		if r2.prov.ringCount() != n {
			t.Errorf("%q: kept ringing", say)
		}
	}
	_ = saved
}

func TestC1IdleCancelNeverTouchesAnotherRobotOrGuesses(t *testing.T) {
	phrases := []string{"turn off my alarm for tomorrow", "cancel tomorrow's alarm", "turn off the smoke alarm",
		"remind me to turn off the alarm", "turn off the house alarm", "turn off my alarm", "stop my alarm"}
	for _, say := range phrases {
		r := newRig(t, monNight, "00112233", "00aabbcc")
		r.start()
		other := r.add(weekdayAlarm("Weekday", "06:45", "00aabbcc"))
		reply, _ := r.eng.HandleVoice("00112233", say)
		got, _ := r.store.Get(other.ID)
		if !got.Enabled || len(got.SkipDates) != 0 {
			t.Errorf("%q (spoken to a robot that owns no alarm) changed another robot's alarm: enabled=%v skips=%v reply=%q", say, got.Enabled, got.SkipDates, reply)
		}
	}
}

func TestC1IdleBareCancelAsksInsteadOfDisabling(t *testing.T) {
	r := newRig(t, monNight, "00112233")
	r.start()
	a := r.add(weekdayAlarm("Work", "06:45", "00112233"))
	reply, handled := r.eng.HandleVoice("00112233", "turn off my alarm")
	if !handled || !strings.Contains(reply, "Work") {
		t.Fatalf("reply %q handled=%v", reply, handled)
	}
	if got, _ := r.store.Get(a.ID); !got.Enabled {
		t.Fatal("a bare cancel with nothing ringing must ask which alarm, not switch one off")
	}
}

func TestC1DayQualifiedCancelSkipsThatDayOnly(t *testing.T) {
	for _, say := range []string{"cancel tomorrow's alarm", "turn off my alarm for tomorrow", "skip tomorrow's alarm"} {
		r := newRig(t, monNight, "00112233")
		r.start()
		a := r.add(weekdayAlarm("Work", "06:45", "00112233"))
		reply, _ := r.eng.HandleVoice("00112233", say)
		got, _ := r.store.Get(a.ID)
		if !got.Enabled || len(got.SkipDates) != 1 || got.SkipDates[0] != "2026-12-08" {
			t.Errorf("%q: enabled=%v skips=%v reply=%q", say, got.Enabled, got.SkipDates, reply)
		}
		if f, _ := got.NextFire(r.clock.Now(), r.loc); f.Date != "2026-12-09" {
			t.Errorf("%q: next fire %s, want Wednesday 2026-12-09", say, f.Date)
		}
	}
}

func TestC1CancelByTimeMatchingTwoAlarmsActsOnNone(t *testing.T) {
	r := newRig(t, monNight, "00112233")
	r.start()
	a := r.add(weekdayAlarm("Work", "07:00", "00112233"))
	b := r.add(weekdayAlarm("Gym", "07:00", "00112233"))
	reply, _ := r.eng.HandleVoice("00112233", "cancel my seven a m alarm")
	if !strings.Contains(reply, "matches 2") {
		t.Fatalf("reply %q", reply)
	}
	for _, id := range []string{a.ID, b.ID} {
		if got, _ := r.store.Get(id); !got.Enabled {
			t.Fatal("an ambiguous cancel must change nothing")
		}
	}
}

func TestC4CancelOrQuestionNeverCreatesAnAlarm(t *testing.T) {
	r := newRig(t, monNight, "00112233")
	r.start()
	r.add(Alarm{Name: "Seven", Enabled: true, Robots: []string{"00112233"}, Rules: []Rule{{Days: weekOrder, Time: "07:00"}}})
	for _, say := range []string{"cancel the alarm i set for seven", "is my alarm set for seven", "what alarms do i have set",
		"remind me to set an alarm for my mother at seven", "what is an alarm clock", "turn off the alarm i set for six thirty"} {
		r.eng.HandleVoice("00112233", say)
		if n := len(r.store.Alarms()); n != 1 {
			t.Fatalf("%q left %d alarms (it must create none)", say, n)
		}
	}
}

func TestC3TimeOfDayResolution(t *testing.T) {
	loc := mustLoc(t, "America/Toronto")
	cases := []struct {
		hour int
		say  string
		want string
	}{
		{8, "set an alarm for ten tonight", "set=2026-12-07 22:00"},
		{8, "set an alarm for eight tonight", "set=2026-12-07 20:00"},
		{8, "set an alarm for nine thirty tonight", "set=2026-12-07 21:30"},
		{8, "set an alarm for six in the evening", "set=2026-12-07 18:00"},
		{3, "set an alarm for seven tonight", "set=2026-12-07 19:00"},
		{22, "set an alarm for seven in the morning", "set=2026-12-08 07:00"},
		{22, "set an alarm for six thirty", "set=2026-12-08 06:30|set=2026-12-08 18:30"},
		{1, "set an alarm for seven in the morning", "set=2026-12-07 07:00"},
		{1, "set an alarm for seven tomorrow", "set=2026-12-08 07:00"},
		{23, "set an alarm for seven tomorrow", "set=2026-12-08 07:00"},
		{14, "set an alarm in one minute", "set=2026-12-07 14:01|set=2026-12-07 14:02"},
		{14, "set an alarm for ten minutes", "set=2026-12-07 14:10|set=2026-12-07 14:11"},
		{14, "set an alarm for five this afternoon", "set=2026-12-07 17:00"},
		{14, "set an alarm for seven in the morning", "set=2026-12-08 07:00"},
		{8, "wake me up at seven", "set=2026-12-08 07:00"},
		{3, "wake me up at seven", "set=2026-12-07 07:00"},
		{0, "set an alarm for noon", "set=2026-12-07 12:00"},
		{14, "set an alarm for noon", "set=2026-12-08 12:00"},
		{0, "set an alarm for midnight", "set=2026-12-08 00:00"},
	}
	for _, c := range cases {
		now := time.Date(2026, 12, 7, c.hour, 0, 0, 0, loc)
		if got := outcome(c.say, false, now, loc); !matches(got, c.want) {
			t.Errorf("now=%02d:00 %q: want %s, got %s", c.hour, c.say, c.want, got)
		}
	}
}

func TestC3GuessedMeridiemIsSaidAloud(t *testing.T) {
	r := newRig(t, time.Date(2026, 12, 7, 13, 0, 0, 0, time.UTC), "00112233") // 08:00 EST
	r.start()
	reply, _ := r.eng.HandleVoice("00112233", "set an alarm for seven thirty")
	if !strings.Contains(reply, "I guessed P M") {
		t.Fatalf("a guessed p m must be said: %q", reply)
	}
	reply, _ = r.eng.HandleVoice("00112233", "set an alarm for seven thirty p m")
	if strings.Contains(reply, "guessed") {
		t.Fatalf("an explicit p m must not be flagged: %q", reply)
	}
}

func TestC7StopVariantsWhileRingingAndNoHijackOfOtherCommands(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	r.add(weekdayAlarm("Work", "06:45", "00112233"))
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ring", func() bool { return r.prov.ringCount() >= 1 })
	for _, say := range []string{"turn off the lights", "what time is it", "set a timer for five minutes", "turn the volume down"} {
		if _, handled := r.eng.HandleVoice("00112233", say); handled {
			t.Errorf("%q must not be claimed while an alarm rings", say)
		}
	}
	if !r.eng.Active("00112233") {
		t.Fatal("an unrelated phrase ended the ring")
	}
	if reply, handled := r.eng.HandleVoice("00112233", "okay okay im up vector"); !handled || reply != "Okay. Alarm off." {
		t.Fatalf("variant stop: %q %v", reply, handled)
	}
}

func TestC13AutoDeleteClearedWhenEditedIntoRecurring(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	one := r.add(Alarm{Name: "Voice", Enabled: true, AutoDelete: true, Robots: []string{"00112233"}, Rules: []Rule{{Date: "2026-12-07", Time: "06:45"}}})
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ring", func() bool { return r.prov.ringCount() >= 1 })
	edited := one
	edited.Rules = []Rule{{Days: []string{"mon", "tue", "wed", "thu", "fri"}, Time: "06:45"}}
	edited.Enabled = true
	saved, err := r.store.Put(edited, r.clock.Now())
	if err != nil {
		t.Fatal(err)
	}
	if saved.AutoDelete {
		t.Fatal("AutoDelete must be cleared once a rule repeats")
	}
	r.eng.Dismiss(Selector{})
	waitFor(t, "end", func() bool { return !r.eng.Active("00112233") })
	time.Sleep(50 * time.Millisecond)
	if _, ok := r.store.Get(one.ID); !ok {
		t.Fatal("the alarm that was edited into a weekday alarm was deleted when the old session ended")
	}
}

func TestC14SkipDatesArePrunedSoSkipNeverHitsTheCap(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	a := r.add(Alarm{Name: "Daily", Enabled: true, Robots: []string{"00112233"}, Rules: []Rule{{Days: weekOrder, Time: "06:45"}}})
	for day := range 80 {
		r.clock.Set(monMorning.AddDate(0, 0, day))
		if _, err := r.eng.SkipNext(a.ID, r.clock.Now()); err != nil {
			t.Fatalf("skip %d failed: %v", day+1, err)
		}
	}
	got, _ := r.store.Get(a.ID)
	if len(got.SkipDates) > 5 {
		t.Fatalf("%d skip dates kept; past ones must be pruned", len(got.SkipDates))
	}
}

func TestC10WorstCaseDataReloadsAndOversizeIsRefused(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	amp := strings.Repeat("&", maxMessageRunes)
	for i := range maxAlarms {
		// Name and every label are full of "&" as well: with HTML escaping on, each becomes six bytes,
		// and this is the load that took the file past the loader's limit (the polyad measured 4.27 MB).
		a := Alarm{Name: fmt.Sprintf("A%02d", i) + strings.Repeat("&", maxNameRunes-3), Enabled: true, Message: amp}
		for j := range maxRulesPerAlarm {
			a.Rules = append(a.Rules, Rule{Days: weekOrder, Time: fmt.Sprintf("%02d:%02d", j%24, j), Message: amp,
				Label: strings.Repeat("&", maxLabelRunes)})
		}
		if _, err = s.Put(a, now); err != nil {
			t.Fatalf("alarm %d: %v", i, err)
		}
	}
	s2, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s2.LoadError() != "" || len(s2.Alarms()) != maxAlarms {
		t.Fatalf("worst-case data did not reload: %d of %d alarms, error %q", len(s2.Alarms()), maxAlarms, s2.LoadError())
	}
	old := maxFileBytes
	maxFileBytes = 1 << 10
	defer func() { maxFileBytes = old }()
	first := s.Alarms()[0]
	first.Message = "shorter"
	if _, err = s.Put(first, now); err != errTooLarge {
		t.Fatalf("an over-limit save must be refused with errTooLarge, got %v", err)
	}
}

func TestC12QuietLiftFailureDoesNotRingMuted(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.prov.quiet["00112233"] = true
	r.prov.failSet = true
	r.start()
	a := weekdayAlarm("Work", "06:45", "00112233")
	a.OverrideQuiet = true
	r.add(a)
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ring attempted", func() bool { return r.prov.ringCount() >= 1 })
	if r.prov.lastRing().OverrideQuiet {
		t.Fatal("when quiet could not be lifted the plan must not claim an override")
	}
	if countKind(r.store.Events(), "error") == 0 {
		t.Fatal("a failed lift must be recorded")
	}
}

func TestC17BulkSwitchOffRestoresOnlyWhatItSwitchedOff(t *testing.T) {
	r := newRig(t, monNight, "00112233")
	r.start()
	on := r.add(weekdayAlarm("Work", "06:45", "00112233"))
	parked := weekdayAlarm("Vacation", "05:00", "00112233")
	parked.Enabled = false
	parkedSaved := r.add(parked)
	if reply, _ := r.eng.HandleVoice("00112233", "cancel all alarms"); !strings.HasPrefix(reply, "I turned off 1 alarm") {
		t.Fatalf("bulk off: %q", reply)
	}
	if reply, _ := r.eng.HandleVoice("00112233", "turn on all alarms"); !strings.HasPrefix(reply, "I turned back on 1 alarm") {
		t.Fatalf("bulk on: %q", reply)
	}
	if got, _ := r.store.Get(on.ID); !got.Enabled {
		t.Fatal("the alarm the bulk switch-off turned off must come back")
	}
	if got, _ := r.store.Get(parkedSaved.ID); got.Enabled {
		t.Fatal("an alarm parked on purpose must stay parked")
	}
}

func TestC1RemindPhrasesAreLeftToTheTaskBridge(t *testing.T) {
	r := newRig(t, monNight, "00112233")
	r.start()
	a := r.add(weekdayAlarm("Work", "07:00", "00112233"))
	for _, say := range []string{"remind me at seven to turn off the alarm", "remind me in ten minutes to turn off the alarm", "remind me to set an alarm"} {
		if _, handled := r.eng.HandleVoice("00112233", say); handled {
			t.Errorf("%q must fall through to the task bridge", say)
		}
	}
	if got, _ := r.store.Get(a.ID); !got.Enabled || len(r.store.Alarms()) != 1 {
		t.Fatal("a reminder phrase changed an alarm")
	}
}

// C11: Snooze writes snap fields under e.mu while a cycle starts. Run with -race.
func TestC11SnoozeDismissEditChurnIsRaceFree(t *testing.T) {
	r := newRig(t, monMorning, "00112233", "8899aabb", "44556677")
	r.start()
	var ids []string
	for _, esn := range []string{"00112233", "8899aabb", "44556677"} {
		for i := range 4 {
			a := weekdayAlarm(fmt.Sprintf("%s-%d", esn[:4], i), "06:45", esn)
			a.Ring = RingPolicy{RepeatSec: 10, MaxSec: 120}
			a.Snooze = SnoozePolicy{Minutes: 1, Max: 10}
			ids = append(ids, r.add(a).ID)
		}
	}
	r.settle(31*time.Second, time.Second)
	waitFor(t, "sessions", func() bool { return len(r.eng.Sessions()) >= 6 })
	var wg sync.WaitGroup
	for w := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 150 {
				switch (w + i) % 4 {
				case 0:
					r.eng.Snooze(Selector{AlarmID: ids[i%len(ids)]}, 0)
				case 1:
					_ = r.eng.Sessions()
				case 2:
					r.clock.Advance(3 * time.Second)
					r.eng.Wake()
				default:
					_ = r.eng.Active("00112233")
				}
			}
		}()
	}
	wg.Wait()
	r.eng.Dismiss(Selector{})
	waitFor(t, "all ended", func() bool { return len(r.eng.Sessions()) == 0 })
}

var _ = context.Background
