package alarms

import (
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	_ "time/tzdata" // the pod must not depend on a system zoneinfo to schedule correctly
	"unicode"
	"unicode/utf8"
)

const maxLocCache = 32

var (
	esnPattern  = regexp.MustCompile(`^[0-9a-f]{4,16}$`)
	idPattern   = regexp.MustCompile(`^[a-z0-9_]{1,48}$`)
	datePattern = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	tonePattern = regexp.MustCompile(`^(custom:)?[a-z0-9_-]{1,40}$`)

	locMu    sync.RWMutex
	locCache = map[string]*time.Location{}
)

var weekOrder = []string{"mon", "tue", "wed", "thu", "fri", "sat", "sun"}

var dayAliases = map[string]string{
	"mon": "mon", "monday": "mon", "tue": "tue", "tues": "tue", "tuesday": "tue",
	"wed": "wed", "wednesday": "wed", "thu": "thu", "thur": "thu", "thurs": "thu", "thursday": "thu",
	"fri": "fri", "friday": "fri", "sat": "sat", "saturday": "sat", "sun": "sun", "sunday": "sun",
}

var weekdayOf = map[string]time.Weekday{
	"sun": time.Sunday, "mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday,
	"thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday,
}

func cachedLocation(name string) (*time.Location, error) {
	locMu.RLock()
	loc, ok := locCache[name]
	locMu.RUnlock()
	if ok {
		return loc, nil
	}
	loaded, err := time.LoadLocation(name)
	if err != nil {
		return nil, err
	}
	locMu.Lock()
	if len(locCache) < maxLocCache {
		locCache[name] = loaded
	}
	locMu.Unlock()
	return loaded, nil
}

// NormalizeESN lower-cases a robot serial and strips the "vic:" device prefix. The empty string
// and anything that is not a plausible hex serial are rejected.
func NormalizeESN(s string) (string, error) {
	v := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(s)), "vic:")
	if !esnPattern.MatchString(v) {
		return "", fmt.Errorf("invalid robot serial %q", s)
	}
	return v, nil
}

func cleanText(s string, maxRunes int, field string) (string, error) {
	v := strings.TrimSpace(s)
	if utf8.RuneCountInString(v) > maxRunes {
		return "", fmt.Errorf("%s is longer than %d characters", field, maxRunes)
	}
	for _, r := range v {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("%s contains a control character", field)
		}
	}
	return v, nil
}

func normalizeDays(in []string) ([]string, error) {
	seen := map[string]bool{}
	for _, d := range in {
		canon, ok := dayAliases[strings.ToLower(strings.TrimSpace(d))]
		if !ok {
			return nil, fmt.Errorf("invalid day %q", d)
		}
		seen[canon] = true
	}
	out := make([]string, 0, len(seen))
	for _, d := range weekOrder {
		if seen[d] {
			out = append(out, d)
		}
	}
	return out, nil
}

func parseHM(s string) (int, int, error) {
	if len(s) != 5 || s[2] != ':' {
		return 0, 0, fmt.Errorf("time %q must be HH:MM", s)
	}
	for _, i := range [4]int{0, 1, 3, 4} {
		if s[i] < '0' || s[i] > '9' {
			return 0, 0, fmt.Errorf("time %q must be HH:MM", s)
		}
	}
	h := int(s[0]-'0')*10 + int(s[1]-'0')
	m := int(s[3]-'0')*10 + int(s[4]-'0')
	if h > 23 || m > 59 {
		return 0, 0, fmt.Errorf("time %q is out of range", s)
	}
	return h, m, nil
}

func normalizeRule(r Rule, idx int) (Rule, error) {
	var err error
	where := fmt.Sprintf("rule %d", idx+1)
	if _, _, err = parseHM(r.Time); err != nil {
		return r, fmt.Errorf("%s: %w", where, err)
	}
	if r.Days, err = normalizeDays(r.Days); err != nil {
		return r, fmt.Errorf("%s: %w", where, err)
	}
	if err = validateRuleDate(&r, where); err != nil {
		return r, err
	}
	if r.Robots, err = normalizeRobots(r.Robots); err != nil {
		return r, fmt.Errorf("%s: %w", where, err)
	}
	if r.Volume < 0 || r.Volume > 100 {
		return r, fmt.Errorf("%s: volume must be 0-100", where)
	}
	if r.Tone != "" && !tonePattern.MatchString(r.Tone) {
		return r, fmt.Errorf("%s: invalid tone id", where)
	}
	if r.Label, err = cleanText(r.Label, maxLabelRunes, where+" label"); err != nil {
		return r, err
	}
	if r.Message, err = cleanText(r.Message, maxMessageRunes, where+" message"); err != nil {
		return r, err
	}
	return r, nil
}

func validateRuleDate(r *Rule, where string) error {
	r.Date = strings.TrimSpace(r.Date)
	switch {
	case r.Date != "" && len(r.Days) > 0:
		return fmt.Errorf("%s: set days or a date, not both", where)
	case r.Date == "" && len(r.Days) == 0:
		return fmt.Errorf("%s: needs at least one day or a date", where)
	case r.Date != "":
		if !datePattern.MatchString(r.Date) {
			return fmt.Errorf("%s: date %q must be YYYY-MM-DD", where, r.Date)
		}
		if _, err := time.Parse(dateLayout, r.Date); err != nil {
			return fmt.Errorf("%s: date %q is not a calendar date", where, r.Date)
		}
	}
	return nil
}

func normalizeRobots(in []string) ([]string, error) {
	if len(in) > maxRobotsPerAlarm {
		return nil, fmt.Errorf("at most %d robots per alarm", maxRobotsPerAlarm)
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		esn, err := NormalizeESN(s)
		if err != nil {
			return nil, err
		}
		if !seen[esn] {
			seen[esn] = true
			out = append(out, esn)
		}
	}
	sort.Strings(out)
	return out, nil
}

func normalizeRobotVolumes(in map[string]int) (map[string]int, error) {
	if len(in) == 0 {
		return nil, nil
	}
	if len(in) > maxRobotsPerAlarm {
		return nil, fmt.Errorf("at most %d per-robot volume overrides", maxRobotsPerAlarm)
	}
	out := make(map[string]int, len(in))
	for k, v := range in {
		esn, err := NormalizeESN(k)
		if err != nil {
			return nil, err
		}
		if v == 0 {
			continue
		}
		if v < 1 || v > 100 {
			return nil, fmt.Errorf("robot %s volume must be 1-100", esn)
		}
		out[esn] = v
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func normalizeRobotNames(in map[string]string) (map[string]string, error) {
	if len(in) == 0 {
		return nil, nil
	}
	if len(in) > maxRobotsPerAlarm*2 {
		return nil, fmt.Errorf("at most %d robot nicknames", maxRobotsPerAlarm*2)
	}
	out := make(map[string]string, len(in))
	for k, v := range in {
		esn, err := NormalizeESN(k)
		if err != nil {
			return nil, err
		}
		clean, err := cleanText(v, maxRobotNameRunes, "robot name")
		if err != nil {
			return nil, err
		}
		if clean != "" {
			out[esn] = clean
		}
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func normalizeSkipDates(in []string) ([]string, error) {
	if len(in) > maxSkipDates {
		return nil, fmt.Errorf("at most %d skip dates", maxSkipDates)
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, d := range in {
		d = strings.TrimSpace(d)
		if !datePattern.MatchString(d) {
			return nil, fmt.Errorf("skip date %q must be YYYY-MM-DD", d)
		}
		if _, err := time.Parse(dateLayout, d); err != nil {
			return nil, fmt.Errorf("skip date %q is not a calendar date", d)
		}
		if !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	sort.Strings(out)
	return out, nil
}

func checkPolicies(a *Alarm) error {
	if a.Volume < 1 || a.Volume > 100 {
		return errors.New("volume must be 1-100")
	}
	if a.Ring.RepeatSec < minRepeatSec || a.Ring.RepeatSec > maxRepeatSec {
		return fmt.Errorf("ring repeat must be %d-%d seconds", minRepeatSec, maxRepeatSec)
	}
	if a.Ring.MaxSec < minRingMaxSec || a.Ring.MaxSec > maxRingMaxSec {
		return fmt.Errorf("ring duration must be %d-%d seconds", minRingMaxSec, maxRingMaxSec)
	}
	if a.Snooze.Minutes < 1 || a.Snooze.Minutes > maxSnoozeMin {
		return fmt.Errorf("snooze must be 1-%d minutes", maxSnoozeMin)
	}
	if a.Snooze.Max < 1 || a.Snooze.Max > maxSnoozeMax {
		return fmt.Errorf("snooze limit must be 1-%d", maxSnoozeMax)
	}
	if !tonePattern.MatchString(a.Tone) {
		return errors.New("invalid tone id")
	}
	return nil
}

// Normalize validates an alarm and returns the cleaned copy. Unset policy fields take defaults.
// It does not touch ID, CreatedAt or UpdatedAt.
func Normalize(in Alarm) (Alarm, error) {
	a := in
	a.applyDefaults()
	var err error
	if a.Name, err = cleanText(a.Name, maxNameRunes, "name"); err != nil {
		return a, err
	}
	if a.Name == "" {
		return a, errors.New("name is required")
	}
	if a.Message, err = cleanText(a.Message, maxMessageRunes, "message"); err != nil {
		return a, err
	}
	if err = checkPolicies(&a); err != nil {
		return a, err
	}
	if err = normalizeAlarmCollections(&a); err != nil {
		return a, err
	}
	a.Timezone = strings.TrimSpace(a.Timezone)
	if a.Timezone != "" {
		if _, err = cachedLocation(a.Timezone); err != nil {
			return a, fmt.Errorf("unknown timezone %q", a.Timezone)
		}
	}
	return a, nil
}

func normalizeAlarmCollections(a *Alarm) error {
	var err error
	if len(a.Rules) == 0 || len(a.Rules) > maxRulesPerAlarm {
		return fmt.Errorf("an alarm needs 1-%d rules", maxRulesPerAlarm)
	}
	rules := make([]Rule, len(a.Rules))
	for i, r := range a.Rules {
		if rules[i], err = normalizeRule(r, i); err != nil {
			return err
		}
	}
	a.Rules = rules
	if a.Robots, err = normalizeRobots(a.Robots); err != nil {
		return err
	}
	if a.RobotVolumes, err = normalizeRobotVolumes(a.RobotVolumes); err != nil {
		return err
	}
	if a.SkipDates, err = normalizeSkipDates(a.SkipDates); err != nil {
		return err
	}
	return nil
}

// NormalizeSettings validates pod-wide settings.
func NormalizeSettings(s Settings) (Settings, error) {
	var err error
	s.Timezone = strings.TrimSpace(s.Timezone)
	if s.Timezone != "" {
		if _, err = cachedLocation(s.Timezone); err != nil {
			return s, fmt.Errorf("unknown timezone %q", s.Timezone)
		}
	}
	if s.GraceSec == 0 {
		s.GraceSec = defaultGraceSec
	}
	if s.GraceSec < 0 || s.GraceSec > maxGraceSec {
		return s, fmt.Errorf("grace must be 0-%d seconds", maxGraceSec)
	}
	if s.PausedRobots, err = normalizeRobots(s.PausedRobots); err != nil {
		return s, err
	}
	if s.RobotNames, err = normalizeRobotNames(s.RobotNames); err != nil {
		return s, err
	}
	return s, nil
}
