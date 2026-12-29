package api

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"

	"github.com/kercre123/wire-pod/chipper/pkg/logger"
)

const maxBodySize = 1 << 20

type Error struct {
	Status  int    `json:"-"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	return e.Message
}

func badRequest(code, message string) error {
	return &Error{http.StatusBadRequest, code, message}
}

func notFound(code, message string) error {
	return &Error{http.StatusNotFound, code, message}
}

type handler func(r *http.Request) (any, error)

func (h handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	result, err := h(r)
	if err != nil {
		writeError(w, err)
		return
	}
	if result == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		logger.Println("API: couldn't encode a response: " + err.Error())
		status = http.StatusInternalServerError
		body = []byte(`{"error":{"code":"internal","message":"couldn't encode the response"}}`)
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(body)
}

func writeError(w http.ResponseWriter, err error) {
	var apiErr *Error
	if !errors.As(err, &apiErr) {
		apiErr = &Error{http.StatusInternalServerError, "internal", err.Error()}
	}
	writeJSON(w, apiErr.Status, map[string]*Error{"error": apiErr})
}

func readJSON(r *http.Request, value any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return &Error{http.StatusUnsupportedMediaType, "not_json", "the content type must be application/json"}
	}
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxBodySize))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		return badRequest("invalid_body", "couldn't read the request: "+err.Error())
	}
	return nil
}

func Handler() http.Handler {
	mux := http.NewServeMux()
	handle := func(pattern string, h handler) {
		mux.Handle(pattern, h)
	}

	handle("GET /api/v1/status", getStatus)
	handle("GET /api/v1/updates", getUpdates)
	handle("GET /api/v1/logs", getLogs)
	mux.HandleFunc("GET /api/v1/events", streamEvents)

	handle("POST /api/v1/server/restart", restartServer)
	handle("PUT /api/v1/server/connection", setConnection)
	handle("PUT /api/v1/server/language", setLanguage)

	handle("GET /api/v1/config", getConfig)
	handle("PATCH /api/v1/config", changeConfig)
	handle("POST /api/v1/knowledge/models", listKnowledgeModels)
	handle("DELETE /api/v1/knowledge/chats", deleteChats)

	handle("GET /api/v1/commands", listCommands)
	handle("POST /api/v1/commands", addCommand)
	handle("PUT /api/v1/commands/{id}", replaceCommand)
	handle("DELETE /api/v1/commands/{id}", deleteCommand)

	handle("GET /api/v1/robots", listRobots)
	handle("PATCH /api/v1/robots/{esn}", renameRobot)
	handle("DELETE /api/v1/robots/{esn}", deleteRobot)
	handle("GET /api/v1/robots/{esn}/settings", withRobot(getSettings))
	handle("PATCH /api/v1/robots/{esn}/settings", withRobot(changeSettings))
	handle("GET /api/v1/robots/{esn}/stats", withRobot(getStats))
	handle("GET /api/v1/robots/{esn}/battery", withRobot(getBattery))
	handle("POST /api/v1/robots/{esn}/say", withRobot(say))
	handle("POST /api/v1/robots/{esn}/audio", withRobot(playAudio))
	handle("POST /api/v1/robots/{esn}/intent", withRobot(sendIntent))
	handle("POST /api/v1/robots/{esn}/wake", withRobot(wake))
	handle("POST /api/v1/robots/{esn}/drive", withRobot(drive))
	handle("PUT /api/v1/robots/{esn}/control", withRobot(takeControl))
	handle("DELETE /api/v1/robots/{esn}/control", withRobot(releaseControl))
	handle("PUT /api/v1/robots/{esn}/mirror", withRobot(setMirror))
	handle("PUT /api/v1/robots/{esn}/alexa", withRobot(setAlexa))
	handle("GET /api/v1/robots/{esn}/faces", withRobot(listFaces))
	handle("POST /api/v1/robots/{esn}/faces", withRobot(addFace))
	handle("PATCH /api/v1/robots/{esn}/faces/{id}", withRobot(renameFace))
	handle("DELETE /api/v1/robots/{esn}/faces/{id}", withRobot(deleteFace))
	handle("GET /api/v1/robots/{esn}/photos", withRobot(listPhotos))
	handle("DELETE /api/v1/robots/{esn}/photos/{id}", withRobot(deletePhoto))
	mux.HandleFunc("GET /api/v1/robots/{esn}/photos/{id}", servePhoto)
	mux.HandleFunc("GET /api/v1/robots/{esn}/photos/{id}/thumbnail", serveThumbnail)
	mux.HandleFunc("GET /api/v1/robots/{esn}/camera", serveCamera)

	handle("POST /api/v1/setup/ssh", startSSHSetup)
	handle("POST /api/v1/setup/ble/start", startBLE)
	handle("POST /api/v1/setup/ble/stop", stopBLE)
	handle("POST /api/v1/setup/ble/scan", scanRobots)
	handle("POST /api/v1/setup/ble/connect", connectRobot)
	handle("POST /api/v1/setup/ble/pin", enterPin)
	handle("GET /api/v1/setup/ble/robot", getRobotState)
	handle("POST /api/v1/setup/ble/wifi/scan", scanWifi)
	handle("POST /api/v1/setup/ble/wifi", connectWifi)
	handle("POST /api/v1/setup/ble/ota", startOTA)
	handle("DELETE /api/v1/setup/ble/ota", cancelOTA)
	handle("POST /api/v1/setup/ble/ssh", startDevSetup)
	handle("POST /api/v1/setup/ble/authenticate", authenticate)
	handle("POST /api/v1/setup/ble/finish", finishSetup)

	handle("/api/v1/", func(r *http.Request) (any, error) {
		return nil, notFound("no_such_endpoint", "there's no "+r.Method+" "+r.URL.Path)
	})
	return mux
}
