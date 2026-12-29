package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/kercre123/wire-pod/chipper/pkg/botconn"
	"github.com/kercre123/wire-pod/chipper/pkg/vars"
	"github.com/kercre123/wire-pod/chipper/pkg/wirepod/sdkapp"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const (
	maxSpeechLength = 599
	maxAudioSize    = 32 << 20
	maxVolume       = 5
	maxEyeColor     = 6
)

type robotHandler func(robot *sdkapp.Robot, r *http.Request) (any, error)

func withRobot(h robotHandler) handler {
	return func(r *http.Request) (any, error) {
		robot, err := sdkapp.Connect(r.PathValue("esn"))
		if err != nil {
			return nil, robotError(err)
		}
		result, err := h(robot, r)
		if err != nil {
			return nil, robotError(err)
		}
		return result, nil
	}
}

func robotError(err error) error {
	var apiErr *Error
	if errors.As(err, &apiErr) {
		return err
	}
	if errors.Is(err, botconn.ErrUnknownRobot) {
		return notFound("robot_not_found", "wire-pod doesn't know this robot")
	}
	message := err.Error()
	if grpcErr, ok := status.FromError(err); ok {
		message = grpcErr.Message()
	}
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded:
		return &Error{http.StatusBadGateway, "robot_offline", "the robot didn't answer: " + message}
	case codes.Unauthenticated, codes.PermissionDenied:
		return &Error{http.StatusBadGateway, "robot_refused", "the robot refused the connection: " + message}
	}
	return &Error{http.StatusBadGateway, "robot_error", message}
}

func readID(r *http.Request) (int32, error) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 32)
	if err != nil {
		return 0, badRequest("invalid_id", "the ID must be a number")
	}
	return int32(id), nil
}

func robotExists(esn string) bool {
	_, err := botconn.Lookup(esn)
	return err == nil
}

func listRobots(r *http.Request) (any, error) {
	return sdkapp.ListRobots(), nil
}

func renameRobot(r *http.Request) (any, error) {
	var request struct {
		DisplayName *string `json:"display_name"`
	}
	if err := readJSON(r, &request); err != nil {
		return nil, err
	}
	esn := r.PathValue("esn")
	if !robotExists(esn) {
		return nil, robotError(botconn.ErrUnknownRobot)
	}
	if request.DisplayName == nil {
		return nil, badRequest("missing_field", "display_name is required")
	}
	name := strings.TrimSpace(*request.DisplayName)
	if name != "" && !vars.ValidDisplayName(name) {
		return nil, badRequest("invalid_name", fmt.Sprintf("the name can be up to %d characters", vars.MaxDisplayNameLen))
	}
	return nil, vars.SetBotDisplayName(esn, name)
}

func deleteRobot(r *http.Request) (any, error) {
	esn := r.PathValue("esn")
	if !robotExists(esn) {
		return nil, robotError(botconn.ErrUnknownRobot)
	}
	return nil, sdkapp.DeleteRobot(esn)
}

func jdocResult(doc json.RawMessage, err error) (any, error) {
	if err != nil {
		return nil, err
	}
	if !json.Valid(doc) {
		return nil, errors.New("the robot sent back something unreadable")
	}
	return doc, nil
}

func getSettings(robot *sdkapp.Robot, r *http.Request) (any, error) {
	return jdocResult(robot.Settings())
}

func getStats(robot *sdkapp.Robot, r *http.Request) (any, error) {
	return jdocResult(robot.Stats())
}

func getBattery(robot *sdkapp.Robot, r *http.Request) (any, error) {
	battery, err := robot.Battery()
	if err != nil {
		return nil, err
	}
	return battery, nil
}

func changeSettings(robot *sdkapp.Robot, r *http.Request) (any, error) {
	var change sdkapp.SettingsChange
	if err := readJSON(r, &change); err != nil {
		return nil, err
	}
	if change == (sdkapp.SettingsChange{}) {
		return nil, badRequest("no_changes", "no settings were given")
	}
	if err := checkSettings(change); err != nil {
		return nil, err
	}
	return nil, robot.ChangeSettings(change)
}

func checkSettings(change sdkapp.SettingsChange) error {
	if change.Volume != nil && (*change.Volume < 0 || *change.Volume > maxVolume) {
		return badRequest("invalid_volume", "the volume must be between 0 and 5")
	}
	if change.EyeColor != nil && (*change.EyeColor < 0 || *change.EyeColor > maxEyeColor) {
		return badRequest("invalid_eye_color", "the eye color must be between 0 and 6")
	}
	if change.ButtonWakeword != nil && *change.ButtonWakeword != 0 && *change.ButtonWakeword != 1 {
		return badRequest("invalid_button", "the button must be 0 (Hey Vector) or 1 (Alexa)")
	}
	eyes := change.CustomEyeColor
	if eyes != nil && eyes.Enabled && (!isFraction(eyes.Hue) || !isFraction(eyes.Saturation)) {
		return badRequest("invalid_eye_color", "the hue and saturation must be between 0 and 1")
	}
	return nil
}

func isFraction(value *float64) bool {
	return value != nil && *value >= 0 && *value <= 1
}

func say(robot *sdkapp.Robot, r *http.Request) (any, error) {
	var request struct {
		Text string `json:"text"`
	}
	if err := readJSON(r, &request); err != nil {
		return nil, err
	}
	if strings.TrimSpace(request.Text) == "" {
		return nil, badRequest("missing_field", "there's nothing to say")
	}
	if len([]rune(request.Text)) > maxSpeechLength {
		return nil, badRequest("text_too_long", "the text can be up to 599 characters")
	}
	return nil, robot.Say(request.Text)
}

func playAudio(robot *sdkapp.Robot, r *http.Request) (any, error) {
	if r.Header.Get("Content-Type") != "audio/wav" {
		return nil, &Error{http.StatusUnsupportedMediaType, "not_wav", "the audio must be sent as audio/wav"}
	}
	audio, err := io.ReadAll(io.LimitReader(r.Body, maxAudioSize+1))
	if err != nil {
		return nil, badRequest("invalid_body", "couldn't read the audio: "+err.Error())
	}
	if len(audio) > maxAudioSize {
		return nil, &Error{http.StatusRequestEntityTooLarge, "audio_too_large", "the audio is too large"}
	}
	return nil, robot.PlayAudio(audio)
}

func sendIntent(robot *sdkapp.Robot, r *http.Request) (any, error) {
	var request struct {
		Intent    string `json:"intent"`
		Parameter string `json:"parameter"`
	}
	if err := readJSON(r, &request); err != nil {
		return nil, err
	}
	if request.Intent == "" {
		return nil, badRequest("missing_field", "an intent is required")
	}
	return nil, robot.SendIntent(request.Intent, request.Parameter)
}

func wake(robot *sdkapp.Robot, r *http.Request) (any, error) {
	return nil, robot.PressWakeButton()
}

func drive(robot *sdkapp.Robot, r *http.Request) (any, error) {
	var motion sdkapp.Motion
	if err := readJSON(r, &motion); err != nil {
		return nil, err
	}
	return nil, robot.Drive(motion)
}

func takeControl(robot *sdkapp.Robot, r *http.Request) (any, error) {
	return nil, robot.TakeControl()
}

func releaseControl(robot *sdkapp.Robot, r *http.Request) (any, error) {
	return nil, robot.ReleaseControl()
}

func setMirror(robot *sdkapp.Robot, r *http.Request) (any, error) {
	var request struct {
		Enabled bool `json:"enabled"`
	}
	if err := readJSON(r, &request); err != nil {
		return nil, err
	}
	return nil, robot.SetMirrorMode(request.Enabled)
}

func setAlexa(robot *sdkapp.Robot, r *http.Request) (any, error) {
	var request struct {
		SignedIn bool `json:"signed_in"`
	}
	if err := readJSON(r, &request); err != nil {
		return nil, err
	}
	return nil, robot.SetAlexa(request.SignedIn)
}

type Face struct {
	ID   int32  `json:"id"`
	Name string `json:"name"`
}

func listFaces(robot *sdkapp.Robot, r *http.Request) (any, error) {
	known, err := robot.Faces()
	if err != nil {
		return nil, err
	}
	faces := []Face{}
	for _, face := range known {
		faces = append(faces, Face{ID: face.FaceId, Name: face.Name})
	}
	return faces, nil
}

func readFaceName(r *http.Request) (string, error) {
	var request struct {
		Name string `json:"name"`
	}
	if err := readJSON(r, &request); err != nil {
		return "", err
	}
	name := strings.TrimSpace(request.Name)
	if name == "" {
		return "", badRequest("missing_field", "a name is required")
	}
	return name, nil
}

func addFace(robot *sdkapp.Robot, r *http.Request) (any, error) {
	name, err := readFaceName(r)
	if err != nil {
		return nil, err
	}
	return nil, robot.SendIntent("intent_meet_victor", name)
}

func renameFace(robot *sdkapp.Robot, r *http.Request) (any, error) {
	id, err := readID(r)
	if err != nil {
		return nil, err
	}
	name, err := readFaceName(r)
	if err != nil {
		return nil, err
	}
	faces, err := robot.Faces()
	if err != nil {
		return nil, err
	}
	for _, face := range faces {
		if face.FaceId == id {
			return nil, robot.RenameFace(id, face.Name, name)
		}
	}
	return nil, notFound("face_not_found", "the robot doesn't know this face anymore")
}

func deleteFace(robot *sdkapp.Robot, r *http.Request) (any, error) {
	id, err := readID(r)
	if err != nil {
		return nil, err
	}
	return nil, robot.DeleteFace(id)
}

func listPhotos(robot *sdkapp.Robot, r *http.Request) (any, error) {
	photos, err := robot.Photos()
	if err != nil {
		return nil, err
	}
	return photos, nil
}

func deletePhoto(robot *sdkapp.Robot, r *http.Request) (any, error) {
	id, err := readID(r)
	if err != nil {
		return nil, err
	}
	return nil, robot.DeletePhoto(uint32(id))
}

func servePhoto(w http.ResponseWriter, r *http.Request) {
	serveImage(w, r, (*sdkapp.Robot).Photo)
}

func serveThumbnail(w http.ResponseWriter, r *http.Request) {
	serveImage(w, r, (*sdkapp.Robot).Thumbnail)
}

func serveImage(w http.ResponseWriter, r *http.Request, get func(robot *sdkapp.Robot, id uint32) ([]byte, error)) {
	id, err := readID(r)
	if err != nil {
		writeError(w, err)
		return
	}
	robot, err := sdkapp.Connect(r.PathValue("esn"))
	if err != nil {
		writeError(w, robotError(err))
		return
	}
	image, err := get(robot, uint32(id))
	if err != nil {
		writeError(w, robotError(err))
		return
	}
	if len(image) == 0 {
		writeError(w, notFound("photo_not_found", "the robot doesn't have this photo anymore"))
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(image))
	w.Write(image)
}

func serveCamera(w http.ResponseWriter, r *http.Request) {
	robot, err := sdkapp.Connect(r.PathValue("esn"))
	if err != nil {
		writeError(w, robotError(err))
		return
	}
	robot.StreamCamera(w, r)
}
