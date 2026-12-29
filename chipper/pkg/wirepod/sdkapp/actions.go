package sdkapp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/fforchino/vector-go-sdk/pkg/vectorpb"
	"github.com/kercre123/wire-pod/chipper/pkg/logger"
	"github.com/kercre123/wire-pod/chipper/pkg/vars"
)

const (
	callTimeout   = 15 * time.Second
	speechTimeout = 2 * time.Minute
	wakeButtonURL = "/consolevarset?key=FakeButtonPressType&value=singlePressDetected"
)

const (
	audioChunkSize  = 1024
	audioChunkDelay = 60 * time.Millisecond
	audioFrameRate  = 8000
)

var errNoJdocs = errors.New("bot returned no jdocs")

func Connect(esn string) (*Robot, error) {
	return getRobot(esn)
}

func Disconnect(robot *Robot) {
	removeRobot(robot)
}

func (r *Robot) withTimeout(timeout time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Ctx, timeout)
}

func (r *Robot) Say(text string) error {
	ctx, cancel := r.withTimeout(speechTimeout)
	defer cancel()
	_, err := r.Vector.Conn.SayText(ctx, &vectorpb.SayTextRequest{
		DurationScalar: 1,
		UseVectorVoice: true,
		Text:           text,
	})
	return err
}

func (r *Robot) SendIntent(intent, param string) error {
	ctx, cancel := r.withTimeout(callTimeout)
	defer cancel()
	_, err := r.Vector.Conn.AppIntent(ctx, &vectorpb.AppIntentRequest{Intent: intent, Param: param})
	return err
}

func (r *Robot) SetAlexa(signedIn bool) error {
	ctx, cancel := r.withTimeout(callTimeout)
	defer cancel()
	_, err := r.Vector.Conn.AlexaOptIn(ctx, &vectorpb.AlexaOptInRequest{OptIn: signedIn})
	return err
}

func (r *Robot) SetMirrorMode(enable bool) error {
	ctx, cancel := r.withTimeout(callTimeout)
	defer cancel()
	_, err := r.Vector.Conn.EnableMirrorMode(ctx, &vectorpb.EnableMirrorModeRequest{Enable: enable})
	return err
}

func (r *Robot) Battery() (*vectorpb.BatteryStateResponse, error) {
	ctx, cancel := r.withTimeout(callTimeout)
	defer cancel()
	return r.Vector.Conn.BatteryState(ctx, &vectorpb.BatteryStateRequest{})
}

func (r *Robot) PressWakeButton() error {
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get("http://" + net.JoinHostPort(vars.HostOnly(r.Target), "8889") + wakeButtonURL)
	if err != nil {
		logger.Println("Error pressing the wake button: " + err.Error())
		return errors.New("couldn't reach the robot's console, this needs dev firmware or 2.0.1.6085ep and up")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("the robot's console replied with %s", resp.Status)
	}
	return nil
}

func (r *Robot) Faces() ([]*vectorpb.LoadedKnownFace, error) {
	ctx, cancel := r.withTimeout(callTimeout)
	defer cancel()
	resp, err := r.Vector.Conn.RequestEnrolledNames(ctx, &vectorpb.RequestEnrolledNamesRequest{})
	if err != nil {
		return nil, err
	}
	return resp.Faces, nil
}

func (r *Robot) RenameFace(id int32, oldName, newName string) error {
	ctx, cancel := r.withTimeout(callTimeout)
	defer cancel()
	_, err := r.Vector.Conn.UpdateEnrolledFaceByID(ctx, &vectorpb.UpdateEnrolledFaceByIDRequest{
		FaceId:  id,
		OldName: oldName,
		NewName: newName,
	})
	return err
}

func (r *Robot) DeleteFace(id int32) error {
	ctx, cancel := r.withTimeout(callTimeout)
	defer cancel()
	_, err := r.Vector.Conn.EraseEnrolledFaceByID(ctx, &vectorpb.EraseEnrolledFaceByIDRequest{FaceId: id})
	return err
}

func (r *Robot) Photos() ([]uint32, error) {
	ctx, cancel := r.withTimeout(callTimeout)
	defer cancel()
	resp, err := r.Vector.Conn.PhotosInfo(ctx, &vectorpb.PhotosInfoRequest{})
	if err != nil {
		return nil, err
	}
	ids := []uint32{}
	for _, photo := range resp.PhotoInfos {
		ids = append(ids, photo.PhotoId)
	}
	return ids, nil
}

func (r *Robot) Photo(id uint32) ([]byte, error) {
	ctx, cancel := r.withTimeout(callTimeout)
	defer cancel()
	resp, err := r.Vector.Conn.Photo(ctx, &vectorpb.PhotoRequest{PhotoId: id})
	if err != nil {
		return nil, err
	}
	return resp.Image, nil
}

func (r *Robot) Thumbnail(id uint32) ([]byte, error) {
	ctx, cancel := r.withTimeout(callTimeout)
	defer cancel()
	resp, err := r.Vector.Conn.Thumbnail(ctx, &vectorpb.ThumbnailRequest{PhotoId: id})
	if err != nil {
		return nil, err
	}
	return resp.Image, nil
}

func (r *Robot) DeletePhoto(id uint32) error {
	ctx, cancel := r.withTimeout(callTimeout)
	defer cancel()
	_, err := r.Vector.Conn.DeletePhoto(ctx, &vectorpb.DeletePhotoRequest{PhotoId: id})
	return err
}

func (r *Robot) pullJdoc(kind vectorpb.JdocType) (*vectorpb.Jdoc, error) {
	ctx, cancel := r.withTimeout(callTimeout)
	defer cancel()
	resp, err := r.Vector.Conn.PullJdocs(ctx, &vectorpb.PullJdocsRequest{JdocTypes: []vectorpb.JdocType{kind}})
	if err != nil {
		return nil, err
	}
	if len(resp.NamedJdocs) == 0 || resp.NamedJdocs[0].Doc == nil {
		return nil, errNoJdocs
	}
	return resp.NamedJdocs[0].Doc, nil
}

func (r *Robot) Stats() (json.RawMessage, error) {
	doc, err := r.pullJdoc(vectorpb.JdocType_ROBOT_LIFETIME_STATS)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(doc.JsonDoc), nil
}

func (r *Robot) Settings() (json.RawMessage, error) {
	for try := 0; try < 5; try++ {
		if try > 0 {
			time.Sleep(time.Second / 2)
		}
		doc, err := r.pullJdoc(vectorpb.JdocType_ROBOT_SETTINGS)
		if err != nil {
			return nil, err
		}
		if strings.Contains(doc.JsonDoc, "BStat.ReactedToTriggerWord") {
			continue
		}
		r.saveSettingsJdoc(doc)
		return json.RawMessage(doc.JsonDoc), nil
	}
	logger.Println("Bot refuses to return RobotSettings jdoc...")
	return nil, errors.New("bot refuses to return robotsettings")
}

func (r *Robot) saveSettingsJdoc(doc *vectorpb.Jdoc) {
	thing := "vic:" + r.ESN
	old, exists := vars.GetJdoc(thing, "vic.RobotSettings")
	if exists && old.DocVersion == doc.DocVersion && old.JsonDoc == doc.JsonDoc {
		return
	}
	vars.AddJdoc(thing, "vic.RobotSettings", vars.AJdoc{
		DocVersion: doc.DocVersion,
		FmtVersion: doc.FmtVersion,
		JsonDoc:    doc.JsonDoc,
	})
	logger.Println("Updating vic.RobotSettings (source: sdkapp)")
}

func (r *Robot) PlayAudio(audio []byte) error {
	stream, err := r.Vector.Conn.ExternalAudioStreamPlayback(r.Ctx)
	if err != nil {
		return err
	}
	err = stream.Send(&vectorpb.ExternalAudioStreamRequest{
		AudioRequestType: &vectorpb.ExternalAudioStreamRequest_AudioStreamPrepare{
			AudioStreamPrepare: &vectorpb.ExternalAudioStreamPrepare{
				AudioFrameRate: audioFrameRate,
				AudioVolume:    100,
			},
		},
	})
	if err != nil {
		return err
	}
	for len(audio) >= audioChunkSize {
		err := stream.Send(&vectorpb.ExternalAudioStreamRequest{
			AudioRequestType: &vectorpb.ExternalAudioStreamRequest_AudioStreamChunk{
				AudioStreamChunk: &vectorpb.ExternalAudioStreamChunk{
					AudioChunkSizeBytes: audioChunkSize,
					AudioChunkSamples:   audio[:audioChunkSize],
				},
			},
		})
		if err != nil {
			return err
		}
		audio = audio[audioChunkSize:]
		r.touch()
		time.Sleep(audioChunkDelay)
	}
	return stream.Send(&vectorpb.ExternalAudioStreamRequest{
		AudioRequestType: &vectorpb.ExternalAudioStreamRequest_AudioStreamComplete{
			AudioStreamComplete: &vectorpb.ExternalAudioStreamComplete{},
		},
	})
}
