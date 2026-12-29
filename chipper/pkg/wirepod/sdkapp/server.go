package sdkapp

import (
	"bytes"
	"fmt"
	"image"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/kercre123/wire-pod/chipper/pkg/logger"
	"github.com/kercre123/wire-pod/chipper/pkg/scripting"
	"github.com/kercre123/wire-pod/chipper/pkg/vars"
)

var serverFiles string = "./webroot/old/sdkapp"

// DeleteRobot removes a bot from jdocs.json (entries whose thing is
// "vic:<serial>") and from botSdkInfo.json (robots whose esn matches), removes
// its session cert and recurring info entry, and drops any live SDK connection.
func DeleteRobot(serial string) error {
	serial = strings.TrimSpace(serial)
	if serial == "" {
		return fmt.Errorf("serial is required")
	}
	// serial is used in a file path below, so it must be a plain file name
	if serial == "." || serial == ".." || filepath.Base(serial) != serial || strings.ContainsAny(serial, `/\`) {
		return fmt.Errorf("invalid serial")
	}

	// drop live connection, if any
	robotsMu.Lock()
	var live *Robot
	for esn, r := range robots {
		if strings.EqualFold(esn, serial) {
			live = r
			delete(robots, esn)
		}
	}
	robotsMu.Unlock()
	if live != nil {
		live.close()
	}

	// jdocs.json: del(.[] | select(.thing == "vic:<serial>"))
	vars.DeleteData("vic:" + serial)

	// botSdkInfo.json: .robots |= map(select(.esn != serial))
	err := vars.UpdateBotInfo(func(b *vars.RobotInfoStore) {
		kept := make([]vars.BotInfoRobot, 0, len(b.Robots))
		for _, bot := range b.Robots {
			if !strings.EqualFold(bot.Esn, serial) {
				kept = append(kept, bot)
			}
		}
		b.Robots = kept
	})
	if err != nil {
		return fmt.Errorf("failed to update bot info: %w", err)
	}

	// session-certs/<serial> and the in-memory recurring info built from it
	if err := os.Remove(filepath.Join(vars.SessionCertPath, serial)); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("failed to remove session cert: %w", err)
	}
	vars.RemoveFromRInfo(serial)

	logger.Println("Deleted bot " + serial)
	return nil
}

func (r *Robot) StreamCamera(w http.ResponseWriter, req *http.Request) {
	frames, unsubscribe := r.subscribeCam()
	defer unsubscribe()
	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=--boundary")
	for {
		select {
		case <-req.Context().Done():
			return
		case frame, ok := <-frames:
			if !ok {
				return
			}
			fmt.Fprintf(w, "--boundary\r\nContent-Type: image/jpeg\r\n\r\n")
			if _, err := w.Write(frame); err != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

func camStreamHandler(w http.ResponseWriter, r *http.Request) {
	robot, err := getRobot(r.FormValue("serial"))
	if err != nil {
		fmt.Fprint(w, "error: "+err.Error())
		return
	}
	robot.StreamCamera(w, r)
}

func DisableCachingAndSniffing(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache, no-store, must-revalidate;")
		w.Header().Set("pragma", "no-cache")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func BeginServer() {
	scripting.RegisterScriptingAPI()
	if os.Getenv("JDOCS_PINGER_ENABLED") == "false" {
		PingerEnabled = false
		logger.Println("Jdocs pinger has been disabled")
	}
	http.HandleFunc("/api-sdk/", SdkapiHandler)
	http.HandleFunc("/delete_bot", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "must use POST", http.StatusMethodNotAllowed)
			return
		}
		if err := DeleteRobot(r.FormValue("serial")); err != nil {
			fmt.Fprint(w, "error: "+err.Error())
			return
		}
		fmt.Fprint(w, "success")
	})
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		serverFiles = filepath.Join(vars.AndroidPath, "/static/webroot")
	}
	fileServer := http.FileServer(http.Dir(serverFiles))
	http.Handle("/sdk-app", DisableCachingAndSniffing(fileServer))
	// in jdocspinger.go
	http.HandleFunc("/ok:80", connCheck)
	http.HandleFunc("/ok", connCheck)
	InitJdocsPinger()
	// camstream
	http.HandleFunc("/cam-stream", camStreamHandler)
	logger.Println("Starting SDK app")
	fmt.Printf("Starting server at port 80 for connCheck\n")
	ipAddr := vars.GetOutboundIP().String()
	logger.Println("\033[1;36mConfiguration page: http://" + ipAddr + ":" + vars.WebPort + "\033[0m")
	if runtime.GOOS != "android" {
		checkMux := http.NewServeMux()
		checkMux.HandleFunc("/ok:80", connCheck)
		checkMux.HandleFunc("/ok", connCheck)
		srv := &http.Server{
			Addr:              ":80",
			Handler:           checkMux,
			ReadHeaderTimeout: 10 * time.Second,
			IdleTimeout:       2 * time.Minute,
		}
		if err := srv.ListenAndServe(); err != nil {
			if vars.Packaged {
				logger.WarnMsg("A process is using port 80. Wire-pod will keep running, but connCheck functionality will not work, so your bot may not always stay connected to your wire-pod instance.")
			}
			logger.Println("A process is already using port 80 - connCheck functionality will not work")
		}
	}
}

func rgbToBytes(rgbValues [][][3]uint8) ([]byte, error) {
	var buffer bytes.Buffer

	for _, row := range rgbValues {
		for _, pixel := range row {
			// Directly add the R, G and B values ​​to the buffer
			buffer.WriteByte(pixel[0]) // R
			buffer.WriteByte(pixel[1]) // G
			buffer.WriteByte(pixel[2]) // B
		}
	}

	return buffer.Bytes(), nil
}
func imageToBytes(img image.Image) ([]byte, error) {
	bounds := img.Bounds()
	var buffer bytes.Buffer

	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			// Obtém a cor do pixel
			c := img.At(x, y)
			r, g, b, _ := c.RGBA() // Ignorando o valor Alpha

			// Converte de uint32 para uint8
			buffer.WriteByte(uint8(r >> 8))
			buffer.WriteByte(uint8(g >> 8))
			buffer.WriteByte(uint8(b >> 8))
		}
	}

	return buffer.Bytes(), nil
}

func resizeImage(original image.Image, width, height int) image.Image {
	if width <= 0 || height <= 0 {
		return original
	}

	newImage := image.NewRGBA(image.Rect(0, 0, width, height))

	scaleX := float64(original.Bounds().Dx()) / float64(width)
	scaleY := float64(original.Bounds().Dy()) / float64(height)

	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			srcX := int(float64(x) * scaleX)
			srcY := int(float64(y) * scaleY)
			newImage.Set(x, y, original.At(srcX, srcY))
		}
	}

	return newImage
}
