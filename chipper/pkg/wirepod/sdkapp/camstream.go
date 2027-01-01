package sdkapp

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fforchino/vector-go-sdk/pkg/vectorpb"
	"github.com/kercre123/wire-pod/chipper/pkg/logger"
	"google.golang.org/protobuf/proto"
)

const (
	camControlTimeout      = 3 * time.Second
	camIdleTimeout         = 6 * time.Second
	camStartupTimeout      = 8 * time.Second
	camStartupReprimeStep  = 1200 * time.Millisecond
	camGateSampleTimeout   = 2 * time.Second
	camLingerTimeout       = 300 * time.Millisecond
	camGatewayDrainDelay   = 350 * time.Millisecond
	camRecentFrameTTL      = 500 * time.Millisecond
	camMaxStartupReprimes  = 3
	camMaxFeedAttempts     = 2
	camMaxViewersPerESN    = 16
	camMaxAcquireAttempts  = 4
	camMaxMonitorTicks     = 100000
	camMaxFramesPerSession = 1000000
	camJPEGQuality         = 50
)

// SDKCameraClient abstracts camera streaming RPCs for deterministic HTTP handler testing.
type SDKCameraClient interface {
	IsImageStreamingEnabled(ctx context.Context) (bool, error)
	EnableImageStreaming(ctx context.Context, enable bool) error
	OpenCameraFeed(ctx context.Context) (func() ([]byte, error), error)
}

// SDKCameraGateClient optionally reports sleep state before CameraFeed is opened.
type SDKCameraGateClient interface {
	IsRobotAsleep(ctx context.Context) (asleep bool, known bool)
}

type liveSDKCameraClient struct {
	robotObj *Robot
}

func (c liveSDKCameraClient) IsImageStreamingEnabled(ctx context.Context) (bool, error) {
	if c.robotObj == nil || c.robotObj.Vector == nil {
		return false, context.Canceled
	}
	cctx, cancel := context.WithTimeout(ctx, camControlTimeout)
	defer cancel()
	resp, err := c.robotObj.Vector.Conn.IsImageStreamingEnabled(cctx, &vectorpb.IsImageStreamingEnabledRequest{})
	if err != nil || resp == nil {
		return false, err
	}
	return resp.GetIsImageStreamingEnabled(), nil
}

func buildEnableImageStreamingRequest(enable bool) *vectorpb.EnableImageStreamingRequest {
	if !enable {
		return &vectorpb.EnableImageStreamingRequest{}
	}
	probe := &vectorpb.EnableImageStreamingRequest{Enable: true}
	if b, err := proto.Marshal(probe); err == nil && len(b) > 0 {
		return probe
	}
	// Work around fforchino/vector-go-sdk duplicate varint,1 struct tag on
	// EnableHighResolution, which shadows Enable and marshals Enable:true as empty.
	req := &vectorpb.EnableImageStreamingRequest{}
	req.ProtoReflect().SetUnknown([]byte{0x08, 0x01})
	return req
}

func (c liveSDKCameraClient) EnableImageStreaming(ctx context.Context, enable bool) error {
	if c.robotObj == nil || c.robotObj.Vector == nil {
		return context.Canceled
	}
	cctx, cancel := context.WithTimeout(ctx, camControlTimeout)
	defer cancel()
	_, err := c.robotObj.Vector.Conn.EnableImageStreaming(cctx, buildEnableImageStreamingRequest(enable))
	return err
}

func (c liveSDKCameraClient) OpenCameraFeed(ctx context.Context) (func() ([]byte, error), error) {
	if c.robotObj == nil || c.robotObj.Vector == nil {
		return nil, context.Canceled
	}
	stream, err := c.robotObj.Vector.Conn.CameraFeed(ctx, &vectorpb.CameraFeedRequest{})
	if err != nil {
		return nil, err
	}
	return func() ([]byte, error) {
		resp, recvErr := stream.Recv()
		if recvErr != nil {
			return nil, recvErr
		}
		if resp == nil {
			return nil, nil
		}
		data := resp.GetData()
		if len(data) > 0 {
			c.robotObj.touch()
		}
		return data, nil
	}, nil
}

func (c liveSDKCameraClient) IsRobotAsleep(ctx context.Context) (asleep bool, known bool) {
	if c.robotObj == nil || c.robotObj.Vector == nil {
		return false, false
	}
	gctx, cancel := context.WithTimeout(ctx, camGateSampleTimeout)
	defer cancel()
	strm, err := c.robotObj.Vector.Conn.EventStream(gctx, &vectorpb.EventRequest{
		ListType: &vectorpb.EventRequest_WhiteList{
			WhiteList: &vectorpb.FilterList{List: []string{"robot_state"}},
		},
	})
	if err != nil {
		return false, false
	}
	for i := 0; i < 16; i++ {
		resp, rerr := strm.Recv()
		if rerr != nil {
			break
		}
		if resp == nil || resp.Event == nil {
			continue
		}
		if st := resp.Event.GetRobotState(); st != nil {
			return st.GetStatus()&uint32(vectorpb.RobotStatus_ROBOT_STATUS_CALM_POWER_MODE) != 0, true
		}
	}
	return false, false
}

type camTimings struct {
	idleTimeout                 time.Duration
	startupTimeout              time.Duration
	reprimeStep                 time.Duration
	steadyCheckStep             time.Duration
	lingerDelay                 time.Duration
	gatewayDrainDelay           time.Duration
	unconditionalStartupReprime bool
}

func computeCamTimings(idleTimeout time.Duration) camTimings {
	if idleTimeout <= 0 {
		idleTimeout = camIdleTimeout
	}
	if idleTimeout < time.Second {
		step := idleTimeout / 4
		if step < 10*time.Millisecond {
			step = 10 * time.Millisecond
		}
		return camTimings{
			idleTimeout:                 idleTimeout,
			startupTimeout:              idleTimeout,
			reprimeStep:                 step,
			steadyCheckStep:             step,
			lingerDelay:                 0,
			gatewayDrainDelay:           0,
			unconditionalStartupReprime: false,
		}
	}
	startup := idleTimeout
	if startup < camStartupTimeout {
		startup = camStartupTimeout
	}
	steady := idleTimeout / 3
	if steady < 500*time.Millisecond {
		steady = 500 * time.Millisecond
	}
	return camTimings{
		idleTimeout:                 idleTimeout,
		startupTimeout:              startup,
		reprimeStep:                 camStartupReprimeStep,
		steadyCheckStep:             steady,
		lingerDelay:                 camLingerTimeout,
		gatewayDrainDelay:           camGatewayDrainDelay,
		unconditionalStartupReprime: true,
	}
}

type camSession struct {
	esn     string
	client  SDKCameraClient
	force   bool
	timings camTimings

	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}

	mu              sync.Mutex
	closed          bool
	ownsStreaming   bool
	feedCancel      context.CancelFunc
	subs            map[uint64]chan []byte
	lastJPEG        []byte
	lastFrameAt     time.Time
	frameSeq        uint64
	reprimeCheckSeq uint64
	stopTimer       *time.Timer
	errCode         int
	errMsg          string
	timedOut        atomic.Bool
	reopenRequested atomic.Bool
	reopenTriggered atomic.Bool
}

var (
	camSessionsMu sync.Mutex
	camViewerSeq  uint64
	camSessions   = map[string]*camSession{}
)

func checkDynamicCamGate(ctx context.Context, client SDKCameraClient) (int, string) {
	if gate, ok := client.(SDKCameraGateClient); ok {
		if asleep, known := gate.IsRobotAsleep(ctx); known && asleep {
			return http.StatusConflict, "robot_asleep"
		}
	}
	return 0, ""
}

func acquireCamViewer(
	reqCtx context.Context,
	esn string,
	client SDKCameraClient,
	force bool,
	idleTimeout time.Duration,
) (*camSession, uint64, chan []byte, int, string) {
	for attempt := 0; attempt < camMaxAcquireAttempts; attempt++ {
		if reqCtx.Err() != nil {
			return nil, 0, nil, 0, ""
		}
		camSessionsMu.Lock()
		camViewerSeq++
		subID := camViewerSeq
		sess := camSessions[esn]
		if sess != nil {
			ch, waitDone, code, msg := sess.tryAttachViewer(subID)
			camSessionsMu.Unlock()
			if ch != nil {
				return sess, subID, ch, 0, ""
			}
			if code != 0 {
				return nil, 0, nil, code, msg
			}
			select {
			case <-waitDone:
				continue
			case <-reqCtx.Done():
				return nil, 0, nil, 0, ""
			}
		}
		ch := make(chan []byte, 2)
		sess = newCamSession(esn, client, force, idleTimeout, subID, ch)
		camSessions[esn] = sess
		camSessionsMu.Unlock()
		go sess.run()
		return sess, subID, ch, 0, ""
	}
	return nil, 0, nil, http.StatusServiceUnavailable, "camera_session_busy"
}

func newCamSession(
	esn string,
	client SDKCameraClient,
	force bool,
	idleTimeout time.Duration,
	firstSubID uint64,
	firstCh chan []byte,
) *camSession {
	ctx, cancel := context.WithCancel(context.Background())
	return &camSession{
		esn:     esn,
		client:  client,
		force:   force,
		timings: computeCamTimings(idleTimeout),
		ctx:     ctx,
		cancel:  cancel,
		done:    make(chan struct{}),
		subs:    map[uint64]chan []byte{firstSubID: firstCh},
	}
}

func (s *camSession) tryAttachViewer(subID uint64) (chan []byte, <-chan struct{}, int, string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, s.done, 0, ""
	}
	if s.stopTimer != nil {
		s.stopTimer.Stop()
		s.stopTimer = nil
	}
	if len(s.subs) >= camMaxViewersPerESN {
		return nil, nil, http.StatusServiceUnavailable, "too_many_camera_viewers"
	}
	ch := make(chan []byte, 2)
	if len(s.lastJPEG) > 0 && time.Since(s.lastFrameAt) <= camRecentFrameTTL {
		ch <- s.lastJPEG
	}
	s.subs[subID] = ch
	return ch, nil, 0, ""
}

func (s *camSession) releaseViewer(subID uint64) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.subs, subID)
	if s.closed || len(s.subs) > 0 {
		return
	}
	if s.timings.lingerDelay <= 0 {
		s.closed = true
		s.cancel()
		return
	}
	if s.stopTimer != nil {
		s.stopTimer.Stop()
	}
	s.stopTimer = time.AfterFunc(s.timings.lingerDelay, s.closeIfEmpty)
}

func (s *camSession) closeIfEmpty() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || len(s.subs) > 0 {
		return
	}
	s.closed = true
	s.cancel()
}

func (s *camSession) forceStop(code int, msg string) {
	s.mu.Lock()
	if s.stopTimer != nil {
		s.stopTimer.Stop()
		s.stopTimer = nil
	}
	if code != 0 && s.errCode == 0 {
		s.errCode = code
		s.errMsg = msg
	}
	s.closed = true
	s.cancel()
	s.mu.Unlock()
}

func (s *camSession) setOwnsStreaming(owns bool) {
	s.mu.Lock()
	if owns {
		s.ownsStreaming = true
	}
	s.mu.Unlock()
}

func (s *camSession) setFeedCancel(fn context.CancelFunc) {
	s.mu.Lock()
	s.feedCancel = fn
	s.mu.Unlock()
}

func (s *camSession) requestFeedReopen() {
	if !s.reopenTriggered.CompareAndSwap(false, true) {
		return
	}
	s.reopenRequested.Store(true)
	s.mu.Lock()
	fn := s.feedCancel
	s.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (s *camSession) setError(code int, msg string) {
	s.mu.Lock()
	if s.errCode == 0 {
		s.errCode = code
		s.errMsg = msg
	}
	s.mu.Unlock()
}

func (s *camSession) terminalError() (int, string) {
	if s.timedOut.Load() {
		return http.StatusGatewayTimeout, "camera_frame_timeout"
	}
	s.mu.Lock()
	code, msg := s.errCode, s.errMsg
	s.mu.Unlock()
	if code == 0 {
		return http.StatusBadGateway, "camera_stream_closed"
	}
	return code, msg
}

func (s *camSession) frameStats() (uint64, time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.frameSeq, s.lastFrameAt
}

func (s *camSession) claimMidReprimeCheck(seq uint64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reprimeCheckSeq == seq {
		return false
	}
	s.reprimeCheckSeq = seq
	return true
}

func (s *camSession) publishJPEG(jpg []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.frameSeq++
	s.lastFrameAt = time.Now()
	s.lastJPEG = jpg
	if s.closed {
		return
	}
	for _, ch := range s.subs {
		select {
		case <-ch:
		default:
		}
		ch <- jpg
	}
}

func (s *camSession) reprimeIfDisabled() {
	enabled, err := s.client.IsImageStreamingEnabled(s.ctx)
	if err == nil && !enabled {
		if e := s.client.EnableImageStreaming(s.ctx, true); e == nil {
			s.setOwnsStreaming(true)
			logger.Println(fmt.Sprintf("camstream: re-primed disabled streaming for %s", s.esn))
		}
	}
}

func (s *camSession) reprimeStartup(reprimeNum int) {
	enabled, err := s.client.IsImageStreamingEnabled(s.ctx)
	wasDisabled := err == nil && !enabled
	if wasDisabled {
		e := s.client.EnableImageStreaming(s.ctx, true)
		if e == nil {
			s.setOwnsStreaming(true)
		}
		logger.Println(fmt.Sprintf("camstream: startup reprime #%d (was disabled, enableErr=%v) for %s", reprimeNum, e, s.esn))
	} else if s.timings.unconditionalStartupReprime || reprimeNum >= 2 {
		e := s.client.EnableImageStreaming(s.ctx, true)
		logger.Println(fmt.Sprintf("camstream: startup reprime #%d (unconditional, enabled=%v, checkErr=%v, enableErr=%v) for %s", reprimeNum, enabled, err, e, s.esn))
	}
	if (reprimeNum == 2 && !wasDisabled) || reprimeNum == 3 {
		s.requestFeedReopen()
	}
}

func (s *camSession) checkMonitorTick(startedAt time.Time, startupReprimes *int) bool {
	seq, lastAt := s.frameStats()
	if seq == 0 {
		if time.Since(startedAt) >= s.timings.startupTimeout {
			logger.Println(fmt.Sprintf("camstream: startup frame timeout for %s after %s", s.esn, time.Since(startedAt)))
			s.timedOut.Store(true)
			s.forceStop(http.StatusGatewayTimeout, "camera_frame_timeout")
			return false
		}
		if *startupReprimes < camMaxStartupReprimes {
			*startupReprimes++
			s.reprimeStartup(*startupReprimes)
		}
		return true
	}
	since := time.Since(lastAt)
	if since >= s.timings.idleTimeout {
		logger.Println(fmt.Sprintf("camstream: idle frame timeout for %s after %s", s.esn, since))
		s.timedOut.Store(true)
		s.forceStop(http.StatusGatewayTimeout, "camera_frame_timeout")
		return false
	}
	if since >= s.timings.steadyCheckStep && s.claimMidReprimeCheck(seq) {
		s.reprimeIfDisabled()
	}
	return true
}

func (s *camSession) monitorLoop() {
	startedAt := time.Now()
	startupReprimes := 0
	for tick := 0; tick < camMaxMonitorTicks; tick++ {
		seq, _ := s.frameStats()
		wait := s.timings.reprimeStep
		if seq > 0 {
			wait = s.timings.steadyCheckStep
		}
		timer := time.NewTimer(wait)
		select {
		case <-s.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if !s.checkMonitorTick(startedAt, &startupReprimes) {
			return
		}
	}
}

func (s *camSession) drainAndDisableStreaming(hadFrames bool) {
	if hadFrames && s.timings.gatewayDrainDelay > 0 {
		time.Sleep(s.timings.gatewayDrainDelay)
	}
	dctx, dcancel := context.WithTimeout(context.Background(), camControlTimeout)
	defer dcancel()
	enabled, err := s.client.IsImageStreamingEnabled(dctx)
	if err != nil || enabled {
		_ = s.client.EnableImageStreaming(dctx, false)
	}
}

func (s *camSession) cleanup() {
	s.mu.Lock()
	if s.stopTimer != nil {
		s.stopTimer.Stop()
		s.stopTimer = nil
	}
	s.closed = true
	shouldDisable := s.ownsStreaming
	hadFrames := s.frameSeq > 0
	subs := s.subs
	s.subs = nil
	feedCancel := s.feedCancel
	s.feedCancel = nil
	s.mu.Unlock()

	if feedCancel != nil {
		feedCancel()
	}
	for _, ch := range subs {
		close(ch)
	}
	if shouldDisable {
		s.drainAndDisableStreaming(hadFrames)
	}

	camSessionsMu.Lock()
	if camSessions[s.esn] == s {
		delete(camSessions, s.esn)
	}
	camSessionsMu.Unlock()
	close(s.done)
}

func (s *camSession) openAndPumpFeed(attempt int) (reopen bool, recvErr error) {
	feedCtx, feedCancel := context.WithCancel(s.ctx)
	s.setFeedCancel(feedCancel)
	recv, err := s.client.OpenCameraFeed(feedCtx)
	if err != nil {
		feedCancel()
		return false, err
	}
	recvErr = s.pumpFrames(recv)
	feedCancel()
	if s.ctx.Err() == nil && s.reopenRequested.CompareAndSwap(true, false) && attempt+1 < camMaxFeedAttempts {
		logger.Println("camstream: reopening CameraFeed for " + s.esn + " after zero-frame startup")
		_ = s.client.EnableImageStreaming(s.ctx, true)
		return true, nil
	}
	return false, recvErr
}

func (s *camSession) run() {
	defer s.cleanup()
	wasEnabled, checkErr := s.client.IsImageStreamingEnabled(s.ctx)
	if err := s.client.EnableImageStreaming(s.ctx, true); err != nil {
		s.setError(http.StatusBadGateway, err.Error())
		return
	}
	s.setOwnsStreaming(checkErr == nil && !wasEnabled)

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		s.monitorLoop()
	}()
	for attempt := 0; attempt < camMaxFeedAttempts; attempt++ {
		reopen, err := s.openAndPumpFeed(attempt)
		if reopen {
			continue
		}
		if err != nil && s.ctx.Err() == nil {
			s.setError(http.StatusBadGateway, err.Error())
		}
		break
	}
	s.cancel()
	wg.Wait()
}

func (s *camSession) pumpFrames(recv func() ([]byte, error)) error {
	for i := 0; i < camMaxFramesPerSession; i++ {
		frameBytes, recvErr := recv()
		if recvErr != nil {
			return recvErr
		}
		if len(frameBytes) == 0 {
			continue
		}
		img, _, decErr := image.Decode(bytes.NewReader(frameBytes))
		if decErr != nil || img == nil {
			continue
		}
		var jpgBuf bytes.Buffer
		if encErr := jpeg.Encode(&jpgBuf, img, &jpeg.Options{Quality: camJPEGQuality}); encErr != nil {
			continue
		}
		s.publishJPEG(jpgBuf.Bytes())
	}
	return nil
}

func handleCamStream(w http.ResponseWriter, r *http.Request) {
	esn := strings.TrimSpace(strings.ToLower(r.FormValue("serial")))
	if esn == "" {
		http.Error(w, "error: missing serial", http.StatusBadRequest)
		return
	}
	robotObj, err := getRobot(esn)
	if err != nil {
		http.Error(w, "error: "+err.Error(), http.StatusBadGateway)
		return
	}
	handleCamStreamWithClient(w, r, esn, liveSDKCameraClient{robotObj: robotObj}, camIdleTimeout)
}

func handleCamStreamWithClient(
	w http.ResponseWriter,
	r *http.Request,
	esn string,
	client SDKCameraClient,
	idleTimeout time.Duration,
) {
	esn = strings.TrimSpace(strings.ToLower(esn))
	if esn == "" {
		http.Error(w, "error: missing serial", http.StatusBadRequest)
		return
	}
	force := strings.EqualFold(strings.TrimSpace(r.FormValue("force")), "true")
	if !force {
		if code, msg := checkDynamicCamGate(r.Context(), client); code != 0 {
			http.Error(w, "error: "+msg, code)
			return
		}
	}
	sess, subID, ch, errCode, errMsg := acquireCamViewer(r.Context(), esn, client, force, idleTimeout)
	if ch == nil {
		if r.Context().Err() == nil && errCode != 0 {
			http.Error(w, "error: "+errMsg, errCode)
		}
		return
	}
	defer sess.releaseViewer(subID)
	streamViewerFrames(w, r, sess, ch)
}

func writeMJPEGPart(w http.ResponseWriter, jpgBytes []byte, sentHeaders *bool, flusher http.Flusher, canFlush bool) bool {
	if !*sentHeaders {
		w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
		*sentHeaders = true
	}
	hdr := fmt.Sprintf("--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(jpgBytes))
	if _, werr := w.Write([]byte(hdr)); werr != nil {
		return false
	}
	if _, werr := w.Write(jpgBytes); werr != nil {
		return false
	}
	if _, werr := w.Write([]byte("\r\n")); werr != nil {
		return false
	}
	if canFlush {
		flusher.Flush()
	}
	return true
}

func streamViewerFrames(w http.ResponseWriter, r *http.Request, sess *camSession, ch <-chan []byte) {
	sentHeaders := false
	flusher, canFlush := w.(http.Flusher)
	for i := 0; i < camMaxFramesPerSession; i++ {
		select {
		case <-r.Context().Done():
			return
		case jpgBytes, ok := <-ch:
			if !ok {
				if !sentHeaders && r.Context().Err() == nil {
					code, msg := sess.terminalError()
					http.Error(w, "error: "+msg, code)
				} else if sentHeaders {
					_, _ = w.Write([]byte("--frame--\r\n"))
					if canFlush {
						flusher.Flush()
					}
				}
				return
			}
			if !writeMJPEGPart(w, jpgBytes, &sentHeaders, flusher, canFlush) {
				return
			}
		}
	}
}
