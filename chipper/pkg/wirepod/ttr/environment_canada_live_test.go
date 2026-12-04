package wirepod_ttr

import (
	"github.com/kercre123/wire-pod/chipper/pkg/vars"
	"os"
	"testing"
)

func TestEnvironmentCanadaLive(t *testing.T) {
	if os.Getenv("WIREPOD_ENV_CANADA_LIVE_TEST") != "1" {
		t.Skip("set WIREPOD_ENV_CANADA_LIVE_TEST=1 to exercise the public service")
	}
	vars.UpdateConfig(func(c *vars.APIConfig) { c.Weather.Enable = true; c.Weather.Provider = ecProvider; c.Weather.Key = "" })
	for _, hours := range []int{0, 1} {
		condition, forecast, stamp, location, temp, unit := getWeather("Toronto, Ontario, Canada", "C", hours)
		if location != "Toronto" || temp == "" || condition == "" || stamp == "test" || unit != "C" || forecast != (map[bool]string{true: "true", false: "false"}[hours > 0]) {
			t.Fatalf("incomplete reply: %q %q %q %q %q %q", condition, forecast, stamp, location, temp, unit)
		}
		t.Logf("hours=%d: %s %s %s %s", hours, condition, location, temp, unit)
	}
}
