//go:build !android

package botsetup

import (
	"archive/tar"
	"compress/bzip2"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kercre123/vector-bluetooth/ble"
	"github.com/kercre123/wire-pod/chipper/pkg/logger"
	"github.com/kercre123/wire-pod/chipper/pkg/mdnshandler"
	"github.com/kercre123/wire-pod/chipper/pkg/progress"
	"github.com/kercre123/wire-pod/chipper/pkg/vars"
)

var (
	bleMu         sync.Mutex
	bleClient     *ble.VectorBLE
	bleStatusStop chan struct{}

	bleStatusMu sync.Mutex
	otaStatus   string
)

func setOTAStatus(s string) {
	bleStatusMu.Lock()
	otaStatus = s
	bleStatusMu.Unlock()
}

func getOTAStatus() string {
	bleStatusMu.Lock()
	defer bleStatusMu.Unlock()
	return otaStatus
}

func roundFloat(val float64, precision uint) float64 {
	ratio := math.Pow(10, float64(precision))
	return math.Round(val*ratio) / ratio
}

func otaProgressString(s *ble.StatusCounter) string {
	if s.Error != "" {
		return "Error downloading OTA: " + s.Error
	}
	if s.PacketTotal != 0 && s.PacketNumber == s.PacketTotal {
		return "OTA download is complete!"
	}
	if s.PacketNumber == 0 || s.PacketTotal == 0 {
		return "OTA download progress: 0%"
	}
	percent := float64(s.PacketNumber) / float64(s.PacketTotal) * 100
	return "OTA download progress: " + fmt.Sprint(roundFloat(percent, 3)) + "%"
}

func reportOTAProgress(s *ble.StatusCounter) {
	message := otaProgressString(s)
	setOTAStatus(message)
	if s.Error != "" {
		progress.Fail(OTATask, "ota_failed", message)
	} else if s.PacketTotal != 0 && s.PacketNumber == s.PacketTotal {
		progress.Finish(OTATask, message)
	} else {
		progress.Update(OTATask, message)
	}
}

func reportOTAResult(resp *ble.OTAStartResponse, err error) {
	if err != nil {
		progress.Fail(OTATask, "ota_failed", err.Error())
	} else if resp.Status == otaCompleted || resp.Status == otaRebooting {
		progress.Finish(OTATask, "OTA download is complete!")
	} else {
		progress.Fail(OTATask, "ota_failed", fmt.Sprintf("the robot stopped the update (status %d)", resp.Status))
	}
}

func watchBLEStatus(ch chan ble.StatusChannel, stop chan struct{}) {
	for {
		select {
		case <-stop:
			return
		case r := <-ch:
			if r.OTAStatus != nil {
				reportOTAProgress(r.OTAStatus)
			}
		}
	}
}

func IsDevRobot(esn, firmware string) bool {
	return strings.Contains(firmware, "ankidev") || strings.Contains(firmware, "Unlock")
}

func closeBLEClient(c *ble.VectorBLE) (err error) {
	defer func() {
		if r := recover(); r != nil {
			logger.Println("BLE close panicked (likely never connected to a bot): ", r)
			err = nil
		}
	}()
	return c.Close()
}

func newBLEClient() (*ble.VectorBLE, chan ble.StatusChannel, error) {
	type result struct {
		client *ble.VectorBLE
		err    error
	}
	ch := make(chan ble.StatusChannel)
	res := make(chan result, 1)
	go func() {
		c, err := ble.New(
			ble.WithStatusChan(ch),
			ble.WithLogDirectory(os.TempDir()),
		)
		res <- result{c, err}
	}()
	select {
	case r := <-res:
		return r.client, ch, r.err
	case <-time.After(10 * time.Second):
		go func() {
			if r := <-res; r.client != nil {
				closeBLEClient(r.client)
			}
		}()
		return nil, nil, errors.New("error: took more than 10 seconds to init BLE")
	}
}

func initBLE() error {
	client, ch, err := newBLEClient()
	if err != nil {
		return err
	}
	if err := checkAdapterReady(client); err != nil {
		closeBLEClient(client)
		return err
	}
	bleClient = client
	bleStatusStop = make(chan struct{})
	go watchBLEStatus(ch, bleStatusStop)
	return nil
}

func resetBLE() error {
	if bleClient == nil {
		return nil
	}
	client := bleClient
	progress.Fail(OTATask, "disconnected", "Bluetooth was disconnected")
	close(bleStatusStop)
	bleClient = nil
	bleStatusStop = nil
	return closeBLEClient(client)
}

func ScanForVectors(client *ble.VectorBLE) ([]VectorsBle, error) {
	resp, err := client.Scan()
	if err != nil {
		return nil, err
	}
	returnDevices := []VectorsBle{}
	for _, device := range resp.Devices {
		returnDevices = append(returnDevices, VectorsBle{
			ID:      device.ID,
			Name:    device.Name,
			Address: device.Address,
		})
	}
	return returnDevices, nil
}

func ConnectVector(client *ble.VectorBLE, device int) error {
	done := make(chan error, 1)
	go func() {
		done <- client.Connect(device)
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(5 * time.Second):
		return errors.New("error: took more than 5 seconds")
	}
}

func SendPin(pin string, client *ble.VectorBLE) error {
	if len([]rune(pin)) != 6 {
		return fmt.Errorf("error: length of pin must be 6")
	}
	return client.SendPin(pin)
}

func RobotStatus(client *ble.VectorBLE) (string, error) {
	status, err := client.GetStatus()
	if err != nil {
		return "", err
	}
	esn := status.ESN
	firmware := status.Version
	switch {
	case IsDevRobot(esn, firmware) && (strings.Contains(firmware, "0.9.0") || strings.Contains(firmware, "0.9.3")):
		return RecoveryDev, nil
	case (strings.Contains(firmware, "0.9.0") || strings.Contains(firmware, "0.9.3")):
		return RecoveryProd, nil
	case IsDevRobot(esn, firmware):
		if ip, err := bleRobotIP(client); err == nil && sshDoneFor(ip) {
			return FirmwareDevReady, nil
		}
		return FirmwareDev, nil
	case strings.Contains(firmware, "ep-"):
		return FirmwareEP, nil
	}
	return FirmwareNonEP, nil
}

func bleRobotIP(client *ble.VectorBLE) (string, error) {
	resp, err := client.WifiIP()
	if err != nil {
		return "", err
	}
	ip := net.ParseIP(strings.TrimSpace(resp.IPv4))
	if ip == nil || ip.IsUnspecified() {
		return "", errors.New("robot doesn't have an IP address, is it connected to Wi-Fi?")
	}
	return ip.String(), nil
}

func AuthRobot(client *ble.VectorBLE) (bool, error) {
	resp, err := client.Auth("2vMhFgktH3Jrbemm2WHkfGN")
	if err != nil {
		return false, err
	}
	return resp.Success, nil
}

func sendOnboardingInput(body string) error {
	_, err := bleClient.SDKProxy(&ble.SDKProxyRequest{
		URLPath: "/v1/send_onboarding_input",
		Body:    body,
	})
	return err
}

func withBLE(fn func(client *ble.VectorBLE) error) error {
	bleMu.Lock()
	defer bleMu.Unlock()
	if bleClient == nil {
		return ErrBLENotStarted
	}
	return fn(bleClient)
}

func StartBLE() error {
	bleMu.Lock()
	defer bleMu.Unlock()
	if bleClient != nil {
		if runtime.GOOS != "linux" || checkAdapterReady(bleClient) == nil {
			return nil
		}
		resetBLE()
	}
	return initBLE()
}

func StopBLE() error {
	bleMu.Lock()
	defer bleMu.Unlock()
	return resetBLE()
}

func ScanRobots() ([]VectorsBle, error) {
	var robots []VectorsBle
	err := withBLE(func(client *ble.VectorBLE) error {
		var err error
		robots, err = ScanForVectors(client)
		return err
	})
	return robots, err
}

func ConnectRobot(id int) error {
	return withBLE(func(client *ble.VectorBLE) error {
		err := ConnectVector(client, id)
		if err != nil {
			logger.Println("BLE connect error, resetting BLE client: " + err.Error())
			resetBLE()
		}
		return err
	})
}

func EnterPin(pin string) error {
	return withBLE(func(client *ble.VectorBLE) error {
		err := SendPin(pin, client)
		if err == nil || !strings.Contains(err.Error(), "EOF") {
			return err
		}
		logger.Println("Wrong BLE pin was entered (sendpin error = eof), reinitializing BLE client")
		resetBLE()
		time.Sleep(time.Second)
		if err := initBLE(); err != nil {
			return fmt.Errorf("error reinitializing ble: %w", err)
		}
		return ErrWrongPin
	})
}

func GetRobotState() (RobotState, error) {
	var robot RobotState
	err := withBLE(func(client *ble.VectorBLE) error {
		resp, err := client.GetStatus()
		if err != nil {
			return err
		}
		robot.Wifi = resp.WifiState == 1
		robot.State, err = RobotStatus(client)
		return err
	})
	return robot, err
}

func ScanWifi() ([]WifiNetwork, error) {
	networks := []WifiNetwork{}
	err := withBLE(func(client *ble.VectorBLE) error {
		resp, err := client.WifiScan()
		if err != nil {
			return err
		}
		for _, network := range resp.Networks {
			networks = append(networks, WifiNetwork{
				SSID:     network.WifiSSID,
				AuthType: network.AuthType,
			})
		}
		return nil
	})
	return networks, err
}

func ConnectWifi(ssid, password string, authType int) (int, error) {
	result := 0
	err := withBLE(func(client *ble.VectorBLE) error {
		resp, err := client.WifiConnect(ssid, password, 15, authType)
		if err != nil {
			return err
		}
		result = resp.Result
		if result != wifiConnected {
			return ErrWifiFailed
		}
		return nil
	})
	return result, err
}

func StartOTA(url string) (string, error) {
	status := ""
	err := withBLE(func(client *ble.VectorBLE) error {
		setOTAStatus("OTA download progress: 0%")
		progress.Start(OTATask, "Starting the update")
		type result struct {
			resp *ble.OTAStartResponse
			err  error
		}
		done := make(chan result, 1)
		go func() {
			resp, err := client.OTAStart(url)
			reportOTAResult(resp, err)
			done <- result{resp, err}
		}()
		select {
		case res := <-done:
			if res.err != nil {
				return res.err
			}
			status = strconv.Itoa(res.resp.Status)
		case <-time.After(15 * time.Second):
			status = "likely success"
		}
		return nil
	})
	return status, err
}

func CancelOTA() (string, error) {
	reply := ""
	err := withBLE(func(client *ble.VectorBLE) error {
		resp, err := client.OTACancel()
		if err != nil {
			return err
		}
		reply = string(resp)
		progress.Fail(OTATask, "cancelled", "The update was cancelled")
		return nil
	})
	return reply, err
}

func Authenticate() error {
	return withBLE(func(client *ble.VectorBLE) error {
		for i := 0; i <= 3; i++ {
			ok, err := AuthRobot(client)
			if err != nil {
				return err
			}
			if ok {
				time.Sleep(time.Second)
				return nil
			}
			if !vars.Config().Server.EPConfig {
				logger.Println("BLE authentication was not successful")
				return ErrAuthFailed
			}
			logger.Println("BLE authentication was not successful. Posting mDNS and trying again (" + fmt.Sprint(i) + "/3)...")
			mdnshandler.PostmDNSNow()
			time.Sleep(time.Second * 2)
		}
		logger.Println("BLE authentication attempts exhausted")
		return ErrAuthFailed
	})
}

func FinishOnboarding(withAnim bool) error {
	return withBLE(func(client *ble.VectorBLE) error {
		if withAnim {
			if err := sendOnboardingInput(`{"onboarding_wake_up_request": {}}`); err != nil {
				return err
			}
			time.Sleep(time.Second * 21)
		}
		err := sendOnboardingInput(`{"onboarding_mark_complete_and_exit": {}}`)
		var syntaxErr *json.SyntaxError
		if err != nil && !errors.As(err, &syntaxErr) {
			return err
		}
		if err := resetBLE(); err != nil {
			logger.Println("Error disconnecting BLE after onboarding: " + err.Error())
		}
		return nil
	})
}

func StartDevSetup(key []byte) (string, error) {
	ip := ""
	err := withBLE(func(client *ble.VectorBLE) error {
		if err := checkSSHReady(key); err != nil {
			return err
		}
		var err error
		ip, err = bleRobotIP(client)
		if err != nil {
			return err
		}
		if err := resetBLE(); err != nil {
			logger.Println("Error closing BLE before SSH setup: " + err.Error())
		}
		logger.Println("BLE disconnected, starting SSH setup for " + ip)
		return StartSSHSetup(ip, key)
	})
	return ip, err
}

func firmwareVersion() (string, error) {
	version := ""
	err := withBLE(func(client *ble.VectorBLE) error {
		resp, err := client.GetStatus()
		if err != nil {
			return err
		}
		_, osVer, found := strings.Cut(resp.Version, "_os")
		if !found {
			return errors.New("unexpected version format: " + resp.Version)
		}
		version = strings.Split(osVer, "-")[0]
		return nil
	})
	return version, err
}

func downloadRobotLogs() error {
	return withBLE(func(client *ble.VectorBLE) error {
		resp, err := client.DownloadLogs()
		if err != nil {
			return err
		}
		logger.Println(resp.Filename)
		f, err := os.Open(resp.Filename)
		if err != nil {
			return err
		}
		defer f.Close()
		tarReader := tar.NewReader(bzip2.NewReader(f))
		for {
			header, err := tarReader.Next()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return err
			}
			logger.Println(header.FileInfo().Name())
		}
	})
}
