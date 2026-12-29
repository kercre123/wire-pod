package api

import (
	"errors"
	"net"
	"net/http"
	"strings"

	"github.com/kercre123/wire-pod/chipper/pkg/progress"
	botsetup "github.com/kercre123/wire-pod/chipper/pkg/wirepod/setup"
)

const openNetwork = 0

func setupError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, botsetup.ErrBLEUnsupported):
		return &Error{http.StatusNotImplemented, "ble_unsupported", err.Error()}
	case errors.Is(err, botsetup.ErrBLENotStarted):
		return &Error{http.StatusConflict, "ble_not_started", "Bluetooth isn't running, start over"}
	case errors.Is(err, botsetup.ErrWrongPin):
		return badRequest("wrong_pin", "that PIN wasn't right")
	case errors.Is(err, botsetup.ErrWifiFailed):
		return badRequest("wifi_failed", err.Error())
	case errors.Is(err, botsetup.ErrAuthFailed):
		return &Error{http.StatusBadGateway, "auth_failed", "the robot couldn't log in to wire-pod"}
	}
	return &Error{http.StatusBadGateway, "setup_failed", strings.TrimPrefix(err.Error(), "error: ")}
}

func startBLE(r *http.Request) (any, error) {
	return nil, setupError(botsetup.StartBLE())
}

func stopBLE(r *http.Request) (any, error) {
	return nil, setupError(botsetup.StopBLE())
}

func scanRobots(r *http.Request) (any, error) {
	robots, err := botsetup.ScanRobots()
	if err != nil {
		return nil, setupError(err)
	}
	return robots, nil
}

func connectRobot(r *http.Request) (any, error) {
	var request struct {
		ID int `json:"id"`
	}
	if err := readJSON(r, &request); err != nil {
		return nil, err
	}
	return nil, setupError(botsetup.ConnectRobot(request.ID))
}

func enterPin(r *http.Request) (any, error) {
	var request struct {
		Pin string `json:"pin"`
	}
	if err := readJSON(r, &request); err != nil {
		return nil, err
	}
	pin := strings.TrimSpace(request.Pin)
	if len(pin) != 6 {
		return nil, badRequest("invalid_pin", "the PIN is 6 digits long")
	}
	return nil, setupError(botsetup.EnterPin(pin))
}

func getRobotState(r *http.Request) (any, error) {
	robot, err := botsetup.GetRobotState()
	if err != nil {
		return nil, setupError(err)
	}
	return robot, nil
}

func scanWifi(r *http.Request) (any, error) {
	networks, err := botsetup.ScanWifi()
	if err != nil {
		return nil, setupError(err)
	}
	return networks, nil
}

func connectWifi(r *http.Request) (any, error) {
	var request struct {
		SSID     string `json:"ssid"`
		Password string `json:"password"`
		AuthType int    `json:"authtype"`
	}
	if err := readJSON(r, &request); err != nil {
		return nil, err
	}
	if request.SSID == "" {
		return nil, badRequest("missing_field", "a network name is required")
	}
	if request.Password == "" && request.AuthType != openNetwork {
		return nil, badRequest("missing_field", "this network needs a password")
	}
	_, err := botsetup.ConnectWifi(request.SSID, request.Password, request.AuthType)
	return nil, setupError(err)
}

func startOTA(r *http.Request) (any, error) {
	robot, err := botsetup.GetRobotState()
	if err != nil {
		return nil, setupError(err)
	}
	url := botsetup.OTAForState(robot.State)
	if url == "" {
		return nil, &Error{http.StatusConflict, "not_in_recovery", "the robot isn't in recovery mode"}
	}
	if _, err := botsetup.StartOTA(url); err != nil {
		return nil, setupError(err)
	}
	return progress.Get(botsetup.OTATask), nil
}

func cancelOTA(r *http.Request) (any, error) {
	_, err := botsetup.CancelOTA()
	return nil, setupError(err)
}

func authenticate(r *http.Request) (any, error) {
	return nil, setupError(botsetup.Authenticate())
}

func finishSetup(r *http.Request) (any, error) {
	return nil, setupError(botsetup.FinishOnboarding(false))
}

type devSetup struct {
	IP   string        `json:"ip"`
	Task progress.Task `json:"task"`
}

func startDevSetup(r *http.Request) (any, error) {
	ip, err := botsetup.StartDevSetup(nil)
	if err != nil {
		return nil, setupError(err)
	}
	return devSetup{IP: ip, Task: progress.Get(botsetup.SSHTask)}, nil
}

func startSSHSetup(r *http.Request) (any, error) {
	var request struct {
		IP  string `json:"ip"`
		Key string `json:"key"`
	}
	if err := readJSON(r, &request); err != nil {
		return nil, err
	}
	ip := strings.TrimSpace(request.IP)
	if net.ParseIP(ip) == nil {
		return nil, badRequest("invalid_ip", "enter the robot's IP address")
	}
	if err := botsetup.StartSSHSetup(ip, []byte(request.Key)); err != nil {
		return nil, setupError(err)
	}
	return devSetup{IP: ip, Task: progress.Get(botsetup.SSHTask)}, nil
}
