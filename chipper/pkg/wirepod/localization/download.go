package localization

/**
 * @website http://albulescu.ro
 * @author Cosmin Albulescu <cosmin@albulescu.ro>
 */
// modified from this person's gist ^^^

import (
	"archive/zip"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kercre123/wire-pod/chipper/pkg/logger"
	"github.com/kercre123/wire-pod/chipper/pkg/progress"
	"github.com/kercre123/wire-pod/chipper/pkg/vars"
)

var URLPrefix string = "https://github.com/kercre123/vosk-models/raw/main/"

//var URLPrefix string = "https://alphacephei.com/vosk/models/"

var (
	downloadStatusMu sync.Mutex
	downloadStatus   = "not downloading"
	downloading      atomic.Bool
)

var downloadClient = &http.Client{
	Transport: &http.Transport{
		Proxy:           http.ProxyFromEnvironment,
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
	},
}

const LanguageTask = "language"

var ErrDownloading = errors.New("a language is already being downloaded")

func setDownloadStatus(s string) {
	downloadStatusMu.Lock()
	downloadStatus = s
	downloadStatusMu.Unlock()
	if s == "success" {
		progress.Finish(LanguageTask, "Language changed")
	} else if strings.HasPrefix(s, "error") {
		progress.Fail(LanguageTask, "download_failed", s)
	} else {
		progress.Update(LanguageTask, s)
	}
}

func TakeDownloadStatus() string {
	downloadStatusMu.Lock()
	defer downloadStatusMu.Unlock()
	s := downloadStatus
	if s == "success" || strings.Contains(s, "error") {
		downloadStatus = "not downloading"
	}
	return s
}

func beginDownload() bool {
	if !downloading.CompareAndSwap(false, true) {
		return false
	}
	progress.Start(LanguageTask, "Starting the download")
	return true
}

func DownloadVoskModel(language string) {
	if !beginDownload() {
		logger.Println("Not downloading model because download is currently happening")
		return
	}
	downloadVoskModel(language)
}

func StartVoskDownload(language string) error {
	if !beginDownload() {
		return ErrDownloading
	}
	go downloadVoskModel(language)
	return nil
}

func downloadVoskModel(language string) {
	defer downloading.Store(false)
	filename := "vosk-model-small-"
	if language == "en-US" {
		filename = filename + "en-us-0.15.zip"
	} else if language == "it-IT" {
		filename = filename + "it-0.22.zip"
	} else if language == "es-ES" {
		filename = filename + "es-0.42.zip"
	} else if language == "fr-FR" {
		filename = filename + "fr-0.22.zip"
	} else if language == "de-DE" {
		filename = filename + "de-0.15.zip"
	} else if language == "pt-BR" {
		filename = filename + "pt-0.3.zip"
	} else if language == "pl-PL" {
		filename = filename + "pl-0.22.zip"
	} else if language == "zh-CN" {
		filename = filename + "cn-0.22.zip"
	} else if language == "tr-TR" {
		filename = filename + "tr-0.3.zip"
	} else if language == "ru-RU" {
		filename = filename + "ru-0.22.zip"
	} else if language == "nt-NL" {
		filename = filename + "nl-0.22.zip"
	} else if language == "uk-UA" {
		filename = filename + "uk-v3-small.zip"
	} else if language == "vi-VN" {
		filename = filename + "vn-0.4.zip"
	} else if language == "ko-KR" {
		filename = filename + "ko-0.22.zip"
	} else {
		logger.Println("Language not valid? " + language)
		setDownloadStatus("error: language not valid")
		return
	}
	os.MkdirAll(vars.VoskModelPath, 0755)
	url := URLPrefix + filename
	var filep string
	if runtime.GOOS == "android" || runtime.GOOS == "ios" {
		filep = filepath.Join(vars.AndroidPath, "/"+filename)
	} else {
		tmp, err := os.CreateTemp("", "vosk-model-*.zip")
		if err != nil {
			setDownloadStatus("error: " + err.Error())
			return
		}
		filep = tmp.Name()
		tmp.Close()
	}
	defer os.Remove(filep)
	destpath := filepath.Join(vars.VoskModelPath, language)
	if err := installModel(url, filep, destpath, strings.TrimSuffix(filename, ".zip")); err != nil {
		logger.Println("Error downloading model: " + err.Error())
		os.RemoveAll(destpath)
		setDownloadStatus("error downloading: " + err.Error())
		return
	}
	setDownloadStatus("Reloading voice processor")
	if err := SwitchLanguage(language); err != nil {
		logger.Println("Error loading model: " + err.Error())
		os.RemoveAll(destpath)
		setDownloadStatus("error loading model: " + err.Error())
		return
	}
	vars.AddDownloadedVoskModel(language)
	logger.Println("Reloaded voice processor successfully")
	setDownloadStatus("success")
}

func installModel(url, zipPath, destpath, modelName string) error {
	if err := DownloadFile(url, zipPath); err != nil {
		return err
	}
	if err := os.RemoveAll(destpath); err != nil {
		return err
	}
	if err := UnzipFile(zipPath, destpath); err != nil {
		return err
	}
	return os.Rename(filepath.Join(destpath, modelName), filepath.Join(destpath, "model"))
}

func PrintDownloadPercent(done chan int64, path string, total int64) {
	for {
		select {
		case <-done:
			return
		case <-time.After(time.Second / 2):
		}
		fi, err := os.Stat(path)
		if err != nil {
			continue
		}
		if total <= 0 {
			setDownloadStatus("Model download status: " + fmt.Sprint(fi.Size()/1000000) + " MB")
			continue
		}
		size := fi.Size()
		if size == 0 {
			size = 1
		}
		percent := float64(size) / float64(total) * 100
		setDownloadStatus("Model download status: " + fmt.Sprint(math.Floor(percent)) + "%")
	}
}

func DownloadFile(url string, dest string) error {
	logger.Println("Downloading " + url + " to " + dest)
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer out.Close()
	resp, err := downloadClient.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("unexpected status: %s", resp.Status)
	}
	done := make(chan int64)
	defer close(done)
	go PrintDownloadPercent(done, dest, resp.ContentLength)
	if _, err := io.Copy(out, resp.Body); err != nil {
		return err
	}
	setDownloadStatus("Completed download")
	return nil
}

func UnzipFile(file, dest string) error {
	zipReader, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer zipReader.Close()
	setDownloadStatus("Unpacking model...")

	cleanDest, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	for _, f := range zipReader.File {
		path := filepath.Join(cleanDest, f.Name)
		if path != cleanDest && !strings.HasPrefix(path, cleanDest+string(os.PathSeparator)) {
			return fmt.Errorf("zip entry escapes destination: %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(path, 0755); err != nil {
				return err
			}
			continue
		}
		if err := unzipEntry(f, path); err != nil {
			return err
		}
	}
	return nil
}

func unzipEntry(f *zip.File, path string) error {
	rc, err := f.Open()
	if err != nil {
		return err
	}
	defer rc.Close()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	out, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode().Perm())
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, rc)
	return err
}
