package alarms

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Monday 2026-12-07 06:44:30 EST = 11:44:30Z; the alarm below is 06:45 EST = 11:45Z.
var monMorning = time.Date(2026, 12, 7, 11, 44, 30, 0, time.UTC)

func TestAlarmFiresOnceAndRepeatsUntilDismissed(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	a := weekdayAlarm("Work", "06:45", "00112233")
	a.Ring = RingPolicy{RepeatSec: 30, MaxSec: 300}
	r.add(a)
	r.settle(31*time.Second, time.Second) // crosses 06:45
	waitFor(t, "first ring", func() bool { return r.prov.ringCount() >= 1 })
	p := r.prov.lastRing()
	if p.ESN != "00112233" || len(p.PCM) == 0 || p.Say != "Wake up. It is 6:45 AM." {
		t.Fatalf("unexpected plan: esn=%s pcm=%d say=%q", p.ESN, len(p.PCM), p.Say)
	}
	if !r.eng.Active("00112233") {
		t.Fatal("session should be active while ringing")
	}
	r.settle(61*time.Second, time.Second)
	waitFor(t, "repeat rings", func() bool { return r.prov.ringCount() >= 3 })
	if n := r.eng.Dismiss(Selector{ESN: "00112233"}); n != 1 {
		t.Fatalf("dismissed %d sessions", n)
	}
	waitFor(t, "session end", func() bool { return !r.eng.Active("00112233") })
	before := r.prov.ringCount()
	r.settle(120*time.Second, time.Second)
	if r.prov.ringCount() != before {
		t.Fatal("rang after dismissal")
	}
	if got := countKind(r.store.Events(), "fired"); got != 1 {
		t.Fatalf("fired events = %d (kinds %v)", got, eventKinds(r.store.Events()))
	}
	if got := countKind(r.store.Events(), "dismissed"); got != 1 {
		t.Fatalf("dismissed events = %d", got)
	}
}

func TestDismissCutsTheTonePromptly(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.prov.hook = func(ctx context.Context, p RingPlan) error { <-ctx.Done(); return ctx.Err() }
	r.start()
	r.add(weekdayAlarm("Work", "06:45", "00112233"))
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ring in flight", func() bool { return r.prov.ringCount() == 1 })
	start := time.Now()
	r.eng.Dismiss(Selector{})
	waitFor(t, "session end", func() bool { return !r.eng.Active("00112233") })
	if time.Since(start) > time.Second {
		t.Fatalf("dismiss took %v with a blocked ring", time.Since(start))
	}
}

func TestSnoozeThenRingAgainThenLimit(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	a := weekdayAlarm("Work", "06:45", "00112233")
	a.Snooze = SnoozePolicy{Minutes: 5, Max: 2}
	a.Ring = RingPolicy{RepeatSec: 30, MaxSec: 120}
	r.add(a)
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ringing", func() bool { return r.prov.ringCount() >= 1 })

	res := r.eng.Snooze(Selector{ESN: "00112233"}, 0)
	if res.Snoozed != 1 || res.Minutes != 5 {
		t.Fatalf("snooze 1: %+v", res)
	}
	rings := r.prov.ringCount()
	r.settle(4*time.Minute, 5*time.Second) // inside the 5 minute snooze
	if r.prov.ringCount() != rings {
		t.Fatal("rang during a snooze")
	}
	if v := r.eng.Sessions(); len(v) != 1 || v[0].State != StateSnoozed || v[0].SnoozesLeft != 1 {
		t.Fatalf("view during snooze: %+v", v)
	}
	r.settle(70*time.Second, 5*time.Second) // past 5 minutes
	waitFor(t, "ring after snooze", func() bool { return r.prov.ringCount() > rings })

	if res = r.eng.Snooze(Selector{}, 3); res.Snoozed != 1 || res.Minutes != 3 {
		t.Fatalf("snooze 2 (explicit minutes): %+v", res)
	}
	r.settle(3*time.Minute+10*time.Second, 5*time.Second)
	waitFor(t, "second wake", func() bool { v := r.eng.Sessions(); return len(v) == 1 && v[0].State == StateRinging })
	if res = r.eng.Snooze(Selector{}, 0); res.Snoozed != 0 || res.Refused != 1 || !strings.Contains(res.Reason, "no snoozes left") {
		t.Fatalf("third snooze must be refused: %+v", res)
	}
}

func TestSnoozeDisabledRefuses(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	a := weekdayAlarm("Work", "06:45", "00112233")
	a.Snooze = SnoozePolicy{Minutes: 5, Max: 3, Disabled: true}
	r.add(a)
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ringing", func() bool { return r.prov.ringCount() >= 1 })
	if res := r.eng.Snooze(Selector{}, 0); res.Snoozed != 0 || res.Refused != 1 {
		t.Fatalf("%+v", res)
	}
}

func TestRingExpiresAfterMaxSec(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	a := weekdayAlarm("Work", "06:45", "00112233")
	a.Ring = RingPolicy{RepeatSec: 30, MaxSec: 60}
	r.add(a)
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ringing", func() bool { return r.prov.ringCount() >= 1 })
	r.settle(90*time.Second, time.Second)
	waitFor(t, "expiry", func() bool { return !r.eng.Active("00112233") })
	if countKind(r.store.Events(), "expired") != 1 {
		t.Fatalf("events: %v", eventKinds(r.store.Events()))
	}
	if n := r.prov.ringCount(); n < 2 || n > 4 {
		t.Fatalf("expected a few cycles inside a 60s window with 30s repeat, got %d", n)
	}
}

func TestPerRuleOverridesToneMessageVolume(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	a := Alarm{Name: "Routine", Enabled: true, Robots: []string{"00112233"}, Tone: "bell", Message: "Default {name}", Volume: 50,
		Rules: []Rule{{Days: []string{"mon"}, Time: "06:45", Tone: "chime", Message: "Monday go {time} {day}", Volume: 90},
			{Days: []string{"sat"}, Time: "09:00"}}}
	r.add(a)
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ring", func() bool { return r.prov.ringCount() >= 1 })
	p := r.prov.lastRing()
	chime, _ := r.tones.PCM("chime")
	if string(p.PCM) != string(chime) || p.Say != "Monday go 6:45 AM Monday" || p.Volume != 90 {
		t.Fatalf("rule override not applied: say=%q vol=%d samePCM=%v", p.Say, p.Volume, string(p.PCM) == string(chime))
	}
}

func TestEscalateRaisesVolume(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	a := weekdayAlarm("Work", "06:45", "00112233")
	a.Volume, a.Ring = 100, RingPolicy{RepeatSec: 10, MaxSec: 120, Escalate: true}
	r.add(a)
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ring", func() bool { return r.prov.ringCount() >= 1 })
	r.settle(35*time.Second, time.Second)
	waitFor(t, "4 rings", func() bool { return r.prov.ringCount() >= 4 })
	r.prov.mu.Lock()
	defer r.prov.mu.Unlock()
	got := []int{r.prov.rings[0].Volume, r.prov.rings[1].Volume, r.prov.rings[2].Volume}
	if got[0] != 40 || got[1] != 55 || got[2] != 70 {
		t.Fatalf("volumes %v, want 40,55,70", got)
	}
}

func TestSuppressedEndsTheSessionAndSaysWhy(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.prov.hook = func(ctx context.Context, p RingPlan) error { return &SuppressedError{Reason: "cryosleep"} }
	r.start()
	r.add(weekdayAlarm("Work", "06:45", "00112233"))
	r.settle(31*time.Second, time.Second)
	waitFor(t, "end", func() bool { return countKind(r.store.Events(), "suppressed") == 1 && !r.eng.Active("00112233") })
	if r.prov.ringCount() != 1 {
		t.Fatalf("a suppressed alarm must not retry, rang %d times", r.prov.ringCount())
	}
}

func TestQuietLiftedThenRestoredAndRefcounted(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.prov.quiet["00112233"] = true
	r.start()
	a := weekdayAlarm("Work", "06:45", "00112233")
	a.OverrideQuiet = true
	r.add(a)
	b := weekdayAlarm("Second", "06:45", "00112233")
	b.OverrideQuiet = true
	r.add(b)
	r.settle(31*time.Second, time.Second)
	waitFor(t, "both ring", func() bool { return len(r.eng.Sessions()) == 2 })
	waitFor(t, "quiet lifted while ringing", func() bool { return !r.prov.Quiet("00112233") && r.prov.ringCount() >= 2 })
	r.eng.Dismiss(Selector{AlarmID: r.store.Alarms()[0].ID})
	waitFor(t, "one left", func() bool { return len(r.eng.Sessions()) == 1 })
	if r.prov.Quiet("00112233") {
		t.Fatal("quiet restored while a second alarm still rings")
	}
	r.eng.Dismiss(Selector{})
	waitFor(t, "none left", func() bool { return len(r.eng.Sessions()) == 0 })
	waitFor(t, "quiet back on", func() bool { return r.prov.Quiet("00112233") })
	if got := r.prov.setQuiet; len(got) != 2 || got[0] != "00112233:off" || got[1] != "00112233:on" {
		t.Fatalf("SetQuiet calls: %v", got)
	}
	if m := r.store.QuietLifted(); len(m) != 0 {
		t.Fatalf("marker left behind: %v", m)
	}
}

func TestQuietNotOverriddenByDefault(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.prov.quiet["00112233"] = true
	r.start()
	r.add(weekdayAlarm("Work", "06:45", "00112233"))
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ring attempted", func() bool { return r.prov.ringCount() >= 1 })
	if !r.prov.Quiet("00112233") || len(r.prov.setQuiet) != 0 {
		t.Fatalf("quiet must be untouched without override: %v", r.prov.setQuiet)
	}
	if r.prov.lastRing().OverrideQuiet {
		t.Fatal("plan must not ask the provider to override quiet")
	}
}

func TestQuietRecoveredAfterCrashMidRing(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.prov.quiet["00112233"] = true
	if err := r.store.SetQuietLifted("00112233", true); err != nil { // the previous run lifted it then died
		t.Fatal(err)
	}
	r.prov.quiet["00112233"] = false
	r.eng = NewEngine(r.store, r.tones, r.prov, r.clock)
	r.start()
	waitFor(t, "recovery", func() bool { return r.prov.Quiet("00112233") })
	if m := r.store.QuietLifted(); len(m) != 0 {
		t.Fatalf("marker not cleared: %v", m)
	}
}

func TestNoDoubleRingAcrossRestart(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	r.add(weekdayAlarm("Work", "06:45", "00112233"))
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ring", func() bool { return r.prov.ringCount() >= 1 })
	r.eng.Dismiss(Selector{})
	waitFor(t, "end", func() bool { return !r.eng.Active("00112233") })
	n := r.prov.ringCount()
	r.restart()
	r.settle(3*time.Minute, 5*time.Second)
	if r.prov.ringCount() != n {
		t.Fatalf("restart rang a fired alarm again (%d -> %d)", n, r.prov.ringCount())
	}
}

func TestLateStartWithinGraceRingsAndBeyondGraceIsMissed(t *testing.T) {
	r := newRig(t, monMorning.Add(8*time.Minute), "00112233") // pod comes up 06:52:30, alarm was 06:45
	a := weekdayAlarm("Work", "06:45", "00112233")
	if _, err := r.store.Put(a, monMorning.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	r.start()
	waitFor(t, "late ring", func() bool { return r.prov.ringCount() >= 1 })
	if d := r.store.Events(); !strings.Contains(d[0].Detail, "late") {
		t.Fatalf("late fire must say so: %+v", d[0])
	}

	r2 := newRig(t, monMorning.Add(40*time.Minute), "00112233") // 07:24, beyond the 10 minute grace
	if _, err := r2.store.Put(weekdayAlarm("Work", "06:45", "00112233"), monMorning.Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	r2.start()
	waitFor(t, "missed event", func() bool { return countKind(r2.store.Events(), "missed") == 1 })
	if r2.prov.ringCount() != 0 {
		t.Fatal("rang beyond grace")
	}
}

func TestPausedSuppressesAndRecords(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	if _, err := r.store.SetSettings(Settings{Timezone: "America/Toronto", GraceSec: 600, Paused: true}); err != nil {
		t.Fatal(err)
	}
	r.add(weekdayAlarm("Work", "06:45", "00112233"))
	r.settle(31*time.Second, time.Second)
	waitFor(t, "suppressed", func() bool { return countKind(r.store.Events(), "suppressed") == 1 })
	if r.prov.ringCount() != 0 {
		t.Fatal("rang while paused")
	}
}

func TestOneOffDisablesItselfAndVoiceOneOffIsDeleted(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	r.add(Alarm{Name: "Once", Enabled: true, Robots: []string{"00112233"}, Rules: []Rule{{Date: "2026-12-07", Time: "06:45"}}})
	r.add(Alarm{Name: "Voice", Enabled: true, AutoDelete: true, Robots: []string{"00112233"}, Rules: []Rule{{Date: "2026-12-07", Time: "06:45"}}})
	r.settle(31*time.Second, time.Second)
	waitFor(t, "both ring", func() bool { return len(r.eng.Sessions()) == 2 })
	r.eng.Dismiss(Selector{})
	waitFor(t, "end", func() bool { return len(r.eng.Sessions()) == 0 })
	waitFor(t, "voice one-off removed", func() bool { return len(r.store.Alarms()) == 1 })
	left := r.store.Alarms()[0]
	if left.Name != "Once" || left.Enabled {
		t.Fatalf("one-off should remain but be disabled: %+v", left)
	}
}

func TestSessionsResumeAfterRestartAndStaleOnesExpire(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	a := weekdayAlarm("Work", "06:45", "00112233")
	a.Ring = RingPolicy{RepeatSec: 30, MaxSec: 300}
	r.add(a)
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ring", func() bool { return r.prov.ringCount() >= 1 })
	r.eng.Snooze(Selector{}, 0)
	waitFor(t, "snoozed", func() bool { v := r.eng.Sessions(); return len(v) == 1 && v[0].State == StateSnoozed })
	r.restart()
	waitFor(t, "resumed", func() bool { v := r.eng.Sessions(); return len(v) == 1 && v[0].State == StateSnoozed })
	if countKind(r.store.Events(), "resumed") != 1 {
		t.Fatalf("events %v", eventKinds(r.store.Events()))
	}
	r.eng.Close()
	r.clock.Advance(2 * time.Hour) // the pod was down well past the ring window
	r.open()
	if err := r.eng.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(r.eng.Close)
	waitFor(t, "stale expired", func() bool { return countKind(r.store.Events(), "expired") >= 1 })
	if len(r.eng.Sessions()) != 0 {
		t.Fatal("a stale session must not resume")
	}
}

func TestTestRingRingsOnceAndHonoursDismiss(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	a := weekdayAlarm("Preview", "06:45", "00112233")
	if err := r.eng.RingNow(a, "VIC:00112233", 0); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "ring", func() bool { return r.prov.ringCount() == 1 })
	waitFor(t, "end", func() bool { return len(r.eng.Sessions()) == 0 })
	if !r.prov.lastRing().Test {
		t.Fatal("plan should be marked as a test")
	}
	if len(r.store.Sessions()) != 0 {
		t.Fatal("test sessions must not be persisted")
	}
}

func TestSkipNextRollsPastOneDay(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	a := r.add(weekdayAlarm("Work", "06:45", "00112233"))
	date, err := r.eng.SkipNext(a.ID, r.clock.Now())
	if err != nil || date != "2026-12-07" {
		t.Fatalf("skipped %q err=%v", date, err)
	}
	r.settle(40*time.Second, time.Second)
	time.Sleep(20 * time.Millisecond)
	if r.prov.ringCount() != 0 {
		t.Fatal("rang on a skipped date")
	}
	f, _ := r.store.Alarms()[0].NextFire(r.clock.Now(), r.loc)
	if f.Date != "2026-12-08" {
		t.Fatalf("next fire after skip: %v", f.Date)
	}
}

func TestWeeklyAlarmRingsOnEachDayNotJustTheFirst(t *testing.T) {
	r := newRig(t, monMorning, "00112233")
	r.start()
	r.add(weekdayAlarm("Work", "06:45", "00112233"))
	r.settle(31*time.Second, time.Second)
	waitFor(t, "monday ring", func() bool { return r.prov.ringCount() >= 1 })
	r.eng.Dismiss(Selector{})
	waitFor(t, "end", func() bool { return !r.eng.Active("00112233") })
	n := r.prov.ringCount()
	r.clock.Set(time.Date(2026, 12, 8, 11, 44, 30, 0, time.UTC)) // Tuesday 06:44:30 EST
	r.settle(31*time.Second, time.Second)
	waitFor(t, "tuesday ring", func() bool { return r.prov.ringCount() > n })
	if got := countKind(r.store.Events(), "fired"); got != 2 {
		t.Fatalf("fired events across Monday and Tuesday = %d, want 2", got)
	}
}
