package wirepod_ttr

import (
	"regexp"
	"strings"
	"time"
	"unicode"
)

// weatherLocation extracts the named place without interpreting spaces inside its name.
// Time phrases are removed only at the end, so a city name containing a time word
// is not truncated. An empty value means the configured location should be used.
func weatherLocation(speech, locationMarker string, timePhrases []string) string {
	if strings.TrimSpace(locationMarker) == "" {
		return ""
	}
	marker := regexp.MustCompile("(?i)" + regexp.QuoteMeta(locationMarker))
	at := marker.FindStringIndex(speech)
	if at == nil {
		return ""
	}
	place := strings.TrimSpace(speech[at[1]:])
	place = strings.TrimRightFunc(place, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsPunct(r) })
	for _, phrase := range timePhrases {
		phrase = strings.TrimSpace(phrase)
		if phrase == "" {
			continue
		}
		suffix := regexp.MustCompile("(?i)(?:^|\\s+)" + regexp.QuoteMeta(phrase) + "$")
		if pos := suffix.FindStringIndex(place); pos != nil {
			place = strings.TrimSpace(place[:pos[0]])
			break
		}
	}
	return strings.Join(strings.Fields(place), " ")
}

// weatherForecastHours keeps an explicit future day ahead of a time-of-day match.
// The caller supplies localized words in day-after, tomorrow, afternoon, tonight,
// forecast order. The existing wire-pod convention uses the pod's local clock.
func weatherForecastHours(speech string, phrases []string, now time.Time) int {
	if len(phrases) != 5 {
		return 0
	}
	lower := strings.ToLower(speech)
	contains := func(s string) bool { return s != "" && strings.Contains(lower, strings.ToLower(s)) }
	hour := now.Hour()
	target := 9
	if contains(phrases[2]) {
		target = 14
	}
	if contains(phrases[0]) {
		return 48 - hour + target
	}
	if contains(phrases[1]) {
		return 24 - hour + target
	}
	if contains(phrases[2]) {
		if hour < 14 {
			return 14 - hour
		}
		return 0
	}
	if contains(phrases[3]) {
		if hour < 20 {
			return 20 - hour
		}
		return 0
	}
	if contains(phrases[4]) {
		return 24 - hour + 9
	}
	return 0
}
