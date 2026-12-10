package alarms

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

type voiceKind int

const (
	vkNone voiceKind = iota
	vkSet
	vkList
	vkCancel
	vkStop
	vkSnooze
	vkSkip
	vkPause
	vkResume
	vkDisableAll
	vkEnableAll
	vkEnableOne
)

// voiceIntent is the pure classification of one utterance.
type voiceIntent struct {
	kind    voiceKind
	clock   *SpokenTime
	rel     time.Duration
	days    DaySpec
	name    string
	minutes int
	all     bool
	part    string // "am" or "pm" from morning / afternoon / evening / tonight / night
	wake    bool   // "wake me up ...": an unmarked 5-11 means the coming morning
}

var (
	alarmWordRE    = regexp.MustCompile(`\balarms?\b`)
	foreignAlarmRE = regexp.MustCompile(`\b(house|home|smoke|fire|security|car|burglar|door|window|carbon monoxide|panic|motion) alarms?\b|\balarm (system|panel|code|company)\b`)
	alarmClockRE   = regexp.MustCompile(`\balarm clock\b`)
	excludedRE     = regexp.MustCompile(`^(remind|add|how do|how to|dont|do not|never|who|why|define|tell me about|what is an? alarm|whats an? alarm|what is the alarm|whats the alarm)\b`)
	relClauseRE    = regexp.MustCompile(`\b(that |which )?i (have )?(set|made|created|put)\b`)
	snoozeMinRE    = regexp.MustCompile(`\b(\d{1,3}) ?(?:more )?(?:minutes?|mins?)\b`)
	hourSnoozeRE   = regexp.MustCompile(`\b(half an hour|an hour|one hour|1 hour|1 hours)\b`)
	fewMoreRE      = regexp.MustCompile(`\b(few|couple|some|little) more minutes?\b`)
	nameRE         = regexp.MustCompile(`\b(?:called|named|labeled|labelled) ([a-z0-9 ]{1,40}?)(?: (?:for|at|on|every|tomorrow|today|in)\b|$)`)
	setVerbRE      = regexp.MustCompile(`\b(set|create|make|add|new|schedule|start|need|want|put)\b`)
	cancelVerbRE   = regexp.MustCompile(`\b(cancel|delete|remove|clear|disable|get rid of|kill|stop)\b`)
	turnVerbRE     = regexp.MustCompile(`\b(turn|switch|shut)\b`)
	offWordRE      = regexp.MustCompile(`\boff\b`)
	onWordRE       = regexp.MustCompile(`\b(turn|switch) (it |my |the |this |that )?on\b|\benable\b`)
	questionRE     = regexp.MustCompile(`^(what|whats|which|when|how many|is|are|do|does|did|have|has|any|tell me|list|show|read|check)\b|\bdo i have\b|\bhave i got\b|\b(are|is|have) set\b`)
	pauseRE        = regexp.MustCompile(`\b(pause|mute|silence|hold|suspend)\b`)
	resumeRE       = regexp.MustCompile(`\b(resume|unpause|unmute|restore)\b`)
	enableRE       = regexp.MustCompile(`\b(enable|turn on|switch on)\b`)
)

// ringingAllowed are the only words that may appear in a stop request while an alarm is ringing: a
// short, filler-only sentence. Anything else ("turn off the lights") is not a stop request.
var ringingAllowed = map[string]bool{
	"stop": true, "off": true, "dismiss": true, "quiet": true, "enough": true, "awake": true, "up": true,
	"cancel": true, "silence": true, "mute": true, "shut": true, "hush": true, "it": true, "that": true,
	"this": true, "the": true, "alarm": true, "alarms": true, "noise": true, "sound": true, "ringing": true,
	"please": true, "now": true, "vector": true, "hey": true, "ok": true, "okay": true, "all": true,
	"right": true, "alright": true, "i": true, "im": true, "am": true, "turn": true, "be": true,
	"down": true, "thanks": true, "thank": true, "you": true, "got": true, "already": true, "yes": true,
	"yeah": true, "yep": true, "fine": true, "good": true, "morning": true, "my": true, "oh": true,
	"ugh": true, "alrighty": true,
}

var ringingStopWords = []string{"stop", "off", "dismiss", "quiet", "enough", "awake", "up", "cancel", "silence", "mute", "shut", "hush"}

const maxRingingWords = 8

func plainSpeech(text string) string {
	return strings.TrimSpace(strings.ReplaceAll(normalizeSpeech(text), "'", ""))
}

func stripFillers(s string) string {
	for _, f := range []string{"hey vector ", "okay vector ", "ok vector ", "please ", " please", " vector", "vector "} {
		s = strings.TrimPrefix(strings.ReplaceAll(s, f, " "), " ")
	}
	return strings.TrimSpace(strings.Join(strings.Fields(s), " "))
}

// classifyVoice looks at one transcript. active says an alarm is ringing or snoozed on the speaking
// robot, which is the only time bare phrases ("stop", "I'm up", "snooze") belong to this system.
func classifyVoice(text string, active bool) voiceIntent {
	n := stripFillers(plainSpeech(text))
	if n == "" {
		return voiceIntent{}
	}
	if active {
		if in, ok := classifyWhileRinging(n); ok {
			return in
		}
	}
	if excludedRE.MatchString(n) {
		return voiceIntent{}
	}
	if !alarmWordRE.MatchString(n) && !strings.Contains(n, "wake me") {
		return voiceIntent{}
	}
	return classifyAlarmTalk(n)
}

// classifyWhileRinging reads the short utterances people use to silence a ringing alarm.
func classifyWhileRinging(n string) (voiceIntent, bool) {
	if strings.Contains(n, "timer") {
		return voiceIntent{}, false
	}
	if m, ok := snoozeRequest(n); ok {
		return voiceIntent{kind: vkSnooze, minutes: m}, true
	}
	words := strings.Fields(n)
	if len(words) == 0 || len(words) > maxRingingWords {
		return voiceIntent{}, false
	}
	hasStop := false
	for _, w := range words {
		if !ringingAllowed[w] {
			return voiceIntent{}, false
		}
		for _, s := range ringingStopWords {
			if w == s {
				hasStop = true
			}
		}
	}
	return voiceIntent{kind: vkStop}, hasStop
}

// snoozeRequest returns the requested minutes (0 = the alarm's own setting).
func snoozeRequest(n string) (int, bool) {
	if strings.Contains(n, "timer") {
		return 0, false
	}
	more := strings.Contains(n, "more minute") || strings.Contains(n, "more min")
	few := fewMoreRE.MatchString(n)
	if !strings.Contains(n, "snooze") && !more && !few {
		return 0, false
	}
	if m := snoozeMinRE.FindStringSubmatch(n); m != nil {
		return atoiSafe(m[1]), true
	}
	if h := hourSnoozeRE.FindString(n); h != "" {
		if h == "half an hour" {
			return 30, true
		}
		return 60, true
	}
	return 0, true
}

func isCancelTalk(n string) bool {
	return cancelVerbRE.MatchString(n) || (turnVerbRE.MatchString(n) && offWordRE.MatchString(n))
}

func classifyAlarmTalk(n string) voiceIntent {
	hasAlarm := alarmWordRE.MatchString(n)
	if strings.Contains(n, "timer") && !hasAlarm {
		return voiceIntent{}
	}
	n = relClauseRE.ReplaceAllString(n, " ")
	if alarmClockRE.MatchString(n) {
		// "set an alarm clock for seven" is an alarm; "what is an alarm clock" is not.
		if !setVerbRE.MatchString(n) || !hasTimeOrRelative(n) {
			return voiceIntent{}
		}
		n = alarmClockRE.ReplaceAllString(n, "alarm")
	}
	if foreignAlarmRE.MatchString(n) {
		return voiceIntent{}
	}
	if m, ok := snoozeRequest(n); ok {
		return voiceIntent{kind: vkSnooze, minutes: m}
	}
	all := strings.Contains(n, " all ") || strings.HasPrefix(n, "all ") || strings.HasSuffix(n, " all alarms") ||
		strings.Contains(n, "every alarm") || strings.Contains(n, "all of my")
	switch {
	case strings.Contains(n, "skip"):
		return voiceIntent{kind: vkSkip, days: ParseDays(n)}
	case all && pauseRE.MatchString(n):
		return voiceIntent{kind: vkPause, all: true}
	case all && resumeRE.MatchString(n):
		return voiceIntent{kind: vkResume, all: true}
	case all && isCancelTalk(n):
		return voiceIntent{kind: vkDisableAll, all: true}
	case all && enableRE.MatchString(n):
		return voiceIntent{kind: vkEnableAll, all: true}
	case onWordRE.MatchString(n) && !isCancelTalk(n):
		return voiceIntent{kind: vkEnableOne}
	case isCancelTalk(n):
		return buildCancelIntent(n)
	case questionRE.MatchString(n):
		return voiceIntent{kind: vkList}
	case wantsSet(n):
		return buildSetIntent(n)
	}
	return voiceIntent{}
}

func hasTimeOrRelative(n string) bool {
	if _, ok := ParseRelative(n); ok {
		return true
	}
	_, ok := ParseClockTime(n)
	return ok
}

func buildCancelIntent(n string) voiceIntent {
	in := voiceIntent{kind: vkCancel, days: ParseDays(n)}
	if t, ok := ParseClockTime(n); ok {
		in.clock = &t
	}
	return in
}

func wantsSet(n string) bool {
	if setVerbRE.MatchString(n) || strings.Contains(n, "wake me") || strings.Contains(n, "wake up") {
		return true
	}
	return hasTimeOrRelative(n) && strings.Contains(n, "alarm for ")
}

func buildSetIntent(n string) voiceIntent {
	in := voiceIntent{kind: vkSet, days: ParseDays(n), part: PartOfDay(n), wake: strings.Contains(n, "wake me")}
	if m := nameRE.FindStringSubmatch(n); m != nil {
		in.name = strings.TrimSpace(m[1])
	}
	if rel, ok := ParseRelative(n); ok {
		in.rel = rel
		return in
	}
	if t, ok := ParseClockTime(n); ok {
		in.clock = &t
	}
	return in
}

// HandleVoice runs one utterance from the robot esn. handled=false means the utterance is not an
// alarm matter and the rest of the pipeline should see it.
func (e *Engine) HandleVoice(esn, text string) (reply string, handled bool) {
	esn, err := NormalizeESN(esn)
	if err != nil {
		return "", false
	}
	active := e.Active(esn)
	in := classifyVoice(text, active)
	if in.kind == vkNone {
		return "", false
	}
	if in.kind == vkCancel && active && e.cancelMeansStop(esn, in) {
		in.kind = vkStop
	}
	now := e.clock.Now()
	loc := e.DefaultLocation()
	switch in.kind {
	case vkStop:
		return e.voiceStop(esn, active), true
	case vkSnooze:
		return e.voiceSnooze(esn, in.minutes, active), true
	case vkSet:
		return e.voiceSet(esn, in, now, loc), true
	case vkList:
		return e.voiceList(esn, now, loc), true
	case vkCancel:
		return e.voiceCancel(esn, in, now, loc), true
	case vkSkip:
		return e.voiceSkip(esn, in, now, loc), true
	case vkEnableOne:
		return e.voiceEnableOne(esn), true
	default:
		return e.voiceBulk(esn, in.kind), true
	}
}

// cancelMeansStop: while an alarm rings on this robot, "cancel" with no day, or with a time that
// names the ringing alarm, silences it. It does not switch the alarm off for every future day.
func (e *Engine) cancelMeansStop(esn string, in voiceIntent) bool {
	if in.days.Relative != "" || in.days.Weekday != "" {
		return false
	}
	if in.clock == nil {
		return true
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.sessions {
		if s.snap.Robot == esn && !s.snap.Test && alarmHasClock(s.alarm, *in.clock) {
			return true
		}
	}
	return false
}

func (e *Engine) voiceStop(esn string, active bool) string {
	if !active {
		return "Nothing is ringing."
	}
	e.Dismiss(Selector{ESN: esn})
	e.waitCycleEnd(esn, cycleEndWait)
	return "Okay. Alarm off."
}

func (e *Engine) voiceSnooze(esn string, minutes int, active bool) string {
	if !active {
		return "Nothing is ringing."
	}
	res := e.Snooze(Selector{ESN: esn}, minutes)
	if res.Snoozed > 0 {
		e.waitCycleEnd(esn, cycleEndWait)
	}
	switch {
	case res.Snoozed > 0:
		return fmt.Sprintf("Snoozed for %d %s.", res.Minutes, plural(res.Minutes, "minute"))
	case res.Refused > 0:
		return "I can't snooze that: " + res.Reason + ". Say stop to turn it off."
	}
	return "That alarm is already snoozed."
}

func plural(n int, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}

// describeWhen renders a fire time the way it would be said aloud.
func describeWhen(at, now time.Time, loc *time.Location) string {
	t, n := at.In(loc), now.In(loc)
	clock := t.Format("3:04 PM")
	days := int(time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC).Sub(
		time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)).Hours() / 24)
	switch {
	case days <= 0:
		return clock + " today"
	case days == 1:
		return clock + " tomorrow"
	case days < 7:
		return clock + " on " + t.Weekday().String()
	}
	return clock + " on " + t.Format("January 2")
}

// alarmsFor lists the alarms that belong to a robot: ones that name it, or name none (every robot).
func (e *Engine) alarmsFor(esn string, enabled bool) []Alarm {
	var out []Alarm
	for _, a := range e.store.Alarms() {
		if a.Enabled != enabled {
			continue
		}
		if len(a.Robots) == 0 {
			out = append(out, a)
			continue
		}
		for _, r := range a.Robots {
			if r == esn {
				out = append(out, a)
				break
			}
		}
	}
	return out
}

func (e *Engine) voiceList(esn string, now time.Time, loc *time.Location) string {
	type nf struct {
		a  Alarm
		at time.Time
	}
	var list []nf
	for _, a := range e.alarmsFor(esn, true) {
		if f, ok := a.NextFire(now, loc); ok {
			list = append(list, nf{a, f.At})
		}
	}
	if len(list) == 0 {
		return "You have no alarms set."
	}
	for i := 1; i < len(list); i++ { // insertion sort: at most maxAlarms entries
		for j := i; j > 0 && list[j].at.Before(list[j-1].at); j-- {
			list[j], list[j-1] = list[j-1], list[j]
		}
	}
	parts := make([]string, 0, 3)
	for i, x := range list {
		if i == 3 {
			break
		}
		parts = append(parts, x.a.Name+" at "+describeWhen(x.at, now, loc))
	}
	lead := fmt.Sprintf("You have %d %s. Next: ", len(list), plural(len(list), "alarm"))
	return lead + strings.Join(parts, ". Then: ") + "."
}

func (e *Engine) voiceBulk(esn string, kind voiceKind) string {
	set := e.store.Settings()
	switch kind {
	case vkPause:
		set.Paused = true
		if _, err := e.store.SetSettings(set); err != nil {
			return "I could not pause the alarms."
		}
		e.Dismiss(Selector{})
		e.Wake()
		return "All alarms are paused."
	case vkResume:
		set.Paused = false
		if _, err := e.store.SetSettings(set); err != nil {
			return "I could not resume the alarms."
		}
		e.Wake()
		return "Alarms are back on."
	}
	return e.voiceToggleAll(esn, kind == vkEnableAll)
}

// voiceToggleAll switches off (or back on) this robot's alarms. A bulk switch-off tags what it turned
// off, and "turn on all" restores only those, so an alarm parked on purpose stays parked.
func (e *Engine) voiceToggleAll(esn string, enable bool) string {
	n := 0
	now := e.clock.Now()
	batch := "voice-" + now.UTC().Format("20060102T150405")
	for _, a := range e.alarmsFor(esn, !enable) {
		if enable && a.DisabledBy == "" {
			continue
		}
		a.Enabled = enable
		a.DisabledBy = ""
		if !enable {
			a.DisabledBy = batch
		}
		if _, err := e.store.Put(a, now); err == nil {
			n++
		}
	}
	if !enable {
		e.Dismiss(Selector{ESN: esn})
	}
	e.Wake()
	verb := "turned off"
	if enable {
		verb = "turned back on"
	}
	if n == 0 {
		return "There was nothing to change."
	}
	return fmt.Sprintf("I %s %d %s.", verb, n, plural(n, "alarm"))
}

func (e *Engine) voiceEnableOne(esn string) string {
	off := e.alarmsFor(esn, false)
	switch len(off) {
	case 0:
		return "You have no alarms that are switched off."
	case 1:
		a := off[0]
		a.Enabled, a.DisabledBy = true, ""
		if _, err := e.store.Put(a, e.clock.Now()); err != nil {
			return "I could not turn that alarm on."
		}
		e.Wake()
		return "Turned on " + a.Name + "."
	}
	return fmt.Sprintf("You have %d alarms that are switched off. Use the web page to choose one.", len(off))
}

// voiceCancel switches ONE alarm off by its time, never guesses, and never touches another robot's.
func (e *Engine) voiceCancel(esn string, in voiceIntent, now time.Time, loc *time.Location) string {
	mine := e.alarmsFor(esn, true)
	if in.days.Relative != "" || in.days.Weekday != "" {
		return e.voiceSkipDay(in, mine, now, loc)
	}
	if in.clock == nil {
		return askWhichAlarm(mine)
	}
	var hit []Alarm
	for _, a := range mine {
		if alarmHasClock(a, *in.clock) {
			hit = append(hit, a)
		}
	}
	switch len(hit) {
	case 0:
		return "I could not find an alarm at that time."
	case 1:
		return e.retireByVoice(hit[0], now, clockWords(*in.clock))
	}
	names := make([]string, len(hit))
	for i, a := range hit {
		names[i] = a.Name
	}
	return fmt.Sprintf("That matches %d alarms: %s. Use the web page to switch off just one.", len(hit), strings.Join(names, ", "))
}

func askWhichAlarm(mine []Alarm) string {
	switch len(mine) {
	case 0:
		return "You have no alarms."
	case 1:
		return fmt.Sprintf("Your alarm %s is set. Say cancel the alarm with its time to switch it off.", mine[0].Name)
	}
	return fmt.Sprintf("You have %d alarms. Say cancel the seven thirty alarm, or cancel all alarms.", len(mine))
}

// retireByVoice stops the alarm if it is ringing, then removes a voice-made one-off or switches
// anything else off. The reply says when that means "off for every future day".
func (e *Engine) retireByVoice(a Alarm, now time.Time, when string) string {
	if err := e.retire(a, now); err != nil {
		return "I could not cancel that alarm."
	}
	e.Wake()
	if pureOneOff(a) {
		return fmt.Sprintf("Canceled the %s alarm.", when)
	}
	return fmt.Sprintf("Switched off %s. It stays off on every day until you turn it back on.", a.Name)
}

func pureOneOff(a Alarm) bool {
	for _, r := range a.Rules {
		if r.Date == "" {
			return false
		}
	}
	return len(a.Rules) > 0
}

// retire stops the alarm, then deletes a voice-made one-off or switches anything else off (it can be
// turned back on).
func (e *Engine) retire(a Alarm, now time.Time) error {
	e.Dismiss(Selector{AlarmID: a.ID})
	if a.AutoDelete && pureOneOff(a) {
		return e.store.Delete(a.ID)
	}
	a.Enabled = false
	_, err := e.store.Put(a, now)
	return err
}

func alarmHasClock(a Alarm, t SpokenTime) bool {
	for _, r := range a.Rules {
		h, m, err := parseHM(r.Time)
		if err != nil || m != t.Minute {
			continue
		}
		if t.Is24 && h == t.Hour {
			return true
		}
		if !t.Is24 && h%12 == t.Hour%12 {
			return true
		}
	}
	return false
}

func clockWords(t SpokenTime) string {
	h := t.Hour
	if !t.Is24 {
		return fmt.Sprintf("%d:%02d", h, t.Minute)
	}
	return time.Date(2000, 1, 1, h, t.Minute, 0, 0, time.UTC).Format("3:04 PM")
}

// targetDate resolves "today", "tomorrow" or a weekday name to a local calendar date.
func targetDate(d DaySpec, now time.Time, loc *time.Location) (string, string) {
	n := now.In(loc)
	switch {
	case d.Relative == "today":
		return n.Format(dateLayout), "today"
	case d.Relative == "tomorrow":
		return n.AddDate(0, 0, 1).Format(dateLayout), "tomorrow"
	case d.Weekday != "":
		for i := range 8 {
			c := n.AddDate(0, 0, i)
			if c.Weekday() == weekdayOf[d.Weekday] {
				return c.Format(dateLayout), "on " + c.Weekday().String()
			}
		}
	}
	return "", ""
}

// voiceSkipDay skips the occurrences that fall on one named day, instead of switching a repeating
// alarm off for every day.
func (e *Engine) voiceSkipDay(in voiceIntent, mine []Alarm, now time.Time, loc *time.Location) string {
	date, words := targetDate(in.days, now, loc)
	if date == "" {
		return "I could not work out which day you mean."
	}
	skipped := 0
	for _, a := range mine {
		if in.clock != nil && !alarmHasClock(a, *in.clock) {
			continue
		}
		if e.skipOnDate(a, date, now) {
			skipped++
		}
	}
	if skipped == 0 {
		return "You have no alarm " + words + "."
	}
	e.Wake()
	return fmt.Sprintf("Skipping %d %s %s.", skipped, plural(skipped, "alarm"), words)
}

// skipOnDate adds date to a's skip list when the alarm would ring that day; a one-off on that date is
// cancelled instead. It reports whether anything changed.
func (e *Engine) skipOnDate(a Alarm, date string, now time.Time) bool {
	loc := a.Location(e.DefaultLocation())
	day, err := time.ParseInLocation(dateLayout, date, loc)
	if err != nil {
		return false
	}
	hit := false
	for _, f := range a.Candidates(day.Add(-time.Nanosecond), day.AddDate(0, 0, 1), loc) {
		if f.Date == date && !f.Skipped {
			hit = true
		}
	}
	if !hit {
		return false
	}
	if pureOneOff(a) {
		return e.retire(a, now) == nil
	}
	a.SkipDates = append(a.SkipDates, date)
	_, perr := e.store.Put(a, now)
	return perr == nil
}

func (e *Engine) voiceSkip(esn string, in voiceIntent, now time.Time, loc *time.Location) string {
	if in.days.Relative != "" || in.days.Weekday != "" {
		return e.voiceSkipDay(in, e.alarmsFor(esn, true), now, loc)
	}
	var best Alarm
	var bestFire Fire
	found := false
	for _, a := range e.alarmsFor(esn, true) {
		if f, ok := a.NextFire(now, loc); ok && (!found || f.At.Before(bestFire.At)) {
			best, bestFire, found = a, f, true
		}
	}
	if !found {
		return "You have no upcoming alarm to skip."
	}
	if _, err := e.SkipNext(best.ID, now); err != nil {
		return "I could not skip that alarm."
	}
	return fmt.Sprintf("Skipping %s at %s.", best.Name, describeWhen(bestFire.At, now, loc))
}

// SkipNext adds the next occurrence's date to the alarm's skip list and returns that date.
func (e *Engine) SkipNext(id string, now time.Time) (string, error) {
	a, ok := e.store.Get(id)
	if !ok {
		return "", ErrNotFound
	}
	f, ok := a.NextFire(now, a.Location(e.DefaultLocation()))
	if !ok {
		return "", fmt.Errorf("%s has no upcoming occurrence", a.Name)
	}
	a.SkipDates = append(a.SkipDates, f.Date)
	if _, err := e.store.Put(a, now); err != nil {
		return "", err
	}
	e.Wake()
	return f.Date, nil
}
