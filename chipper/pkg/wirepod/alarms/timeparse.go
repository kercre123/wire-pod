package alarms

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// This file turns what the speech recogniser hands back ("set an alarm for seven thirty a m
// tomorrow") into numbers. It is deliberately conservative: anything it does not recognise is
// reported as not-ok so the caller can ask again instead of guessing.

var numberWords = map[string]int{
	"zero": 0, "one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7,
	"eight": 8, "nine": 9, "ten": 10, "eleven": 11, "twelve": 12, "thirteen": 13, "fourteen": 14,
	"fifteen": 15, "sixteen": 16, "seventeen": 17, "eighteen": 18, "nineteen": 19,
}

var tensWords = map[string]int{
	"twenty": 20, "thirty": 30, "forty": 40, "fourty": 40, "fifty": 50, "sixty": 60,
	"seventy": 70, "eighty": 80, "ninety": 90,
}

var (
	punct        = regexp.MustCompile(`[^a-z0-9:' ]+`)
	spaces       = regexp.MustCompile(`\s+`)
	meridiemRE   = regexp.MustCompile(`\b([ap]) m\b`)
	hmColonRE    = regexp.MustCompile(`\b(\d{1,2}):(\d{2})(?: ?(am|pm))?\b`)
	hmSpaceRE    = regexp.MustCompile(`\b(\d{1,2}) (\d{2})(?: ?(am|pm))?\b`)
	hmMerRE      = regexp.MustCompile(`\b(\d{1,2}) ?(am|pm)\b`)
	pastToRE     = regexp.MustCompile(`\b(half|quarter|\d{1,2}) (past|after|to|till|before) (\d{1,2})(?: ?(am|pm))?\b`)
	oclockRE     = regexp.MustCompile(`\b(\d{1,2}) ?(?:o'?clock|oclock)(?: ?(am|pm))?\b`)
	bareHourRE   = regexp.MustCompile(`\b(?:for|at) (\d{1,2})\b(?: (\w+))?`)
	relRE        = regexp.MustCompile(`\b(?:in|for) (.+?)(?: from now)?$`)
	halfHoursRE  = regexp.MustCompile(`\b(\d+) and a half (hours?|hrs?)\b`)
	noonRE       = regexp.MustCompile(`\b(noon|midday)\b`)
	midnightRE   = regexp.MustCompile(`\bmidnight\b`)
	morningRE    = regexp.MustCompile(`\bmorning\b`)
	eveningRE    = regexp.MustCompile(`\b(afternoon|evening|tonight|night)\b`)
	durationUnit = regexp.MustCompile(`^(?:minutes?|mins?|hours?|hrs?|seconds?|secs?)$`)
	relGroupRE   = regexp.MustCompile(`^(?:(\d+)|half an|a half|an?|one) ?(hours?|minutes?|mins?|hrs?)?(?: ?and ?)?`)
)

// normalizeSpeech lower-cases, strips punctuation, joins spelled-out "a m"/"p m" and turns
// number words into digits ("seven thirty" -> "7 30", "oh five" -> "05").
func normalizeSpeech(s string) string {
	s = strings.ToLower(strings.ReplaceAll(s, "’", "'"))
	s = spaces.ReplaceAllString(punct.ReplaceAllString(s, " "), " ")
	s = strings.TrimSpace(s)
	s = meridiemRE.ReplaceAllString(s, "${1}m")
	return wordsToDigits(s)
}

func wordsToDigits(s string) string {
	toks := strings.Fields(s)
	out := make([]string, 0, len(toks))
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t == "oh" || t == "o" {
			if i+1 < len(toks) {
				if n, ok := numberWords[toks[i+1]]; ok && n >= 1 && n <= 9 {
					out = append(out, "0"+strconv.Itoa(n))
					i++
					continue
				}
			}
			out = append(out, t)
			continue
		}
		if n, ok := tensWords[t]; ok {
			if i+1 < len(toks) {
				if u, ok2 := numberWords[toks[i+1]]; ok2 && u >= 1 && u <= 9 {
					out = append(out, strconv.Itoa(n+u))
					i++
					continue
				}
			}
			out = append(out, strconv.Itoa(n))
			continue
		}
		if n, ok := numberWords[t]; ok {
			out = append(out, strconv.Itoa(n))
			continue
		}
		out = append(out, t)
	}
	return strings.Join(out, " ")
}

// SpokenTime is a clock time found in an utterance.
type SpokenTime struct {
	Hour, Minute int
	// Meridiem is "am", "pm" or "" when the speaker gave none and the hour is 1-12.
	Meridiem string
	// Is24 means the hour was unambiguous (0, 13-23, noon, midnight).
	Is24 bool
}

func atoiSafe(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return -1
	}
	return n
}

func mkTime(h, m int, mer string) (SpokenTime, bool) {
	if m < 0 || m > 59 || h < 0 || h > 23 {
		return SpokenTime{}, false
	}
	if mer != "" {
		if h < 1 || h > 12 {
			return SpokenTime{}, false
		}
		if mer == "pm" {
			h = h%12 + 12
		} else {
			h %= 12
		}
		return SpokenTime{Hour: h, Minute: m, Meridiem: mer, Is24: true}, true
	}
	if h == 0 || h > 12 {
		return SpokenTime{Hour: h, Minute: m, Is24: true}, true
	}
	return SpokenTime{Hour: h, Minute: m}, true
}

// ParseClockTime finds a clock time in a normalised utterance.
func ParseClockTime(n string) (SpokenTime, bool) {
	switch {
	case midnightRE.MatchString(n):
		return SpokenTime{Hour: 0, Is24: true}, true
	case noonRE.MatchString(n):
		return SpokenTime{Hour: 12, Is24: true}, true
	}
	if m := pastToRE.FindStringSubmatch(n); m != nil {
		return pastTo(m)
	}
	if m := hmColonRE.FindStringSubmatch(n); m != nil {
		return mkTime(atoiSafe(m[1]), atoiSafe(m[2]), m[3])
	}
	if m := hmSpaceRE.FindStringSubmatch(n); m != nil {
		if t, ok := mkTime(atoiSafe(m[1]), atoiSafe(m[2]), m[3]); ok {
			return t, true
		}
	}
	if m := hmMerRE.FindStringSubmatch(n); m != nil {
		return mkTime(atoiSafe(m[1]), 0, m[2])
	}
	if m := oclockRE.FindStringSubmatch(n); m != nil {
		return mkTime(atoiSafe(m[1]), 0, m[2])
	}
	return bareHour(n)
}

// bareHour reads "for seven" / "at 7" but never "for 10 minutes": a number followed by a unit of
// time is a duration, not a clock hour.
func bareHour(n string) (SpokenTime, bool) {
	for _, m := range bareHourRE.FindAllStringSubmatch(n, -1) {
		if durationUnit.MatchString(m[2]) {
			continue
		}
		return mkTime(atoiSafe(m[1]), 0, "")
	}
	return SpokenTime{}, false
}

// PartOfDay reads morning ("am"), afternoon/evening/tonight/night ("pm") or "" from an utterance.
func PartOfDay(n string) string {
	switch {
	case morningRE.MatchString(n):
		return "am"
	case eveningRE.MatchString(n):
		return "pm"
	}
	return ""
}

func pastTo(m []string) (SpokenTime, bool) {
	mins := 0
	switch m[1] {
	case "half":
		mins = 30
	case "quarter":
		mins = 15
	default:
		mins = atoiSafe(m[1])
	}
	hour := atoiSafe(m[3])
	if mins < 1 || mins > 59 || hour < 1 || hour > 12 {
		return SpokenTime{}, false
	}
	if m[2] == "to" || m[2] == "till" || m[2] == "before" {
		mins = 60 - mins
		hour--
		if hour == 0 {
			hour = 12
		}
	}
	return mkTime(hour, mins, m[4])
}

// ParseRelative reads "in 20 minutes", "in an hour and a half", "in half an hour".
func ParseRelative(n string) (time.Duration, bool) {
	n = halfHoursRE.ReplaceAllStringFunc(n, func(s string) string {
		g := halfHoursRE.FindStringSubmatch(s)
		return fmt.Sprintf("%d minutes", atoiSafe(g[1])*60+30)
	})
	m := relRE.FindStringSubmatch(n)
	if m == nil {
		return 0, false
	}
	rest := strings.TrimSpace(m[1])
	var total time.Duration
	groups := 0
	for rest != "" && groups < 4 {
		g := relGroupRE.FindStringSubmatchIndex(rest)
		if g == nil {
			break
		}
		d, ok := relGroupValue(rest, g)
		if !ok {
			break
		}
		total += d
		groups++
		rest = strings.TrimSpace(rest[g[1]:])
	}
	if groups == 0 || total <= 0 || total > 24*time.Hour {
		return 0, false
	}
	return total, true
}

// relGroupValue prices one match of relGroupRE. A bare "a half" after an hour means half of it.
func relGroupValue(s string, g []int) (time.Duration, bool) {
	whole := s[g[0]:g[1]]
	unit := ""
	if g[4] >= 0 {
		unit = s[g[4]:g[5]]
	}
	var qty float64
	switch {
	case g[2] >= 0:
		qty = float64(atoiSafe(s[g[2]:g[3]]))
	case strings.HasPrefix(whole, "half an"), strings.HasPrefix(whole, "a half"):
		qty = 0.5
	default:
		qty = 1
	}
	if qty < 0 {
		return 0, false
	}
	if unit == "" {
		if qty == 0.5 {
			return 30 * time.Minute, true // "a half" after an hour
		}
		return 0, false
	}
	if strings.HasPrefix(unit, "h") {
		return time.Duration(qty * float64(time.Hour)), true
	}
	return time.Duration(qty * float64(time.Minute)), true
}

// DaySpec is the "when" part of an utterance besides the clock time.
type DaySpec struct {
	Days     []string // repeating weekdays (mon..sun); empty for a one-off
	Relative string   // "today", "tomorrow" or "" for a one-off
	Weekday  string   // one-off on the next such weekday ("on friday")
}

var weekdayWords = []struct{ word, day string }{
	{"monday", "mon"}, {"tuesday", "tue"}, {"wednesday", "wed"}, {"thursday", "thu"},
	{"friday", "fri"}, {"saturday", "sat"}, {"sunday", "sun"},
}

// ParseDays reads weekday phrases. repeat words ("every", "weekdays", plural names) make it a
// repeating rule; a single named day with no repeat word is a one-off on its next occurrence.
func ParseDays(n string) DaySpec {
	var spec DaySpec
	switch {
	case strings.Contains(n, "weekday"), strings.Contains(n, "monday to friday"), strings.Contains(n, "monday through friday"):
		spec.Days = []string{"mon", "tue", "wed", "thu", "fri"}
		return spec
	case strings.Contains(n, "weekend"):
		spec.Days = []string{"sat", "sun"}
		return spec
	case strings.Contains(n, "every day"), strings.Contains(n, "everyday"), strings.Contains(n, "daily"), strings.Contains(n, "each day"):
		spec.Days = append([]string(nil), weekOrder...)
		return spec
	}
	repeat := strings.Contains(n, "every ") || strings.Contains(n, "each ")
	var named []string
	for _, w := range weekdayWords {
		plural := strings.Contains(n, w.word+"s")
		if strings.Contains(n, w.word) {
			named = append(named, w.day)
			repeat = repeat || plural
		}
	}
	switch {
	case len(named) > 0 && (repeat || len(named) > 1):
		spec.Days = named
	case len(named) == 1:
		spec.Weekday = named[0]
	case strings.Contains(n, "tomorrow"):
		spec.Relative = "tomorrow"
	case strings.Contains(n, "today") || strings.Contains(n, "tonight") || strings.Contains(n, "this morning") || strings.Contains(n, "this afternoon") || strings.Contains(n, "this evening"):
		spec.Relative = "today"
	}
	return spec
}
