//go:build !android

package botsetup

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/kercre123/vector-bluetooth/ble"
)

func reply(w http.ResponseWriter, text any, err error) {
	if err != nil {
		fmt.Fprint(w, "error: "+err.Error())
		return
	}
	fmt.Fprint(w, text)
}

func replyJSON(w http.ResponseWriter, value any, err error) {
	text, _ := json.Marshal(value)
	reply(w, string(text), err)
}

func BluetoothSetupAPI(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/api-ble/get_ota_status":
		fmt.Fprint(w, getOTAStatus())
	case "/api-ble/init":
		reply(w, "success", StartBLE())
	case "/api-ble/disconnect":
		reply(w, "success", StopBLE())
	case "/api-ble/scan":
		robots, err := ScanRobots()
		replyJSON(w, robots, err)
	case "/api-ble/connect":
		id, err := strconv.Atoi(r.FormValue("id"))
		if err == nil {
			err = ConnectRobot(id)
		}
		reply(w, "success", err)
	case "/api-ble/send_pin":
		err := EnterPin(r.FormValue("pin"))
		if errors.Is(err, ErrWrongPin) {
			fmt.Fprint(w, "incorrect pin")
			return
		}
		reply(w, "success", err)
	case "/api-ble/get_wifi_status":
		state := 0
		err := withBLE(func(client *ble.VectorBLE) error {
			resp, err := client.GetStatus()
			if err == nil {
				state = resp.WifiState
			}
			return err
		})
		reply(w, state, err)
	case "/api-ble/get_firmware_version":
		version, err := firmwareVersion()
		reply(w, version, err)
	case "/api-ble/get_ip_address":
		ip := ""
		err := withBLE(func(client *ble.VectorBLE) error {
			resp, err := client.WifiIP()
			if err == nil {
				ip = resp.IPv4
			}
			return err
		})
		reply(w, ip, err)
	case "/api-ble/start_ota":
		url := strings.TrimSpace(r.FormValue("url"))
		if strings.Contains(url, "https://") {
			fmt.Fprint(w, "error: ota URL must be http")
			return
		}
		status, err := StartOTA(url)
		reply(w, status, err)
	case "/api-ble/stop_ota":
		resp, err := CancelOTA()
		reply(w, "success: "+resp, err)
	case "/api-ble/do_dev_setup":
		reply(w, "done", downloadRobotLogs())
	case "/api-ble/scan_wifi":
		networks, err := ScanWifi()
		replyJSON(w, networks, err)
	case "/api-ble/connect_wifi":
		authType, err := strconv.Atoi(r.FormValue("authType"))
		if err != nil {
			reply(w, "", err)
			return
		}
		if r.FormValue("ssid") == "" || (r.FormValue("password") == "" && authType != 0) {
			fmt.Fprint(w, "error: ssid or password empty")
			return
		}
		result, err := ConnectWifi(r.FormValue("ssid"), r.FormValue("password"), authType)
		if errors.Is(err, ErrWifiFailed) {
			err = nil
		}
		reply(w, result, err)
	case "/api-ble/get_robot_status":
		state := ""
		err := withBLE(func(client *ble.VectorBLE) error {
			var err error
			state, err = RobotStatus(client)
			return err
		})
		reply(w, state, err)
	case "/api-ble/do_auth":
		reply(w, "success", Authenticate())
	case "/api-ble/dev_ssh_setup":
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		key, err := readOptionalKey(r)
		if err != nil {
			reply(w, "", err)
			return
		}
		ip, err := StartDevSetup(key)
		reply(w, "running "+ip, err)
	case "/api-ble/reset_onboarding":
		reply(w, "done", withBLE(func(client *ble.VectorBLE) error {
			return sendOnboardingInput(`{"onboarding_set_phase_request": {"phase": 2}}`)
		}))
	case "/api-ble/onboard":
		reply(w, "done", FinishOnboarding(r.FormValue("with_anim") == "true"))
	default:
		http.Error(w, "not found", http.StatusNotFound)
	}
}

func RegisterBLEAPI() {
	http.HandleFunc("/api-ble/", BluetoothSetupAPI)
}
