package wirepod_ttr

import "testing"

func TestWeatherLocation(t *testing.T) {
	english := []string{"day after tomorrow", "tomorrow", "tonight", "afternoon"}
	tests := []struct {
		name, speech, marker string
		phrases              []string
		want                 string
	}{
		{"ordinary city", "what's the weather like in Vancouver?", " in ", english, "Vancouver"},
		{"multiword city", "weather in New York tomorrow", " in ", english, "New York"},
		{"regional qualifier", "weather in London, Ontario tomorrow?", " in ", english, "London, Ontario"},
		{"day after tomorrow", "weather in St. Louis day after tomorrow", " in ", english, "St. Louis"},
		{"period before city", "tomorrow weather in San Francisco", " in ", english, "San Francisco"},
		{"city containing time word", "weather in Tomorrowland", " in ", english, "Tomorrowland"},
		{"marker case", "weather IN Vancouver", " in ", english, "Vancouver"},
		{"italian", "meteo a San Marino domani", " a ", []string{"dopodomani", "domani"}, "San Marino"},
		{"no city", "weather tomorrow", " in ", english, ""},
		{"empty city", "weather in ", " in ", english, ""},
		{"empty marker", "weather in London", "", english, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := weatherLocation(tt.speech, tt.marker, tt.phrases); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
