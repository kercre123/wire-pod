package alarms

// Voice regression corpus: 252 utterances written by an independent reviewer (polyad voice lens,
// 2026-12-07) from what a household speaker means, before running anything, not from the parser. Each
// row is expected to resolve exactly as stated. The old parser got 54 of the 252 wrong (38 idle, 16
// ringing); this test fails on any mismatch.

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

type corpusCase struct {
	group string // N = must not claim, C = must claim, T = tricky
	say   string
	want  string // see outcome
}

var kindNames = map[voiceKind]string{vkNone: "none", vkSet: "set", vkList: "list", vkCancel: "cancel",
	vkStop: "stop", vkSnooze: "snooze", vkSkip: "skip", vkPause: "pause", vkResume: "resume",
	vkDisableAll: "disableall", vkEnableAll: "enableall", vkEnableOne: "enableone"}

// outcome renders what the code would do with nothing ringing (ringing=false) or while ringing.
func outcome(say string, ringing bool, now time.Time, loc *time.Location) string {
	in := classifyVoice(say, ringing)
	if in.kind == vkNone {
		return "none"
	}
	if in.kind == vkCancel && ringing && in.clock == nil && in.days.Relative == "" && in.days.Weekday == "" {
		in.kind = vkStop
	}
	switch in.kind {
	case vkSet:
		r, _, refuse := resolveSpoken(in, now, loc)
		if refuse != "" {
			return "set=REFUSE(" + refuse + ")"
		}
		s := "set="
		if len(r.Days) > 0 {
			s += strings.Join(r.Days, ",") + "@" + r.Time
		} else {
			s += r.Date + " " + r.Time
		}
		if in.name != "" {
			s += ";name=" + in.name
		}
		return s
	case vkCancel:
		if in.clock != nil {
			return fmt.Sprintf("cancel@%d:%02d", in.clock.Hour%12, in.clock.Minute)
		}
		return "cancel"
	case vkSnooze:
		if in.minutes > 0 {
			return fmt.Sprintf("snooze:%d", in.minutes)
		}
		return "snooze"
	}
	return kindNames[in.kind]
}

func matches(got, want string) bool {
	for _, w := range strings.Split(want, "|") {
		if w == got || (w == "set=any" && strings.HasPrefix(got, "set=")) || (w == "claimed" && got != "none") {
			return true
		}
	}
	return false
}

func runCorpus(t *testing.T, name string, cases []corpusCase, ringing bool) int {
	t.Helper()
	loc := mustLoc(t, "America/Toronto")
	now := time.Date(2026, 12, 7, 14, 0, 0, 0, loc) // Monday 2 PM
	bad := 0
	for _, c := range cases {
		if got := outcome(c.say, ringing, now, loc); !matches(got, c.want) {
			bad++
			t.Errorf("%s [%s] %q: want %s, got %s", name, c.group, c.say, c.want, got)
		}
	}
	t.Logf("%s: %d cases, %d misclassified", name, len(cases), bad)
	return len(cases)
}

func TestVoiceCorpus(t *testing.T) {
	total := runCorpus(t, "idle", idleCorpus, false) + runCorpus(t, "ringing", ringCorpus, true)
	if total != 252 {
		t.Fatalf("corpus has %d rows, expected 252: rows were lost", total)
	}
}

var idleCorpus = []corpusCase{
	// ---- N: must not be claimed (nothing ringing) ----
	{"N", "what time is it", "none"},
	{"N", "set a timer for ten minutes", "none"},
	{"N", "set a timer for five minutes", "none"},
	{"N", "set a timer for seven minutes", "none"},
	{"N", "start a timer for twenty minutes", "none"},
	{"N", "cancel the timer", "none"},
	{"N", "stop the timer", "none"},
	{"N", "how much time is left on the timer", "none"},
	{"N", "turn off the lights", "none"},
	{"N", "turn off the kitchen lights", "none"},
	{"N", "turn on the lights", "none"},
	{"N", "turn off the fan", "none"},
	{"N", "switch off the tv", "none"},
	{"N", "turn off do not disturb", "none"},
	{"N", "whats the weather tomorrow", "none"},
	{"N", "tell me a joke", "none"},
	{"N", "what is an alarm clock", "none"},
	{"N", "who invented the alarm clock", "none"},
	{"N", "the smoke alarm is going off", "none"},
	{"N", "is the house alarm armed", "none"},
	{"N", "arm the house alarm", "none"},
	{"N", "thats alarming", "none"},
	{"N", "what an alarming story", "none"},
	{"N", "tell me something alarming", "none"},
	{"N", "remind me to buy a new alarm clock", "none"},
	{"N", "i need a new alarm clock", "none"},
	{"N", "add alarm clock batteries to the shopping list", "none"},
	{"N", "remind me in ten minutes to turn off the alarm", "none"},
	{"N", "remind me at seven to turn off the alarm", "none"},
	{"N", "remind me at seven to check the alarm", "none"},
	{"N", "remind me to set an alarm", "none"},
	{"N", "wake up vector", "none"},
	{"N", "good morning", "none"},
	{"N", "go to sleep", "none"},
	{"N", "volume down", "none"},
	{"N", "play blackjack", "none"},
	{"N", "whats five minutes times three", "none"},
	{"N", "how many minutes until noon", "none"},
	{"N", "what time does the store close", "none"},
	{"N", "set the volume to five", "none"},
	{"N", "i set the table", "none"},
	{"N", "what did you do today", "none"},
	{"N", "come here", "none"},
	{"N", "take a picture", "none"},
	{"N", "how many days until christmas", "none"},
	{"N", "whats my schedule tomorrow", "none"},
	{"N", "when is sunrise", "none"},
	{"N", "list my reminders", "none"},
	{"N", "remind me to call mom at six", "none"},
	{"N", "remind me to take out the trash tomorrow at seven", "none"},
	{"N", "set the thermostat to seventy", "none"},
	{"N", "start the vacuum", "none"},
	{"N", "never mind", "none"},
	{"N", "what is the time in tokyo", "none"},
	{"N", "cancel", "none"},
	{"N", "stop", "none"},
	{"N", "quiet", "none"},
	{"N", "be quiet", "none"},
	{"N", "shut up", "none"},
	{"N", "enough", "none"},
	{"N", "im awake", "none"},
	{"N", "off", "none"},
	{"N", "snooze", "none"},
	{"N", "five more minutes", "none"},
	{"N", "give me five minutes to think", "none"},
	{"N", "the alarm went off this morning", "none"},
	{"N", "tell me about the alarm system in this house", "none"},
	{"N", "what does the snooze button do", "none"},
	{"N", "enough with the jokes", "none"},
	{"N", "schedule a meeting at three", "none"},
	{"N", "set a reminder for seven", "none"},
	{"N", "how long is a minute", "none"},
	{"N", "whats on my calendar for monday", "none"},
	{"N", "show me the weather", "none"},
	{"N", "what time do i have to leave", "none"},
	// ---- C: must be claimed, with the right outcome ----
	{"C", "set an alarm for seven thirty a m", "set=2026-12-08 07:30"},
	{"C", "set an alarm for seven a m", "set=2026-12-08 07:00"},
	{"C", "set an alarm for six forty five a m tomorrow", "set=2026-12-08 06:45"},
	{"C", "wake me up at six thirty a m", "set=2026-12-08 06:30"},
	{"C", "wake me up at seven tomorrow", "set=2026-12-08 07:00"},
	{"C", "set an alarm for ten p m", "set=2026-12-07 22:00"},
	{"C", "set an alarm for ten tonight", "set=2026-12-07 22:00"},
	{"C", "set an alarm for eight tonight", "set=2026-12-07 20:00"},
	{"C", "set an alarm for six in the evening", "set=2026-12-07 18:00"},
	{"C", "set an alarm for seven in the morning", "set=2026-12-08 07:00"},
	{"C", "set an alarm for nine thirty tonight", "set=2026-12-07 21:30"},
	{"C", "set an alarm for five p m", "set=2026-12-07 17:00"},
	{"C", "set an alarm for four", "set=2026-12-07 16:00"},
	{"C", "set an alarm for noon tomorrow", "set=2026-12-08 12:00"},
	{"C", "set an alarm for midnight", "set=2026-12-08 00:00"},
	{"C", "set an alarm in twenty minutes", "set=2026-12-07 14:20|set=2026-12-07 14:21"},
	{"C", "wake me up in an hour", "set=2026-12-07 15:00|set=2026-12-07 15:01"},
	{"C", "wake me up in eight hours", "set=2026-12-07 22:00|set=2026-12-07 22:01"},
	{"C", "set an alarm in half an hour", "set=2026-12-07 14:30|set=2026-12-07 14:31"},
	{"C", "set an alarm in an hour and a half", "set=2026-12-07 15:30|set=2026-12-07 15:31"},
	{"C", "set an alarm in forty five minutes", "set=2026-12-07 14:45|set=2026-12-07 14:46"},
	{"C", "set an alarm for quarter to seven a m", "set=2026-12-08 06:45"},
	{"C", "set an alarm for half past six a m", "set=2026-12-08 06:30"},
	{"C", "set an alarm for seven oh five a m", "set=2026-12-08 07:05"},
	{"C", "set an alarm for six o'clock a m", "set=2026-12-08 06:00"},
	{"C", "set an alarm for 7:30 am", "set=2026-12-08 07:30"},
	{"C", "alarm for seven thirty a m", "set=2026-12-08 07:30"},
	{"C", "set an alarm for seventeen thirty", "set=2026-12-07 17:30"},
	{"C", "set an alarm for every weekday at six a m", "set=mon,tue,wed,thu,fri@06:00"},
	{"C", "set an alarm for weekdays at six thirty", "set=mon,tue,wed,thu,fri@06:30"},
	{"C", "set an alarm every monday at seven", "set=mon@07:00"},
	{"C", "set an alarm for mondays and wednesdays at seven a m", "set=mon,wed@07:00"},
	{"C", "set an alarm every day at eight a m", "set=mon,tue,wed,thu,fri,sat,sun@08:00"},
	{"C", "set an alarm for every day at nine p m", "set=mon,tue,wed,thu,fri,sat,sun@21:00"},
	{"C", "set an alarm for friday at nine a m", "set=2026-12-11 09:00"},
	{"C", "set an alarm for friday at nine p m", "set=2026-12-11 21:00"},
	{"C", "set an alarm on sunday at ten a m", "set=2026-12-13 10:00"},
	{"C", "set an alarm for tomorrow at seven p m", "set=2026-12-08 19:00"},
	{"C", "set an alarm for tomorrow morning at six", "set=2026-12-08 06:00"},
	{"C", "set an alarm called gym for six a m", "set=2026-12-08 06:00;name=gym"},
	{"C", "set an alarm named medication for eight p m", "set=2026-12-07 20:00;name=medication"},
	{"C", "hey vector set an alarm for seven a m", "set=2026-12-08 07:00"},
	{"C", "vector wake me up at six a m", "set=2026-12-08 06:00"},
	{"C", "please set an alarm for six a m", "set=2026-12-08 06:00"},
	{"C", "can you set an alarm for six a m", "set=2026-12-08 06:00"},
	{"C", "i want an alarm at six a m", "set=2026-12-08 06:00"},
	{"C", "create an alarm for six fifteen a m", "set=2026-12-08 06:15"},
	{"C", "make an alarm for five a m", "set=2026-12-08 05:00"},
	{"C", "wake me at six a m", "set=2026-12-08 06:00"},
	{"C", "set my alarm for six a m", "set=2026-12-08 06:00"},
	{"C", "set alarm six a m", "set=2026-12-08 06:00"},
	{"C", "set an alarm for seven every weekday", "set=mon,tue,wed,thu,fri@07:00"},
	{"C", "what alarms do i have", "list"},
	{"C", "what alarms do i have set", "list"},
	{"C", "do i have any alarms", "list"},
	{"C", "list my alarms", "list"},
	{"C", "show my alarms", "list"},
	{"C", "when is my alarm", "list"},
	{"C", "when is my next alarm", "list"},
	{"C", "what time is my alarm", "list"},
	{"C", "how many alarms do i have", "list"},
	{"C", "tell me my alarms", "list"},
	{"C", "which alarms are on", "list"},
	{"C", "cancel my alarm", "cancel"},
	{"C", "cancel the alarm", "cancel"},
	{"C", "delete the alarm", "cancel"},
	{"C", "delete the seven thirty alarm", "cancel@7:30"},
	{"C", "cancel the alarm for seven a m", "cancel@7:00"},
	{"C", "remove the six a m alarm", "cancel@6:00"},
	{"C", "turn off my alarm", "cancel"},
	{"C", "get rid of the alarm", "cancel"},
	{"C", "clear my alarm", "cancel"},
	{"C", "cancel all alarms", "disableall"},
	{"C", "turn off all alarms", "disableall"},
	{"C", "delete all my alarms", "disableall"},
	{"C", "turn on all alarms", "enableall"},
	{"C", "enable all alarms", "enableall"},
	{"C", "pause all alarms", "pause"},
	{"C", "resume all alarms", "resume"},
	{"C", "mute all alarms", "pause"},
	{"C", "disable every alarm", "disableall"},
	{"C", "skip my next alarm", "skip"},
	// ---- T: tricky ----
	{"T", "set an alarm for ten minutes", "set=2026-12-07 14:10|set=2026-12-07 14:11"},
	{"T", "set an alarm for twenty minutes", "set=2026-12-07 14:20|set=2026-12-07 14:21"},
	{"T", "set an alarm for five minutes from now", "set=2026-12-07 14:05|set=2026-12-07 14:06"},
	{"T", "set an alarm for an hour from now", "set=2026-12-07 15:00|set=2026-12-07 15:01"},
	{"T", "set an alarm in two and a half hours", "set=2026-12-07 16:30|set=2026-12-07 16:31"},
	{"T", "set an alarm for six o clock in the morning", "set=2026-12-08 06:00"},
	{"T", "set a weekend alarm for nine", "set=sat,sun@09:00"},
	{"T", "set an alarm for seven a m called work", "set=2026-12-08 07:00;name=work"},
	{"T", "new alarm at seven a m", "set=2026-12-08 07:00"},
	{"T", "set an alarm at six thirty", "set=2026-12-07 18:30"},
	{"T", "what time is my alarm set for", "list"},
	{"T", "is my alarm set", "list"},
	{"T", "is my alarm set for seven", "list"},
	{"T", "are any alarms set", "list"},
	{"T", "when does my alarm start", "list"},
	{"T", "cancel the alarm i set for seven", "cancel@7:00"},
	{"T", "turn off the alarm i set for six thirty", "cancel@6:30"},
	{"T", "delete the alarm i made", "cancel"},
	{"T", "remove the alarm i set", "cancel"},
	{"T", "shut off my alarm", "cancel"},
	{"T", "turn off the alarm for tomorrow", "cancel"},
	{"T", "disable the morning alarm", "cancel"},
	{"T", "turn on my alarm", "claimed"},
	{"T", "skip tomorrows alarm", "skip"},
	{"T", "turn off all my alarms", "disableall"},
	{"T", "disable the security alarm", "none"},
	{"T", "set the house alarm", "none"},
	{"T", "turn off the house alarm", "none"},
	{"T", "how do i set an alarm on my phone", "none"},
	{"T", "dont set an alarm", "none"},
	{"T", "dont wake me up", "none"},
	{"T", "set an alarm for all hands at nine a m", "set=2026-12-08 09:00"},
	{"T", "set an alarm for seven a m and seven fifteen", "set=any"},
	{"T", "wake me up at seven thirty in the evening", "set=2026-12-07 19:30"},
	{"T", "set an alarm for nine tomorrow night", "set=2026-12-08 21:00"},
	{"T", "set an alarm for eleven tonight", "set=2026-12-07 23:00"},
	{"T", "set an alarm tonight at eleven", "set=2026-12-07 23:00"},
	{"T", "set an alarm for one thirty this afternoon", "set=2026-12-07 13:30|set=REFUSE(That time has already passed today.)"},
	{"T", "set an alarm for five this afternoon", "set=2026-12-07 17:00"},
	{"T", "stop my alarm", "cancel|claimed"},
	{"T", "snooze my alarm", "claimed"},
	{"T", "im up", "none"},
}

var ringCorpus = []corpusCase{
	{"C", "stop", "stop"},
	{"C", "stop it", "stop"},
	{"C", "stop the alarm", "stop"},
	{"C", "turn it off", "stop"},
	{"C", "turn off the alarm", "stop"},
	{"C", "alarm off", "stop"},
	{"C", "im up", "stop"},
	{"C", "i'm up", "stop"},
	{"C", "okay im up", "stop"},
	{"C", "im awake", "stop"},
	{"C", "shut up", "stop"},
	{"C", "be quiet", "stop"},
	{"C", "enough", "stop"},
	{"C", "dismiss", "stop"},
	{"C", "hey vector stop", "stop"},
	{"C", "cancel the alarm", "stop"},
	{"C", "turn the alarm off please", "stop"},
	{"C", "snooze", "snooze"},
	{"C", "snooze it", "snooze"},
	{"C", "snooze the alarm", "snooze"},
	{"C", "snooze for ten minutes", "snooze:10"},
	{"C", "five more minutes", "snooze:5"},
	{"C", "give me five more minutes", "snooze:5"},
	{"C", "ten more minutes", "snooze:10"},
	{"C", "snooze five minutes", "snooze:5"},
	{"T", "stop it vector", "stop"},
	{"T", "vector stop the alarm", "stop"},
	{"T", "stop the alarm now", "stop"},
	{"T", "please stop", "stop"},
	{"T", "stop stop", "stop"},
	{"T", "stop stop stop", "stop"},
	{"T", "okay okay im up", "stop"},
	{"T", "alright im up", "stop"},
	{"T", "shut it off", "stop"},
	{"T", "shut off the alarm", "stop"},
	{"T", "turn that off", "stop"},
	{"T", "turn it off vector", "stop"},
	{"T", "quiet please", "stop"},
	{"T", "im up im up", "stop"},
	{"T", "okay thank you", "stop|none"},
	{"T", "cancel", "stop"},
	{"T", "stop the music", "none|stop"},
	{"T", "snooze for half an hour", "snooze:30"},
	{"T", "give me a few more minutes", "snooze"},
	{"T", "just five more minutes", "snooze:5"},
	{"T", "let me sleep five more minutes", "snooze:5"},
	{"T", "snooze for nine minutes", "snooze:9"},
	{"T", "snooze for an hour", "snooze:60"},
	{"N", "what time is it", "none"},
	{"N", "set a timer for five more minutes", "none"},
	{"N", "turn off the lights", "none"},
	{"N", "what is the weather", "none"},
	{"N", "how many minutes until my bus", "none"},
}
