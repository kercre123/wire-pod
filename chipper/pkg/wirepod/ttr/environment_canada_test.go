package wirepod_ttr

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestECWeatherCurrentForecastAndErrors(t *testing.T) {
	now := time.Date(2026, 12, 4, 22, 0, 0, 0, time.UTC)
	payload := `{"features":[{"id":"on-143","properties":{"name":{"en":"Toronto"},"currentConditions":{"condition":{"en":"Light Rain"},"temperature":{"value":{"en":7.1}},"timestamp":{"en":"2026-12-04T22:00:00Z"}},"hourlyForecastGroup":{"hourlyForecasts":[{"condition":{"en":"Snow"},"temperature":{"value":{"en":-3}},"timestamp":"2026-12-04T23:00:00Z"}]}}},{"id":"on-128","properties":{"name":{"en":"Toronto Island"}}}]}`
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name.en") == "" {
			t.Error("missing query")
		}
		if !strings.Contains(r.Header.Get("User-Agent"), "wire-pod") {
			t.Error("missing user agent")
		}
		fmt.Fprint(w, payload)
	}))
	defer s.Close()
	f, err := ecFetch(s.Client(), s.URL, "Toronto")
	if err != nil {
		t.Fatal(err)
	}
	got, err := ecWeatherFromFeature(f, "C", 0, now)
	if err != nil || got.Condition != "Rain" || got.Temperature != "7" || got.Forecast != "false" {
		t.Fatalf("current: %+v %v", got, err)
	}
	got, err = ecWeatherFromFeature(f, "F", 1, now)
	if err != nil || got.Condition != "Snow" || got.Temperature != "27" || got.Forecast != "true" {
		t.Fatalf("forecast: %+v %v", got, err)
	}
	if _, err = ecWeatherFromFeature(f, "C", 10, now); err == nil {
		t.Fatal("out-of-range forecast accepted")
	}
	if _, err = ecWeatherFromFeature(f, "C", 0, now.Add(4*time.Hour)); err == nil {
		t.Fatal("stale observation accepted")
	}
	if _, err = ecFetch(s.Client(), s.URL, "Ottawa"); err == nil {
		t.Fatal("nonexact city accepted")
	}
	if city := ecCity("Toronto, Ontario, Canada"); city != "Toronto" {
		t.Fatal(city)
	}
}
func TestECNoMadeUpConditions(t *testing.T) {
	for _, s := range []string{"", "Unknown", "Volcanic ash"} {
		if _, err := ecCondition(s); err == nil {
			t.Fatalf("condition %q accepted", s)
		}
	}
}

func TestECCityMultiword(t *testing.T) {
	for _, tc := range []struct{ in, want string }{{"New, Westminster", "New Westminster"}, {"Toronto, Ontario, Canada", "Toronto"}, {"Saint, John, NB", "Saint John"}} {
		if got := ecCity(tc.in); got != tc.want {
			t.Errorf("%q -> %q", tc.in, got)
		}
	}
}
