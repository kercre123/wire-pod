package wirepod_ttr

// Environment and Climate Change Canada MSC GeoMet City Page Weather (experimental).
// Data: https://eccc-msc.github.io/open-data/msc-data/citypage-weather/
import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const ecProvider = "environment-canada"
const ecEndpoint = "https://api.weather.gc.ca/collections/citypageweather-realtime/items"
const ecCacheTTL = 5 * time.Minute

var ecHTTP = &http.Client{Timeout: 3 * time.Second}
var ecCache = struct {
	sync.Mutex
	entries map[string]ecCacheEntry
}{entries: make(map[string]ecCacheEntry)}

type ecCacheEntry struct {
	result ecFeature
	until  time.Time
}
type ecLang struct {
	En string `json:"en"`
}
type ecNumber struct {
	En *float64 `json:"en"`
}
type ecReading struct {
	Condition   ecLang `json:"condition"`
	Temperature struct {
		Value ecNumber `json:"value"`
	} `json:"temperature"`
}
type ecFeature struct {
	ID         string `json:"id"`
	Properties struct {
		Name    ecLang `json:"name"`
		Current struct {
			ecReading
			Timestamp ecLang `json:"timestamp"`
		} `json:"currentConditions"`
		Hourly struct {
			Forecasts []struct {
				ecReading
				Timestamp string `json:"timestamp"`
			} `json:"hourlyForecasts"`
		} `json:"hourlyForecastGroup"`
	} `json:"properties"`
}
type ecCollection struct {
	Features []ecFeature `json:"features"`
}
type ecAnswer struct{ Condition, Forecast, Timestamp, Location, Temperature, Unit string }

// Only exact city names are accepted; partial matches and duplicate names are not guessed.
func ecCity(location string) string {
	parts := strings.Split(location, ",")
	city := strings.TrimSpace(parts[0])
	provinces := map[string]bool{"ab": true, "alberta": true, "bc": true, "british columbia": true, "mb": true, "manitoba": true, "nb": true, "new brunswick": true, "nl": true, "newfoundland and labrador": true, "ns": true, "nova scotia": true, "nt": true, "northwest territories": true, "nu": true, "nunavut": true, "on": true, "ontario": true, "pe": true, "prince edward island": true, "qc": true, "quebec": true, "québec": true, "sk": true, "saskatchewan": true, "yt": true, "yukon": true, "canada": true}
	for _, part := range parts[1:] {
		part = strings.TrimSpace(part)
		if part == "" || provinces[strings.ToLower(part)] {
			break
		}
		city += " " + part
	}
	return strings.TrimSpace(city)
}

func ecCondition(s string) (string, error) {
	s = strings.ToLower(s)
	switch {
	case strings.Contains(s, "thunder"):
		return "Thunderstorms", nil
	case strings.Contains(s, "snow"), strings.Contains(s, "flurr"), strings.Contains(s, "ice pellet"), strings.Contains(s, "blizzard"):
		return "Snow", nil
	case strings.Contains(s, "rain"), strings.Contains(s, "shower"), strings.Contains(s, "drizzle"), strings.Contains(s, "freezing"):
		return "Rain", nil
	case strings.Contains(s, "fog"), strings.Contains(s, "mist"), strings.Contains(s, "haze"):
		return "Cloudy", nil
	case strings.Contains(s, "cloud"), strings.Contains(s, "overcast"):
		return "Cloudy", nil
	case strings.Contains(s, "clear"):
		return "Stars", nil
	case strings.Contains(s, "sun"):
		return "Sunny", nil
	case strings.Contains(s, "wind"):
		return "Windy", nil
	default:
		return "", errors.New("unknown weather condition")
	}
}
func ecFetch(client *http.Client, endpoint, city string) (ecFeature, error) {
	var zero ecFeature
	u, err := url.Parse(endpoint)
	if err != nil {
		return zero, err
	}
	q := u.Query()
	q.Set("f", "json")
	q.Set("limit", "20")
	q.Set("name.en", city)
	u.RawQuery = q.Encode()
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return zero, err
	}
	req.Header.Set("User-Agent", "wire-pod/1.0 (Environment Canada weather integration)")
	resp, err := client.Do(req)
	if err != nil {
		return zero, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return zero, fmt.Errorf("weather service HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return zero, err
	}
	var collection ecCollection
	if err := json.Unmarshal(body, &collection); err != nil {
		return zero, err
	}
	count := 0
	var match ecFeature
	for _, f := range collection.Features {
		if strings.EqualFold(strings.TrimSpace(f.Properties.Name.En), city) {
			match = f
			count++
		}
	}
	if count != 1 {
		return zero, fmt.Errorf("weather city not uniquely found")
	}
	return match, nil
}
func ecWeatherFromFeature(f ecFeature, unit string, hours int, now time.Time) (ecAnswer, error) {
	var out ecAnswer
	if hours < 0 {
		return out, errors.New("invalid forecast hour")
	}
	r := f.Properties.Current.ecReading
	stamp := f.Properties.Current.Timestamp.En
	forecast := "false"
	if hours > 0 {
		target := now.Add(time.Duration(hours) * time.Hour)
		best := time.Duration(1<<63 - 1)
		found := false
		for _, h := range f.Properties.Hourly.Forecasts {
			t, err := time.Parse(time.RFC3339, h.Timestamp)
			if err != nil || h.Temperature.Value.En == nil || strings.TrimSpace(h.Condition.En) == "" {
				continue
			}
			d := t.Sub(target)
			if d < 0 {
				d = -d
			}
			if d < best {
				best = d
				r = h.ecReading
				stamp = h.Timestamp
				found = true
			}
		}
		if !found || best > time.Hour {
			return out, errors.New("hourly forecast unavailable")
		}
		forecast = "true"
	} else {
		t, err := time.Parse(time.RFC3339, stamp)
		if err != nil || now.Sub(t) > 3*time.Hour || t.Sub(now) > time.Hour {
			return out, errors.New("current observation unavailable or stale")
		}
	}
	if r.Temperature.Value.En == nil {
		return out, errors.New("temperature unavailable")
	}
	condition, err := ecCondition(r.Condition.En)
	if err != nil {
		return out, err
	}
	temp := *r.Temperature.Value.En
	if unit == "F" {
		temp = temp*9/5 + 32
	} else {
		unit = "C"
	}
	return ecAnswer{condition, forecast, stamp, f.Properties.Name.En, strconv.FormatFloat(math.Round(temp), 'f', 0, 64), unit}, nil
}
func getEnvironmentCanadaWeather(location, unit string, hours int) (ecAnswer, error) {
	city := ecCity(location)
	if city == "" || len(city) > 128 {
		return ecAnswer{}, errors.New("invalid weather city")
	}
	key := strings.ToLower(city)
	now := time.Now()
	ecCache.Lock()
	e, ok := ecCache.entries[key]
	ecCache.Unlock()
	if !ok || !now.Before(e.until) {
		f, err := ecFetch(ecHTTP, ecEndpoint, city)
		if err != nil {
			return ecAnswer{}, err
		}
		ecCache.Lock()
		if len(ecCache.entries) >= 128 {
			ecCache.entries = make(map[string]ecCacheEntry)
		}
		ecCache.entries[key] = ecCacheEntry{f, now.Add(ecCacheTTL)}
		ecCache.Unlock()
		e.result = f
	}
	return ecWeatherFromFeature(e.result, unit, hours, now)
}
