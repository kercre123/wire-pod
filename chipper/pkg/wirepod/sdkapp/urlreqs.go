package sdkapp

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"

	"github.com/fforchino/vector-go-sdk/pkg/vectorpb"
	"github.com/kercre123/wire-pod/chipper/pkg/logger"
)

var transCfg = &http.Transport{
	TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
}

type EyeColor struct {
	Enabled    bool     `json:"enabled"`
	Hue        *float64 `json:"hue,omitempty"`
	Saturation *float64 `json:"saturation,omitempty"`
}

type SettingsChange struct {
	Volume         *int      `json:"master_volume,omitempty"`
	EyeColor       *int      `json:"eye_color,omitempty"`
	CustomEyeColor *EyeColor `json:"custom_eye_color,omitempty"`
	Locale         *string   `json:"locale,omitempty"`
	TimeZone       *string   `json:"time_zone,omitempty"`
	Location       *string   `json:"default_location,omitempty"`
	Clock24Hour    *bool     `json:"clock_24_hour,omitempty"`
	Fahrenheit     *bool     `json:"temp_is_fahrenheit,omitempty"`
	ButtonWakeword *int      `json:"button_wakeword,omitempty"`
}

func (r *Robot) ChangeSettings(change SettingsChange) error {
	if change.EyeColor != nil && change.CustomEyeColor == nil {
		change.CustomEyeColor = &EyeColor{Enabled: false}
	}
	return updateSettings(r, change)
}

func updateSettings(robot *Robot, settings any) error {
	body, err := json.Marshal(map[string]any{
		"update_settings": true,
		"settings":        settings,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequest("POST", "https://"+robot.Target+"/v1/update_settings", bytes.NewBuffer(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+robot.GUID)
	req.Header.Set("Content-Type", "application/json")
	client := &http.Client{Transport: transCfg, Timeout: callTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var problem struct {
			Message string `json:"message"`
		}
		json.NewDecoder(resp.Body).Decode(&problem)
		if problem.Message != "" {
			return fmt.Errorf("the robot replied with %s: %s", resp.Status, problem.Message)
		}
		return fmt.Errorf("the robot replied with %s", resp.Status)
	}
	var result struct {
		Code vectorpb.ResultCode `json:"code"`
	}
	json.NewDecoder(resp.Body).Decode(&result)
	if result.Code == vectorpb.ResultCode_ERROR_UPDATE_IN_PROGRESS {
		return errors.New("the robot is still saving the last change, try again")
	}
	if _, err := robot.Settings(); err != nil {
		logger.Println("Error reading back the settings of " + robot.ESN + ": " + err.Error())
	}
	return nil
}

func setCustomEyeColor(robot *Robot, hue string, sat string) error {
	h, err := strconv.ParseFloat(hue, 64)
	if err != nil {
		return fmt.Errorf("invalid hue: %w", err)
	}
	s, err := strconv.ParseFloat(sat, 64)
	if err != nil {
		return fmt.Errorf("invalid saturation: %w", err)
	}
	return updateSettings(robot, map[string]interface{}{
		"custom_eye_color": map[string]interface{}{
			"enabled":    true,
			"hue":        h,
			"saturation": s,
		},
	})
}

func setPresetEyeColor(robot *Robot, value string) error {
	color, err := strconv.Atoi(value)
	if err != nil {
		return fmt.Errorf("invalid eye color: %w", err)
	}
	return updateSettings(robot, map[string]interface{}{
		"custom_eye_color": map[string]interface{}{"enabled": false},
		"eye_color":        color,
	})
}

func setSettingSDKstring(robot *Robot, setting string, value string) error {
	return updateSettings(robot, map[string]interface{}{setting: value})
}

func setSettingSDKintbool(robot *Robot, setting string, value string) error {
	if i, err := strconv.Atoi(value); err == nil {
		return updateSettings(robot, map[string]interface{}{setting: i})
	}
	if b, err := strconv.ParseBool(value); err == nil {
		return updateSettings(robot, map[string]interface{}{setting: b})
	}
	return fmt.Errorf("invalid value for %s: %q", setting, value)
}
