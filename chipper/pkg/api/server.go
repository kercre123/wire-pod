package api

import (
	"errors"
	"net/http"
	"slices"

	"github.com/kercre123/wire-pod/chipper/pkg/logger"
	"github.com/kercre123/wire-pod/chipper/pkg/progress"
	"github.com/kercre123/wire-pod/chipper/pkg/vars"
	"github.com/kercre123/wire-pod/chipper/pkg/wirepod/localization"
)

type ServerControls struct {
	Running      func() bool
	Restart      func()
	UseEscapePod func()
	UseIP        func(port int) error
}

var Server ServerControls

var ErrNoLanguages = errors.New("service must be vosk or whisper")
var ErrBadLanguage = errors.New("language not valid")

func restartServer(r *http.Request) (any, error) {
	Server.Restart()
	return nil, nil
}

func setConnection(r *http.Request) (any, error) {
	var request ConnectionConfig
	if err := readJSON(r, &request); err != nil {
		return nil, err
	}
	switch request.Mode {
	case modeEscapePod:
		Server.UseEscapePod()
		return nil, nil
	case modeIP:
		if request.Port < 1 || request.Port > 65535 {
			return nil, badRequest("invalid_port", "the port must be between 1 and 65535")
		}
		return nil, Server.UseIP(request.Port)
	}
	return nil, badRequest("invalid_mode", "the mode must be "+modeEscapePod+" or "+modeIP)
}

func setLanguage(r *http.Request) (any, error) {
	var request struct {
		Language string `json:"language"`
	}
	if err := readJSON(r, &request); err != nil {
		return nil, err
	}
	downloading, err := ChangeLanguage(request.Language)
	if errors.Is(err, ErrBadLanguage) {
		return nil, badRequest("invalid_language", err.Error())
	}
	if errors.Is(err, ErrNoLanguages) {
		return nil, &Error{http.StatusConflict, "language_fixed", err.Error()}
	}
	if errors.Is(err, localization.ErrDownloading) {
		return nil, &Error{http.StatusConflict, "already_downloading", err.Error()}
	}
	if err != nil {
		return nil, err
	}
	if downloading {
		return progress.Get(localization.LanguageTask), nil
	}
	return progress.Task{State: progress.Done, Message: "Language changed"}, nil
}

func ChangeLanguage(language string) (downloading bool, err error) {
	service := vars.Config().STT.Service
	if service != "vosk" && service != "whisper.cpp" {
		return false, ErrNoLanguages
	}
	if !slices.Contains(localization.ValidVoskModels, language) {
		return false, ErrBadLanguage
	}
	if service == "vosk" && !vars.IsVoskModelDownloaded(language) {
		return true, localization.StartVoskDownload(language)
	}
	err = localization.SwitchLanguage(language)
	if err == nil {
		logger.Println("Reloaded voice processor successfully")
		return false, nil
	}
	logger.Println("Error switching language: " + err.Error())
	if service == "vosk" {
		return true, localization.StartVoskDownload(language)
	}
	return false, errors.New("the language could not be loaded, check the logs")
}
