//go:build android

package botsetup

import (
	"fmt"
	"net/http"
)

func StartBLE() error {
	return ErrBLEUnsupported
}

func StopBLE() error {
	return ErrBLEUnsupported
}

func ScanRobots() ([]VectorsBle, error) {
	return nil, ErrBLEUnsupported
}

func ConnectRobot(id int) error {
	return ErrBLEUnsupported
}

func EnterPin(pin string) error {
	return ErrBLEUnsupported
}

func GetRobotState() (RobotState, error) {
	return RobotState{}, ErrBLEUnsupported
}

func ScanWifi() ([]WifiNetwork, error) {
	return nil, ErrBLEUnsupported
}

func ConnectWifi(ssid, password string, authType int) (int, error) {
	return 0, ErrBLEUnsupported
}

func StartOTA(url string) (string, error) {
	return "", ErrBLEUnsupported
}

func CancelOTA() (string, error) {
	return "", ErrBLEUnsupported
}

func Authenticate() error {
	return ErrBLEUnsupported
}

func FinishOnboarding(withAnim bool) error {
	return ErrBLEUnsupported
}

func StartDevSetup(key []byte) (string, error) {
	return "", ErrBLEUnsupported
}

func BluetoothSetupAPI(w http.ResponseWriter, r *http.Request) {
	fmt.Fprint(w, "error: "+ErrBLEUnsupported.Error())
}

func RegisterBLEAPI() {
	http.HandleFunc("/api-ble/", BluetoothSetupAPI)
}
