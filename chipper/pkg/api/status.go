package api

import (
	"net/http"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/kercre123/wire-pod/chipper/pkg/logger"
	"github.com/kercre123/wire-pod/chipper/pkg/vars"
	"github.com/kercre123/wire-pod/chipper/pkg/wirepod/localization"
)

var startTime = time.Now()

type Status struct {
	Running   bool     `json:"running"`
	Uptime    int      `json:"uptime"`
	Version   string   `json:"version"`
	Platform  string   `json:"platform"`
	Address   string   `json:"address"`
	WebPort   string   `json:"web_port"`
	Languages []string `json:"downloaded_languages"`
}

func installedVersion() string {
	version, err := os.ReadFile(vars.VersionFile)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(version))
}

func getStatus(r *http.Request) (any, error) {
	version := installedVersion()
	if version == "" {
		version = vars.CommitSHA
	}
	languages := []string{}
	for _, language := range localization.ValidVoskModels {
		if vars.IsVoskModelDownloaded(language) {
			languages = append(languages, language)
		}
	}
	return Status{
		Running:   Server.Running(),
		Uptime:    int(time.Since(startTime).Seconds()),
		Version:   version,
		Platform:  runtime.GOOS + "/" + runtime.GOARCH,
		Address:   vars.GetOutboundIP().String(),
		WebPort:   vars.WebPort,
		Languages: languages,
	}, nil
}

type logLines struct {
	Requests []string `json:"requests"`
	Full     []string `json:"full"`
}

func getLogs(r *http.Request) (any, error) {
	requests, _ := logger.LogsAfter(0)
	full, _ := logger.DebugLogsAfter(0)
	return logLines{Requests: requests, Full: full}, nil
}
