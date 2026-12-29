package botsetup

import "errors"

const OTATask = "ota"

const (
	RecoveryProd     = "in_recovery_prod"
	RecoveryDev      = "in_recovery_dev"
	FirmwareDev      = "in_firmware_dev"
	FirmwareDevReady = "in_firmware_dev_ready"
	FirmwareEP       = "in_firmware_ep"
	FirmwareNonEP    = "in_firmware_nonep"
)

const (
	prodOTA = "http://anki2.ca:81/otas/Anki/prod/2.0.1.6086ep.ota"
	devOTA  = "http://ota.pvic.xyz/vic/latest/dev.ota"
)

const (
	wifiConnected = 255
	otaCompleted  = 3
	otaRebooting  = 4
)

var (
	ErrBLEUnsupported = errors.New("BLE setup isn't supported on Android")
	ErrBLENotStarted  = errors.New("init ble first")
	ErrWrongPin       = errors.New("incorrect pin")
	ErrWifiFailed     = errors.New("couldn't connect to the network, the password is likely wrong")
	ErrAuthFailed     = errors.New("error authenticating")
)

type VectorsBle struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
}

type WifiNetwork struct {
	SSID     string `json:"ssid"`
	AuthType int    `json:"authtype"`
}

type RobotState struct {
	State string `json:"state"`
	Wifi  bool   `json:"wifi"`
}

func OTAForState(state string) string {
	switch state {
	case RecoveryProd:
		return prodOTA
	case RecoveryDev:
		return devOTA
	}
	return ""
}
