package sdkapp

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
)

type fakeSDKCameraClient struct {
	mu                  sync.Mutex
	wasEnabled          bool
	checkErr            error
	enableCalls         []bool
	frames              chan []byte
	holdSilent          bool
	openCount           int
	asleep              bool
	asleepKnown         bool
	zombieOnce          bool
	zombieTripped       atomic.Bool
	reopenedCh          chan struct{}
	wedgedFirstFeed     bool
	gatewaySelfDisables bool
}

func (f *fakeSDKCameraClient) IsRobotAsleep(ctx context.Context) (bool, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.asleep, f.asleepKnown
}

func (f *fakeSDKCameraClient) IsImageStreamingEnabled(ctx context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.checkErr != nil {
		return false, f.checkErr
	}
	return f.wasEnabled, nil
}

func (f *fakeSDKCameraClient) EnableImageStreaming(ctx context.Context, enable bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.enableCalls = append(f.enableCalls, enable)
	f.wasEnabled = enable
	if enable && f.zombieTripped.Load() && f.reopenedCh != nil {
		select {
		case <-f.reopenedCh:
		default:
			close(f.reopenedCh)
		}
	}
	return nil
}

func (f *fakeSDKCameraClient) OpenCameraFeed(ctx context.Context) (func() ([]byte, error), error) {
	f.mu.Lock()
	f.openCount++
	openNum := f.openCount
	if f.zombieOnce && !f.zombieTripped.Swap(true) {
		f.wasEnabled = false
	}
	reopenCh := f.reopenedCh
	wedgeThisFeed := f.wedgedFirstFeed && openNum == 1
	selfDisable := f.gatewaySelfDisables
	f.mu.Unlock()

	disableOnExit := func() {
		if selfDisable {
			f.mu.Lock()
			f.wasEnabled = false
			f.mu.Unlock()
		}
	}

	return func() ([]byte, error) {
		if wedgeThisFeed {
			<-ctx.Done()
			disableOnExit()
			return nil, ctx.Err()
		}
		if reopenCh != nil && f.zombieOnce {
			select {
			case <-ctx.Done():
				disableOnExit()
				return nil, ctx.Err()
			case <-reopenCh:
			}
		}
		if f.holdSilent {
			<-ctx.Done()
			disableOnExit()
			return nil, ctx.Err()
		}
		select {
		case <-ctx.Done():
			disableOnExit()
			return nil, ctx.Err()
		case frame, ok := <-f.frames:
			if !ok {
				return nil, context.Canceled
			}
			return frame, nil
		}
	}, nil
}

func (f *fakeSDKCameraClient) calls() []bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]bool, len(f.enableCalls))
	copy(out, f.enableCalls)
	return out
}

func (f *fakeSDKCameraClient) opens() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.openCount
}

func waitForCallsCondition(t *testing.T, client *fakeSDKCameraClient, timeout time.Duration, pred func([]bool) bool) []bool {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		calls := client.calls()
		if pred(calls) {
			return calls
		}
		time.Sleep(5 * time.Millisecond)
	}
	return client.calls()
}

func resetCamAndGateTestState(t *testing.T) {
	t.Helper()
	camSessionsMu.Lock()
	sess := camSessions["00000001"]
	camSessionsMu.Unlock()
	if sess != nil {
		sess.forceStop(0, "")
		<-sess.done
	}
}

func makeTinyJPEG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 12))
	for y := 0; y < 12; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 10), G: uint8(y * 15), B: 90, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("jpeg encode failed: %v", err)
	}
	return buf.Bytes()
}

func TestCamStreamMissingSerialAndAsleepTimeout(t *testing.T) {
	resetCamAndGateTestState(t)
	client := &fakeSDKCameraClient{holdSilent: true}
	recBad := httptest.NewRecorder()
	reqBad := httptest.NewRequest(http.MethodGet, "/cam-stream", nil)
	handleCamStreamWithClient(recBad, reqBad, "", client, 40*time.Millisecond)
	if recBad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for missing serial, got %d (%s)", recBad.Code, recBad.Body.String())
	}

	recTimeout := httptest.NewRecorder()
	reqTimeout := httptest.NewRequest(http.MethodGet, "/cam-stream?serial=00000001", nil)
	handleCamStreamWithClient(recTimeout, reqTimeout, "00000001", client, 50*time.Millisecond)
	if recTimeout.Code != http.StatusGatewayTimeout || !strings.Contains(recTimeout.Body.String(), "camera_frame_timeout") {
		t.Fatalf("expected 504 camera_frame_timeout, got %d (%q)", recTimeout.Code, recTimeout.Body.String())
	}
	calls := waitForCallsCondition(t, client, 250*time.Millisecond, func(c []bool) bool {
		return len(c) >= 2 && c[0] && !c[len(c)-1]
	})
	if len(calls) < 2 || !calls[0] || calls[len(calls)-1] {
		t.Fatalf("expected Enable(true) then cleanup Enable(false), got %+v", calls)
	}
}

func TestCamStreamPreservesExistingEnabledStateAndStreamsJPEG(t *testing.T) {
	resetCamAndGateTestState(t)
	jpg := makeTinyJPEG(t)
	frames := make(chan []byte, 2)
	frames <- jpg
	close(frames)

	client := &fakeSDKCameraClient{wasEnabled: true, frames: frames}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/cam-stream?serial=00000001", nil)
	handleCamStreamWithClient(rec, req, "00000001", client, 200*time.Millisecond)

	mediaType, params, err := mime.ParseMediaType(rec.Header().Get("Content-Type"))
	if err != nil || mediaType != "multipart/x-mixed-replace" || params["boundary"] != "frame" {
		t.Fatalf("unexpected Content-Type %q (err=%v)", rec.Header().Get("Content-Type"), err)
	}
	mr := multipart.NewReader(bytes.NewReader(rec.Body.Bytes()), params["boundary"])
	part, err := mr.NextPart()
	if err != nil {
		t.Fatalf("expected valid RFC 2046 multipart part: %v", err)
	}
	raw, err := io.ReadAll(part)
	if err != nil || len(raw) == 0 {
		t.Fatalf("failed to read part bytes: %v", err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(raw)); err != nil {
		t.Fatalf("part payload failed jpeg.Decode: %v", err)
	}
	calls := client.calls()
	if len(calls) != 1 || !calls[0] {
		t.Fatalf("expected [true] EnableImageStreaming re-prime call when already enabled, got %+v", calls)
	}
}

func TestCamStreamUnknownEnabledStateDoesNotClaimOwnership(t *testing.T) {
	resetCamAndGateTestState(t)
	client := &fakeSDKCameraClient{holdSilent: true, checkErr: errors.New("rpc timeout")}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/cam-stream?serial=00000001", nil)
	handleCamStreamWithClient(rec, req, "00000001", client, 50*time.Millisecond)

	calls := client.calls()
	for _, enabled := range calls {
		if !enabled {
			t.Fatalf("unknown enabled state must never emit Enable(false), got %+v", calls)
		}
	}
	if len(calls) < 1 || !calls[0] {
		t.Fatalf("expected at least one Enable(true), got %+v", calls)
	}
}

func TestCamStreamSharedFanoutSurvivesEarlyViewerExit(t *testing.T) {
	resetCamAndGateTestState(t)
	jpg := makeTinyJPEG(t)
	frames := make(chan []byte, 8)
	client := &fakeSDKCameraClient{frames: frames}

	ctx1, cancel1 := context.WithCancel(context.Background())
	defer cancel1()
	done1 := make(chan int, 1)
	go func() {
		rec1 := httptest.NewRecorder()
		req1 := httptest.NewRequest(http.MethodGet, "/cam-stream?serial=00000001", nil).WithContext(ctx1)
		handleCamStreamWithClient(rec1, req1, "00000001", client, 400*time.Millisecond)
		done1 <- rec1.Code
	}()

	ctx2, cancel2 := context.WithCancel(context.Background())
	defer cancel2()
	done2 := make(chan string, 1)
	go func() {
		rec2 := httptest.NewRecorder()
		req2 := httptest.NewRequest(http.MethodGet, "/cam-stream?serial=00000001", nil).WithContext(ctx2)
		handleCamStreamWithClient(rec2, req2, "00000001", client, 400*time.Millisecond)
		done2 <- rec2.Body.String()
	}()

	time.Sleep(35 * time.Millisecond)
	frames <- jpg
	time.Sleep(35 * time.Millisecond)
	cancel1()

	select {
	case <-done1:
	case <-time.After(500 * time.Millisecond):
		t.Fatalf("first viewer did not exit cleanly after context cancel")
	}
	if calls := client.calls(); len(calls) != 1 || !calls[0] {
		t.Fatalf("early viewer exit must not disable streaming, got calls=%+v", calls)
	}

	frames <- jpg
	time.Sleep(35 * time.Millisecond)
	close(frames)

	body2 := <-done2
	if count := strings.Count(body2, "--frame\r\n"); count < 2 {
		t.Fatalf("second viewer should continue receiving frames after first viewer left, got %d frames", count)
	}
	if client.opens() != 1 {
		t.Fatalf("expected single shared OpenCameraFeed call, got %d", client.opens())
	}
	calls := waitForCallsCondition(t, client, 250*time.Millisecond, func(c []bool) bool {
		return len(c) == 2 && c[0] && !c[1]
	})
	if len(calls) != 2 || !calls[0] || calls[1] {
		t.Fatalf("expected final teardown [true, false], got %+v", calls)
	}
}

func TestCamStreamZombieDrainReprimesAndRecoversFrames(t *testing.T) {
	resetCamAndGateTestState(t)
	jpg := makeTinyJPEG(t)
	frames := make(chan []byte, 4)
	frames <- jpg
	frames <- jpg
	close(frames)

	client := &fakeSDKCameraClient{
		frames:     frames,
		zombieOnce: true,
		reopenedCh: make(chan struct{}),
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/cam-stream?serial=00000001", nil)
	handleCamStreamWithClient(rec, req, "00000001", client, 200*time.Millisecond)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 after zombie drain re-prime, got %d (%q)", rec.Code, rec.Body.String())
	}
	if count := strings.Count(rec.Body.String(), "--frame\r\n"); count < 2 {
		t.Fatalf("expected >=2 recovered MJPEG frames, got %d", count)
	}
	calls := waitForCallsCondition(t, client, 250*time.Millisecond, func(c []bool) bool {
		return len(c) >= 3 && c[0] && c[1] && !c[len(c)-1]
	})
	if client.opens() != 1 || len(calls) != 3 || !calls[0] || !calls[1] || calls[2] {
		t.Fatalf("expected 1 open and [true, true(re-prime), false], got opens=%d calls=%+v", client.opens(), calls)
	}
}

func TestCamStreamWedgedFirstFeedReopensAndStreams(t *testing.T) {
	resetCamAndGateTestState(t)
	jpg := makeTinyJPEG(t)
	frames := make(chan []byte, 4)
	frames <- jpg
	frames <- jpg
	close(frames)

	client := &fakeSDKCameraClient{
		frames:          frames,
		wedgedFirstFeed: true,
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/cam-stream?serial=00000001", nil)
	handleCamStreamWithClient(rec, req, "00000001", client, 200*time.Millisecond)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 after reopening wedged first CameraFeed, got %d (%q)", rec.Code, rec.Body.String())
	}
	if count := strings.Count(rec.Body.String(), "--frame\r\n"); count < 2 {
		t.Fatalf("expected >=2 frames after feed reopen, got %d", count)
	}
	if client.opens() != 2 {
		t.Fatalf("expected exactly 2 OpenCameraFeed attempts across wedged reopen, got %d", client.opens())
	}
}

func TestCamStreamGatewayDrainSkipsRedundantDisableWhenGatewaySelfDisables(t *testing.T) {
	resetCamAndGateTestState(t)
	jpg := makeTinyJPEG(t)
	frames1 := make(chan []byte, 4)
	client := &fakeSDKCameraClient{
		frames:              frames1,
		gatewaySelfDisables: true,
	}

	ctx1, cancel1 := context.WithCancel(context.Background())
	done1 := make(chan int, 1)
	go func() {
		rec1 := httptest.NewRecorder()
		req1 := httptest.NewRequest(http.MethodGet, "/cam-stream?serial=00000001", nil).WithContext(ctx1)
		handleCamStreamWithClient(rec1, req1, "00000001", client, 200*time.Millisecond)
		done1 <- rec1.Code
	}()

	time.Sleep(25 * time.Millisecond)
	frames1 <- jpg
	time.Sleep(25 * time.Millisecond)
	cancel1()
	<-done1

	// Give cleanup goroutine a moment to complete gateway self-disable check.
	time.Sleep(30 * time.Millisecond)
	calls := client.calls()
	if len(calls) != 1 || !calls[0] {
		t.Fatalf("expected cleanup to skip redundant Enable(false) when vic-gateway self-disabled on stream close, got %+v", calls)
	}

	// Reopen immediately after close and confirm clean 200 streaming.
	frames2 := make(chan []byte, 2)
	frames2 <- jpg
	close(frames2)
	client.mu.Lock()
	client.frames = frames2
	client.mu.Unlock()

	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/cam-stream?serial=00000001", nil)
	handleCamStreamWithClient(rec2, req2, "00000001", client, 200*time.Millisecond)
	if rec2.Code != http.StatusOK || !strings.Contains(rec2.Body.String(), "--frame\r\n") {
		t.Fatalf("expected immediate reopen after gateway self-disable to stream 200 OK, got %d (%q)", rec2.Code, rec2.Body.String())
	}
}

func TestCamStreamPreOpenStateGatesAndForceOverride(t *testing.T) {
	resetCamAndGateTestState(t)

	// 1. Robot asleep -> 409 without opening CameraFeed
	asleepClient := &fakeSDKCameraClient{asleep: true, asleepKnown: true, holdSilent: true}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/cam-stream?serial=00000001", nil)
	handleCamStreamWithClient(rec, req, "00000001", asleepClient, 50*time.Millisecond)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "robot_asleep") {
		t.Fatalf("expected 409 robot_asleep, got %d (%q)", rec.Code, rec.Body.String())
	}
	if asleepClient.opens() != 0 || len(asleepClient.calls()) != 0 {
		t.Fatalf("asleep gate must not open feed or toggle streaming")
	}

	// 2. force=true bypasses sleep gate and streams 200 OK
	frames := make(chan []byte, 1)
	frames <- makeTinyJPEG(t)
	close(frames)
	forceClient := &fakeSDKCameraClient{frames: frames, asleep: true, asleepKnown: true}
	recF := httptest.NewRecorder()
	reqF := httptest.NewRequest(http.MethodGet, "/cam-stream?serial=00000001&force=true", nil)
	handleCamStreamWithClient(recF, reqF, "00000001", forceClient, 100*time.Millisecond)
	if recF.Code != http.StatusOK || !strings.Contains(recF.Body.String(), "--frame\r\n") {
		t.Fatalf("expected force=true bypass to stream 200 OK, got %d (%q)", recF.Code, recF.Body.String())
	}
}

func TestBuildEnableImageStreamingRequestProtoWireEncoding(t *testing.T) {
	bOff, err := proto.Marshal(buildEnableImageStreamingRequest(false))
	if err != nil || len(bOff) != 0 {
		t.Fatalf("expected empty bytes for Enable=false, got %x (err=%v)", bOff, err)
	}
	bOn, err := proto.Marshal(buildEnableImageStreamingRequest(true))
	if err != nil || !bytes.Equal(bOn, []byte{0x08, 0x01}) {
		t.Fatalf("expected wire bytes 0801 for Enable=true, got %x (err=%v)", bOn, err)
	}
}
