package wirepod_ttr

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/fforchino/vector-go-sdk/pkg/vectorpb"
)

type fakeKGStream struct {
	events chan *vectorpb.BehaviorControlResponse
	sends  chan *vectorpb.BehaviorControlRequest
	ctx    context.Context
}

func (f *fakeKGStream) Send(r *vectorpb.BehaviorControlRequest) error { f.sends <- r; return nil }
func (f *fakeKGStream) Recv() (*vectorpb.BehaviorControlResponse, error) {
	select {
	case r := <-f.events:
		return r, nil
	case <-f.ctx.Done():
		return nil, io.EOF
	}
}
func waitSend(t *testing.T, ch <-chan *vectorpb.BehaviorControlRequest) *vectorpb.BehaviorControlRequest {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for request")
		return nil
	}
}
func TestKGControlPreservesReflexesAndRegains(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &fakeKGStream{make(chan *vectorpb.BehaviorControlResponse, 2), make(chan *vectorpb.BehaviorControlRequest, 3), ctx}
	start := make(chan bool, 1)
	stop := make(chan bool, 1)
	done := make(chan error, 1)
	go func() { done <- runKGControl(ctx, f, start, stop, time.Millisecond) }()
	if got := waitSend(t, f.sends).GetControlRequest(); got == nil || got.Priority != vectorpb.ControlRequest_DEFAULT {
		t.Fatalf("unsafe priority: %v", got)
	}
	f.events <- &vectorpb.BehaviorControlResponse{ResponseType: &vectorpb.BehaviorControlResponse_ControlGrantedResponse{ControlGrantedResponse: &vectorpb.ControlGrantedResponse{}}}
	select {
	case <-start:
	case <-time.After(time.Second):
		t.Fatal("grant not reported")
	}
	f.events <- &vectorpb.BehaviorControlResponse{ResponseType: &vectorpb.BehaviorControlResponse_ControlLostEvent{ControlLostEvent: &vectorpb.ControlLostResponse{}}}
	if got := waitSend(t, f.sends).GetControlRequest(); got == nil || got.Priority != vectorpb.ControlRequest_DEFAULT {
		t.Fatalf("re-request: %v", got)
	}
	stop <- true
	if waitSend(t, f.sends).GetControlRelease() == nil {
		t.Fatal("missing release")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
func TestKGControlReleaseBeforeGrant(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	f := &fakeKGStream{make(chan *vectorpb.BehaviorControlResponse, 1), make(chan *vectorpb.BehaviorControlRequest, 2), ctx}
	stop := make(chan bool, 1)
	done := make(chan error, 1)
	go func() { done <- runKGControl(ctx, f, make(chan bool), stop, time.Millisecond) }()
	waitSend(t, f.sends)
	stop <- true
	if waitSend(t, f.sends).GetControlRelease() == nil {
		t.Fatal("missing release before grant")
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
