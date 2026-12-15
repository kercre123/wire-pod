package wirepod_ttr

import (
	"testing"
	"time"
)

func TestWeatherLocation(t *testing.T) {
	english := []string{"in the afternoon", "this afternoon", "tomorrow afternoon", "today", "day after tomorrow", "tomorrow", "tonight", "afternoon"}
	tests := []struct {
		name, speech, marker string
		phrases              []string
		want                 string
	}{
		{"ordinary city", "what's the weather like in Vancouver?", " in ", english, "Vancouver"},
		{"multiword city", "weather in New York tomorrow", " in ", english, "New York"},
		{"regional qualifier", "weather in London, Ontario tomorrow?", " in ", english, "London, Ontario"},
		{"day after tomorrow", "weather in St. Louis day after tomorrow", " in ", english, "St. Louis"},
		{"tomorrow afternoon", "weather in New York tomorrow afternoon", " in ", english, "New York"},
		{"this afternoon", "weather in Paris in the afternoon", " in ", english, "Paris"},
		{"today", "weather in London today", " in ", english, "London"},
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

func TestWeatherForecastHours(t *testing.T) {
	phrases := []string{"day after tomorrow", "tomorrow", "afternoon", "tonight", "forecast"}
	now := time.Date(2026, 12, 14, 10, 30, 0, 0, time.UTC)
	tests := []struct {
		speech string
		want   int
	}{
		{"weather now", 0},
		{"weather this afternoon", 4},
		{"weather tonight", 10},
		{"weather tomorrow", 23},
		{"weather tomorrow afternoon", 28},
		{"weather day after tomorrow afternoon", 52},
		{"weather forecast", 23},
	}
	for _, tt := range tests {
		t.Run(tt.speech, func(t *testing.T) {
			if got := weatherForecastHours(tt.speech, phrases, now); got != tt.want {
				t.Errorf("got %d, want %d", got, tt.want)
			}
		})
	}
}
