package alarms

import (
	"fmt"
	"strings"
	"time"
)

// setResult is what a "set an alarm" utterance resolved to.
type setResult struct {
	rule   Rule
	spoken string
	refuse string // non-empty: the spoken refusal
	guess  string // "AM" or "PM" when the speaker gave neither and the hour had to be guessed
}

func (e *Engine) voiceSet(esn string, in voiceIntent, now time.Time, loc *time.Location) string {
	return e.voiceSetTarget(esn, in, voiceTarget{}, now, loc)
}

func (e *Engine) voiceSetTarget(esn string, in voiceIntent, target voiceTarget, now time.Time, loc *time.Location) string {
	res := resolveSpokenG(in, now, loc)
	if res.refuse != "" {
		return res.refuse
	}
	robots, prefix := []string{esn}, "Alarm set for "
	if target.allRobots {
		robots, prefix = []string{}, "Alarm set on all robots for "
	} else if len(target.esns) > 0 {
		robots, prefix = target.esns, "Alarm set on "+e.targetLabels(target.esns)+" for "
	}
	a := Alarm{
		Name: voiceAlarmName(in, res.rule), Enabled: true, Robots: robots,
		Rules: []Rule{res.rule}, AutoDelete: len(res.rule.Days) == 0,
	}
	if _, err := e.store.Put(a, now); err != nil {
		Logf("voice alarm not saved: %v", err)
		return "I could not save that alarm."
	}
	e.Wake()
	return e.buildVoiceSetReply(prefix+res.spoken+".", res.guess, e.targets(a))
}

func (e *Engine) buildVoiceSetReply(base, guess string, targets []string) string {
	reply := base
	if guess != "" {
		reply += " I guessed " + spellMeridiem(guess) + ". Say a m or p m to be exact."
	}
	if len(targets) == 1 && e.prov.Quiet(targets[0]) {
		reply += " Quiet mode is on, so it will not sound unless you turn that off."
	} else if len(targets) > 1 && anyQuiet(e.prov, targets) {
		reply += " At least one robot has quiet mode on."
	}
	if e.store.Settings().Paused {
		reply += " Alarms are paused right now."
	}
	return reply
}

func anyQuiet(prov Provider, esns []string) bool {
	for _, esn := range esns {
		if prov.Quiet(esn) {
			return true
		}
	}
	return false
}

func spellMeridiem(m string) string {
	if m == "AM" {
		return "A M"
	}
	return "P M"
}

func titleCase(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

func voiceAlarmName(in voiceIntent, r Rule) string {
	if in.name != "" {
		return titleCase(in.name)
	}
	return "Alarm " + r.Time
}

// resolveSpoken is resolveSpokenG without the guess note.
func resolveSpoken(in voiceIntent, now time.Time, loc *time.Location) (Rule, string, string) {
	r := resolveSpokenG(in, now, loc)
	return r.rule, r.spoken, r.refuse
}

// applyPart turns an unmarked 1-12 hour into a.m. or p.m. when the speaker said morning, afternoon,
// evening, tonight or night.
func applyPart(t SpokenTime, part string) SpokenTime {
	if t.Is24 || part == "" {
		return t
	}
	h := t.Hour % 12
	if part == "pm" {
		h += 12
	}
	return SpokenTime{Hour: h, Minute: t.Minute, Meridiem: part, Is24: true}
}

// resolveSpokenG turns a set-intent into a rule plus the words to say back.
func resolveSpokenG(in voiceIntent, now time.Time, loc *time.Location) setResult {
	n := now.In(loc)
	if in.rel > 0 {
		at := n.Add(in.rel).Truncate(time.Minute).Add(time.Minute)
		return setResult{rule: Rule{Date: at.Format(dateLayout), Time: at.Format("15:04")}, spoken: describeWhen(at, now, loc)}
	}
	if in.clock == nil {
		return setResult{refuse: "I did not catch a time. Try: set an alarm for seven thirty a m."}
	}
	t := applyPart(*in.clock, in.part)
	switch {
	case len(in.days.Days) > 0:
		h := repeatHour(t)
		r := Rule{Days: in.days.Days, Time: fmt.Sprintf("%02d:%02d", h, t.Minute)}
		return setResult{rule: r, spoken: clockWords(SpokenTime{Hour: h, Minute: t.Minute, Is24: true}) + " " + daysWords(in.days.Days)}
	case in.days.Weekday != "":
		return oneOffOnWeekday(t, in.days.Weekday, n, loc)
	}
	return oneOffNext(t, in.days.Relative, in.wake, n, loc)
}

// repeatHour resolves an unmarked hour for a repeating alarm: mornings win ("weekdays at six").
func repeatHour(t SpokenTime) int {
	if t.Is24 {
		return t.Hour
	}
	if t.Hour == 12 {
		return 12
	}
	return t.Hour % 12
}

func daysWords(days []string) string {
	switch strings.Join(days, ",") {
	case "mon,tue,wed,thu,fri":
		return "every weekday"
	case "sat,sun":
		return "every weekend"
	case strings.Join(weekOrder, ","):
		return "every day"
	}
	names := make([]string, len(days))
	for i, d := range days {
		names[i] = weekdayOf[d].String()
	}
	return "every " + strings.Join(names, " and ")
}

func clockOn(day time.Time, h, m int, loc *time.Location) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, loc)
}

// candidateHours lists the 24-hour hours an unmarked clock hour could mean. guessed is true when both
// a.m. and p.m. were possible and the earliest will be chosen.
func candidateHours(t SpokenTime, relative string, wake bool) ([]int, bool) {
	if t.Is24 {
		return []int{t.Hour}, false
	}
	h12 := t.Hour % 12
	switch {
	case t.Hour == 12 && (relative == "tomorrow" || wake):
		return []int{12}, false
	case relative == "tomorrow", wake && t.Hour >= 5 && t.Hour <= 11:
		return []int{h12}, false
	}
	return []int{h12, h12 + 12}, true
}

func oneOffNext(t SpokenTime, relative string, wake bool, n time.Time, loc *time.Location) setResult {
	hours, guessed := candidateHours(t, relative, wake)
	base := n
	if relative == "tomorrow" {
		base = n.AddDate(0, 0, 1)
	}
	var best time.Time
	for _, h := range hours {
		for d := range 2 {
			c := clockOn(base.AddDate(0, 0, d), h, t.Minute, loc)
			if c.After(n) && (best.IsZero() || c.Before(best)) {
				best = c
			}
		}
	}
	if best.IsZero() {
		return setResult{refuse: "I could not work out when that is."}
	}
	if relative == "today" && best.Format(dateLayout) != n.Format(dateLayout) {
		return setResult{refuse: "That time has already passed today."}
	}
	res := setResult{rule: Rule{Date: best.Format(dateLayout), Time: best.Format("15:04")}, spoken: describeWhen(best, n, loc)}
	if guessed {
		res.guess = best.Format("PM")
	}
	return res
}

func oneOffOnWeekday(t SpokenTime, day string, n time.Time, loc *time.Location) setResult {
	h := repeatHour(t)
	for d := range 8 {
		c := clockOn(n.AddDate(0, 0, d), h, t.Minute, loc)
		if c.Weekday() == weekdayOf[day] && c.After(n) {
			return setResult{rule: Rule{Date: c.Format(dateLayout), Time: c.Format("15:04")}, spoken: describeWhen(c, n, loc)}
		}
	}
	return setResult{refuse: "I could not work out when that is."}
}
