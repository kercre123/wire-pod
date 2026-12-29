package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/kercre123/wire-pod/chipper/pkg/logger"
	"github.com/kercre123/wire-pod/chipper/pkg/progress"
	"github.com/kercre123/wire-pod/chipper/pkg/wirepod/sdkapp"
)

const eventInterval = time.Second / 2

type eventStream struct {
	w            http.ResponseWriter
	sent         map[string]string
	requestsSeen int
	fullSeen     int
}

type logEvent struct {
	logLines
	Replace bool `json:"replace"`
}

type serverEvent struct {
	Running bool `json:"running"`
}

type stimEvent struct {
	ESN   string  `json:"esn"`
	Value float32 `json:"value"`
	Error string  `json:"error,omitempty"`
}

func streamEvents(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, &Error{http.StatusInternalServerError, "no_streaming", "this connection can't stream events"})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	stream := &eventStream{w: w, sent: map[string]string{}}
	stream.sendLogs(true)
	stream.sendState()
	flusher.Flush()

	robot, stopStim := stream.watchStim(r.URL.Query().Get("stim"))
	defer stopStim()
	ticker := time.NewTicker(eventInterval)
	defer ticker.Stop()
	for {
		stream.sendLogs(false)
		stream.sendState()
		if robot != nil && !stream.sendStim(robot) {
			robot = nil
		}
		flusher.Flush()
		select {
		case <-r.Context().Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *eventStream) send(name string, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		return
	}
	fmt.Fprintf(s.w, "event: %s\ndata: %s\n\n", name, body)
}

func (s *eventStream) sendIfChanged(name string, value any) {
	body, err := json.Marshal(value)
	if err != nil || s.sent[name] == string(body) {
		return
	}
	s.sent[name] = string(body)
	s.send(name, value)
}

func (s *eventStream) sendState() {
	s.sendIfChanged("robots", robotsForEvents())
	s.sendIfChanged("server", serverEvent{Running: Server.Running()})
	s.sendIfChanged("tasks", progress.All())
}

func (s *eventStream) sendLogs(replace bool) {
	event := logEvent{Replace: replace}
	event.Requests, s.requestsSeen = logger.LogsAfter(s.requestsSeen)
	event.Full, s.fullSeen = logger.DebugLogsAfter(s.fullSeen)
	if replace || len(event.Requests) > 0 || len(event.Full) > 0 {
		s.send("log", event)
	}
}

func (s *eventStream) watchStim(esn string) (*sdkapp.Robot, func()) {
	if esn == "" {
		return nil, func() {}
	}
	robot, err := sdkapp.Connect(esn)
	if err != nil {
		s.send("stim", stimEvent{ESN: esn, Error: robotError(err).Error()})
		return nil, func() {}
	}
	return robot, robot.WatchStim()
}

func (s *eventStream) sendStim(robot *sdkapp.Robot) bool {
	if !robot.StimRunning() {
		s.send("stim", stimEvent{ESN: robot.ESN, Error: "the robot stopped sending it"})
		return false
	}
	robot.KeepAlive()
	s.send("stim", stimEvent{ESN: robot.ESN, Value: robot.StimState()})
	return true
}

func robotsForEvents() []sdkapp.RobotInfo {
	robots := sdkapp.ListRobots()
	for i := range robots {
		if robots[i].Active {
			robots[i].SecondsSeen = 0
		} else if robots[i].SecondsSeen >= 60 {
			robots[i].SecondsSeen -= robots[i].SecondsSeen % 60
		}
	}
	return robots
}
