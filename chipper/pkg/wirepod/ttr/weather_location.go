package wirepod_ttr

import (
	"regexp"
	"strings"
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
