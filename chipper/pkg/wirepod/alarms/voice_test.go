package alarms

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestNormalizeSpeechAndClockParsing(t *testing.T) {
	cases := []struct {
		in    string
		hour  int
		min   int
		is24  bool
		mer   string
		found bool
	}{
		{"set an alarm for seven thirty a m", 7, 30, true, "am", true},
		{"set an alarm for seven thirty p m", 19, 30, true, "pm", true},
		{"alarm for 6:45 am", 6, 45, true, "am", true},
		{"alarm for six forty five", 6, 45, false, "", true},
		{"wake me up at seven", 7, 0, false, "", true},
		{"alarm for seven o'clock", 7, 0, false, "", true},
		{"alarm for seven oh five a m", 7, 5, true, "am", true},
		{"alarm for half past six", 6, 30, false, "", true},
		{"alarm for quarter to eight", 7, 45, false, "", true},
		{"alarm for quarter past seven p m", 19, 15, true, "pm", true},
		{"alarm for ten to seven", 6, 50, false, "", true},
		{"alarm for noon", 12, 0, true, "", true},
		{"alarm for midnight", 0, 0, true, "", true},
		{"alarm for thirteen thirty", 13, 30, true, "", true},
		{"alarm for twelve a m", 0, 0, true, "am", true},
		{"alarm for twelve p m", 12, 0, true, "pm", true},
		{"what alarms do i have", 0, 0, false, "", false},
	}
	for _, c := range cases {
		got, ok := ParseClockTime(normalizeSpeech(c.in))
		if ok != c.found || (ok && (got.Hour != c.hour || got.Minute != c.min || got.Is24 != c.is24 || got.Meridiem != c.mer)) {
			t.Errorf("%q -> %+v ok=%v, want %d:%02d is24=%v mer=%q ok=%v", c.in, got, ok, c.hour, c.min, c.is24, c.mer, c.found)
		}
	}
}

func TestParseRelative(t *testing.T) {
	cases := map[string]time.Duration{
		"set an alarm in twenty minutes":               20 * time.Minute,
		"wake me up in an hour":                        time.Hour,
		"set an alarm in half an hour":                 30 * time.Minute,
		"set an alarm in two hours and thirty minutes": 150 * time.Minute,
		"set an alarm in an hour and a half":           90 * time.Minute,
		"alarm in 45 minutes":                          45 * time.Minute,
	}
	for in, want := range cases {
		got, ok := ParseRelative(normalizeSpeech(in))
		if !ok || got != want {
			t.Errorf("%q -> %v ok=%v want %v", in, got, ok, want)
		}
	}
	for _, bad := range []string{"set an alarm in the morning", "set an alarm for seven", "alarm in 500 hours"} {
		if d, ok := ParseRelative(normalizeSpeech(bad)); ok {
			t.Errorf("%q should not parse as relative, got %v", bad, d)
		}
	}
}

func TestParseDays(t *testing.T) {
	cases := []struct {
		in   string
		days string
		rel  string
		wd   string
	}{
		{"every weekday", "mon,tue,wed,thu,fri", "", ""},
		{"on weekends", "sat,sun", "", ""},
		{"every day", "mon,tue,wed,thu,fri,sat,sun", "", ""},
		{"every monday", "mon", "", ""},
		{"on mondays and wednesdays", "mon,wed", "", ""},
		{"on friday", "", "", "fri"},
		{"tomorrow", "", "tomorrow", ""},
		{"tonight", "", "today", ""},
		{"nothing relevant", "", "", ""},
	}
	for _, c := range cases {
		got := ParseDays(normalizeSpeech(c.in))
		if strings.Join(got.Days, ",") != c.days || got.Relative != c.rel || got.Weekday != c.wd {
			t.Errorf("%q -> %+v", c.in, got)
		}
	}
}

func TestClassifyVoice(t *testing.T) {
	cases := []struct {
		in     string
		active bool
		kind   voiceKind
	}{
		{"set an alarm for seven thirty a m", false, vkSet},
		{"set a weekday alarm for six thirty", false, vkSet},
		{"wake me up at six forty five", false, vkSet},
		{"alarm for seven am", false, vkSet},
		{"set an alarm in twenty minutes", false, vkSet},
		{"set an alarm for ten minutes", false, vkSet},
		{"what alarms do i have", false, vkList},
		{"what alarms do i have set", false, vkList},
		{"when is my next alarm", false, vkList},
		{"list my alarms", false, vkList},
		{"is my alarm set for seven", false, vkList},
		{"cancel my seven thirty alarm", false, vkCancel},
		{"cancel the alarm i set for seven", false, vkCancel},
		{"delete the alarm", false, vkCancel},
		{"turn off the alarm", false, vkCancel},
		{"stop my alarm", false, vkCancel},
		{"cancel all alarms", false, vkDisableAll},
		{"turn off all my alarms", false, vkDisableAll},
		{"turn on all alarms", false, vkEnableAll},
		{"turn on my alarm", false, vkEnableOne},
		{"pause all alarms", false, vkPause},
		{"resume all alarms", false, vkResume},
		{"skip my next alarm", false, vkSkip},
		{"snooze the alarm", false, vkSnooze},
		{"stop", false, vkNone},
		{"snooze", false, vkNone},
		{"i'm up", false, vkNone},
		{"stop", true, vkStop},
		{"stop the alarm", true, vkStop},
		{"turn off the alarm", true, vkStop},
		{"i'm up", true, vkStop},
		{"okay okay im up", true, vkStop},
		{"stop it vector", true, vkStop},
		{"shut it off", true, vkStop},
		{"cancel", true, vkStop},
		{"snooze", true, vkSnooze},
		{"snooze for ten minutes", true, vkSnooze},
		{"five more minutes", true, vkSnooze},
		{"give me a few more minutes", true, vkSnooze},
		{"turn off the lights", true, vkNone},
		{"what time is it", true, vkNone},
		{"set a timer for five more minutes", true, vkNone},
		{"set a timer for five minutes", false, vkNone},
		{"what is the weather", false, vkNone},
		{"stop right there", false, vkNone},
		{"remind me to turn off the alarm", false, vkNone},
		{"turn off the smoke alarm", false, vkNone},
		{"what is an alarm clock", false, vkNone},
		{"hey vector set an alarm for six am please", false, vkSet},
	}
	for _, c := range cases {
		if got := classifyVoice(c.in, c.active); got.kind != c.kind {
			t.Errorf("%q active=%v -> kind %d, want %d", c.in, c.active, got.kind, c.kind)
		}
	}
	if in := classifyVoice("snooze for ten minutes", true); in.minutes != 10 {
		t.Errorf("snooze minutes = %d", in.minutes)
	}
	if in := classifyVoice("snooze for half an hour", true); in.minutes != 30 {
		t.Errorf("half an hour = %d", in.minutes)
	}
	if in := classifyVoice("set an alarm called gym time for five pm on mondays", false); in.name != "gym time" {
		t.Errorf("name = %q", in.name)
	}
}

func voiceRig(t *testing.T, now time.Time) *testRig {
	r := newRig(t, now, "00112233")
	r.start()
	return r
}

func TestVoiceSetAlarmVariants(t *testing.T) {
	// Monday 2026-12-07 08:00 EST = 13:00Z
	now := time.Date(2026, 12, 7, 13, 0, 0, 0, time.UTC)
	cases := []struct {
		say    string
		reply  string
		date   string
		days   string
		clock  string
		delete bool
	}{
		{"set an alarm for seven thirty a m", "Alarm set for 7:30 AM tomorrow.", "2026-12-08", "", "07:30", true},
		{"set an alarm for nine a m", "Alarm set for 9:00 AM today.", "2026-12-07", "", "09:00", true},
		{"set an alarm for seven thirty", "Alarm set for 7:30 PM today. I guessed P M. Say a m or p m to be exact.", "2026-12-07", "", "19:30", true},
		{"set an alarm for six forty five a m on weekdays", "Alarm set for 6:45 AM every weekday.", "", "mon,tue,wed,thu,fri", "06:45", false},
		{"wake me up at seven thirty tomorrow", "Alarm set for 7:30 AM tomorrow.", "2026-12-08", "", "07:30", true},
		{"set an alarm for ten a m on friday", "Alarm set for 10:00 AM on Friday.", "2026-12-11", "", "10:00", true},
		{"set an alarm in twenty minutes", "Alarm set for 8:21 AM today.", "2026-12-07", "", "08:21", true},
		{"set an alarm for twelve thirty tomorrow", "Alarm set for 12:30 PM tomorrow.", "2026-12-08", "", "12:30", true},
		{"set an alarm for seven tomorrow", "Alarm set for 7:00 AM tomorrow.", "2026-12-08", "", "07:00", true},
		{"set an alarm for eight thirty p m every monday", "Alarm set for 8:30 PM every Monday.", "", "mon", "20:30", false},
		{"set an alarm for seven a m on mondays and wednesdays", "Alarm set for 7:00 AM every Monday and Wednesday.", "", "mon,wed", "07:00", false},
	}
	for _, c := range cases {
		r := voiceRig(t, now)
		reply, handled := r.eng.HandleVoice("00112233", c.say)
		if !handled || reply != c.reply {
			t.Errorf("%q -> %q handled=%v, want %q", c.say, reply, handled, c.reply)
			continue
		}
		al := r.store.Alarms()
		if len(al) != 1 {
			t.Errorf("%q: %d alarms stored", c.say, len(al))
			continue
		}
		a, rule := al[0], al[0].Rules[0]
		if rule.Date != c.date || strings.Join(rule.Days, ",") != c.days || rule.Time != c.clock || a.AutoDelete != c.delete ||
			len(a.Robots) != 1 || a.Robots[0] != "00112233" {
			t.Errorf("%q stored %+v autodelete=%v robots=%v", c.say, rule, a.AutoDelete, a.Robots)
		}
	}
}

func TestVoiceSetRefusals(t *testing.T) {
	now := time.Date(2026, 12, 7, 13, 0, 0, 0, time.UTC)
	r := voiceRig(t, now)
	if reply, _ := r.eng.HandleVoice("00112233", "set an alarm"); !strings.Contains(reply, "did not catch a time") {
		t.Errorf("no time: %q", reply)
	}
	if reply, _ := r.eng.HandleVoice("00112233", "set an alarm for seven a m today"); !strings.Contains(reply, "already passed") {
		t.Errorf("past today: %q", reply)
	}
	if len(r.store.Alarms()) != 0 {
		t.Fatal("a refused request must not store anything")
	}
}

func TestVoiceListCancelSkipBulk(t *testing.T) {
	now := time.Date(2026, 12, 7, 13, 0, 0, 0, time.UTC)
	r := voiceRig(t, now)
	if reply, _ := r.eng.HandleVoice("00112233", "what alarms do i have"); reply != "You have no alarms set." {
		t.Errorf("empty list: %q", reply)
	}
	r.add(weekdayAlarm("Work", "06:45", "00112233"))
	r.add(Alarm{Name: "Gym", Enabled: true, Robots: []string{"00112233"}, Rules: []Rule{{Days: []string{"tue"}, Time: "17:00"}}})
	reply, _ := r.eng.HandleVoice("00112233", "what alarms do i have")
	if !strings.HasPrefix(reply, "You have 2 alarms. Next: Work at 6:45 AM tomorrow. Then: Gym at 5:00 PM tomorrow") {
		t.Errorf("list: %q", reply)
	}
	if reply, _ = r.eng.HandleVoice("00112233", "cancel the alarm"); !strings.Contains(reply, "You have 2 alarms") {
		t.Errorf("ambiguous cancel must ask: %q", reply)
	}
	if reply, _ = r.eng.HandleVoice("00112233", "cancel my five p m alarm"); !strings.HasPrefix(reply, "Switched off Gym.") || !strings.Contains(reply, "every day") {
		t.Errorf("cancel by time: %q", reply)
	}
	if got, _ := r.store.Get(r.store.Alarms()[0].ID); got.Name == "Gym" && got.Enabled {
		t.Error("Gym should be switched off")
	}
	if reply, _ = r.eng.HandleVoice("00112233", "skip my next alarm"); !strings.Contains(reply, "Skipping Work") {
		t.Errorf("skip: %q", reply)
	}
	if reply, _ = r.eng.HandleVoice("00112233", "pause all alarms"); reply != "All alarms are paused." || !r.store.Settings().Paused {
		t.Errorf("pause: %q", reply)
	}
	if reply, _ = r.eng.HandleVoice("00112233", "resume all alarms"); reply != "Alarms are back on." || r.store.Settings().Paused {
		t.Errorf("resume: %q", reply)
	}
	if reply, _ = r.eng.HandleVoice("00112233", "cancel all alarms"); !strings.HasPrefix(reply, "I turned off") {
		t.Errorf("disable all: %q", reply)
	}
	if reply, _ = r.eng.HandleVoice("00112233", "enable all alarms"); !strings.HasPrefix(reply, "I turned back on") {
		t.Errorf("enable all: %q", reply)
	}
}

func TestVoiceStopAndSnoozeOnlyClaimedWhileRinging(t *testing.T) {
	r := voiceRig(t, monMorning)
	for _, say := range []string{"stop", "snooze", "five more minutes", "im up"} {
		if reply, handled := r.eng.HandleVoice("00112233", say); handled {
			t.Errorf("%q must fall through to the robot when nothing rings, got %q", say, reply)
		}
	}
	if reply, handled := r.eng.HandleVoice("00112233", "stop the alarm"); !handled || reply == "" {
		t.Errorf("an explicit alarm phrase is ours even when idle: %q %v", reply, handled)
	}
	a := weekdayAlarm("Work", "06:45", "00112233")
	a.Snooze = SnoozePolicy{Minutes: 9, Max: 1}
	r.add(a)
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ring", func() bool { return r.prov.ringCount() >= 1 })
	if reply, handled := r.eng.HandleVoice("00112233", "snooze for ten minutes"); !handled || reply != "Snoozed for 10 minutes." {
		t.Errorf("snooze: %q %v", reply, handled)
	}
	if reply, _ := r.eng.HandleVoice("00112233", "stop"); reply != "Okay. Alarm off." {
		t.Errorf("stop while snoozed: %q", reply)
	}
	waitFor(t, "ended", func() bool { return !r.eng.Active("00112233") })
}

func TestVoiceOnOtherRobotIsNotClaimed(t *testing.T) {
	r := newRig(t, monMorning, "00112233", "8899aabb")
	r.start()
	r.add(weekdayAlarm("Work", "06:45", "00112233"))
	r.settle(31*time.Second, time.Second)
	waitFor(t, "ring", func() bool { return r.prov.ringCount() >= 1 })
	if _, handled := r.eng.HandleVoice("8899aabb", "stop"); handled {
		t.Error("a robot with nothing ringing must not claim 'stop'")
	}
	if _, handled := r.eng.HandleVoice("vic:00112233", "stop"); !handled {
		t.Error("the ringing robot (with its vic: prefix) must claim 'stop'")
	}
	_ = context.Background()
}

func TestVoiceSetWarnsAboutQuietMode(t *testing.T) {
	now := time.Date(2026, 12, 7, 13, 0, 0, 0, time.UTC)
	r := voiceRig(t, now)
	r.prov.quiet["00112233"] = true
	reply, _ := r.eng.HandleVoice("00112233", "set an alarm for nine a m")
	if !strings.Contains(reply, "Quiet mode is on") {
		t.Errorf("reply %q", reply)
	}
}
