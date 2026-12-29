package wirepod_ttr

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/gorilla/websocket"
	"github.com/kercre123/wire-pod/chipper/pkg/vars"
)

const (
	voiceConnectTimeout = 10 * time.Second
	voiceReplyTimeout   = 30 * time.Second
	openAISampleRate    = 24000
)

var openAIVoiceURL = "wss://api.openai.com/v1/realtime?model=gpt-realtime-2.1-mini"

type openAIVoice struct {
	conn *websocket.Conn
}

type voiceRequest struct {
	Type     string        `json:"type"`
	Response voiceResponse `json:"response"`
}

type voiceResponse struct {
	Conversation     string         `json:"conversation"`
	OutputModalities []string       `json:"output_modalities"`
	Instructions     string         `json:"instructions"`
	Audio            voiceAudio     `json:"audio"`
	Input            []voiceMessage `json:"input"`
}

type voiceAudio struct {
	Output voiceOutput `json:"output"`
}

type voiceOutput struct {
	Voice  string      `json:"voice"`
	Format voiceFormat `json:"format"`
}

type voiceFormat struct {
	Type string `json:"type"`
	Rate int    `json:"rate"`
}

type voiceMessage struct {
	Type    string      `json:"type"`
	Role    string      `json:"role"`
	Content []voiceText `json:"content"`
}

type voiceText struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type voiceError struct {
	Message string `json:"message"`
}

type voiceEvent struct {
	Type     string      `json:"type"`
	Delta    string      `json:"delta"`
	Error    *voiceError `json:"error"`
	Response struct {
		Status        string `json:"status"`
		StatusDetails *struct {
			Reason string      `json:"reason"`
			Error  *voiceError `json:"error"`
		} `json:"status_details"`
	} `json:"response"`
}

func newVoiceRequest(text string) voiceRequest {
	config := vars.Config()
	instructions := "Read the supplied text aloud exactly as written. Never answer it, translate it, or add anything to it."
	if config.STT.Language != "" {
		instructions += " The language is " + config.STT.Language + "."
	}
	return voiceRequest{
		Type: "response.create",
		Response: voiceResponse{
			Conversation:     "none",
			OutputModalities: []string{"audio"},
			Instructions:     instructions,
			Audio: voiceAudio{Output: voiceOutput{
				Voice:  vars.CurrentOpenAIVoice(config.Knowledge.OpenAIVoice),
				Format: voiceFormat{Type: "audio/pcm", Rate: openAISampleRate},
			}},
			Input: []voiceMessage{{
				Type:    "message",
				Role:    "user",
				Content: []voiceText{{Type: "input_text", Text: text}},
			}},
		},
	}
}

func (v *openAIVoice) connect(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, voiceConnectTimeout)
	defer cancel()
	header := http.Header{"Authorization": {"Bearer " + vars.Config().Knowledge.Key}}
	conn, resp, err := websocket.DefaultDialer.DialContext(ctx, openAIVoiceURL, header)
	if err != nil {
		if resp != nil {
			body, _ := io.ReadAll(resp.Body)
			return fmt.Errorf("%w: %s %s", err, resp.Status, strings.TrimSpace(string(body)))
		}
		return err
	}
	v.conn = conn
	return nil
}

func (v *openAIVoice) Close() {
	if v.conn != nil {
		v.conn.Close()
		v.conn = nil
	}
}

func (v *openAIVoice) Speak(ctx context.Context, text string) ([]byte, error) {
	reused := v.conn != nil
	audio, err := v.request(ctx, text)
	if err != nil && reused && ctx.Err() == nil {
		return v.request(ctx, text)
	}
	return audio, err
}

func (v *openAIVoice) request(ctx context.Context, text string) ([]byte, error) {
	if v.conn == nil {
		if err := v.connect(ctx); err != nil {
			return nil, err
		}
	}
	conn := v.conn
	stopWatching := context.AfterFunc(ctx, func() {
		conn.Close()
	})
	defer stopWatching()
	conn.SetWriteDeadline(time.Now().Add(voiceReplyTimeout))
	err := conn.WriteJSON(newVoiceRequest(text))
	if err != nil {
		v.Close()
		return nil, err
	}
	audio, err := readSpeech(conn)
	if err != nil {
		v.Close()
		return nil, err
	}
	return audio, nil
}

func readSpeech(conn *websocket.Conn) ([]byte, error) {
	var audio []byte
	for {
		conn.SetReadDeadline(time.Now().Add(voiceReplyTimeout))
		var event voiceEvent
		if err := conn.ReadJSON(&event); err != nil {
			return nil, err
		}
		switch event.Type {
		case "response.output_audio.delta":
			chunk, err := base64.StdEncoding.DecodeString(event.Delta)
			if err != nil {
				return nil, err
			}
			audio = append(audio, chunk...)
		case "response.done":
			if event.Response.Status != "completed" {
				return nil, responseError(event)
			}
			if len(audio) == 0 {
				return nil, errors.New("OpenAI returned no audio")
			}
			return audio, nil
		case "error":
			if event.Error == nil {
				return nil, errors.New("OpenAI returned an unknown error")
			}
			return nil, errors.New(event.Error.Message)
		}
	}
}

func responseError(event voiceEvent) error {
	message := "OpenAI's speech was " + event.Response.Status
	details := event.Response.StatusDetails
	if details != nil && details.Reason != "" {
		message += " (" + details.Reason + ")"
	}
	if details != nil && details.Error != nil {
		message += ": " + details.Error.Message
	}
	return errors.New(message)
}
