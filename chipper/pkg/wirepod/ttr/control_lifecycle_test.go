package wirepod_ttr

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/fforchino/vector-go-sdk/pkg/vector"
	pb "github.com/fforchino/vector-go-sdk/pkg/vectorpb"
	"google.golang.org/grpc"
)

type testControlClient struct {
	pb.ExternalInterfaceClient
	stream *testControlStream
}

func (c testControlClient) BehaviorControl(context.Context, ...grpc.CallOption) (pb.ExternalInterface_BehaviorControlClient, error) {
	return c.stream, nil
}

type testControlStream struct {
	pb.ExternalInterface_BehaviorControlClient
	refused bool
	sent    chan *pb.BehaviorControlRequest
}

func (c *testControlStream) Send(r *pb.BehaviorControlRequest) error {
	c.sent <- r
	return nil
}

func (c *testControlStream) Recv() (*pb.BehaviorControlResponse, error) {
	if c.refused {
		return nil, io.EOF
	}
	return &pb.BehaviorControlResponse{ResponseType: &pb.BehaviorControlResponse_ControlGrantedResponse{
		ControlGrantedResponse: &pb.ControlGrantedResponse{},
	}}, nil
}

func TestControlWaitLifecycle(t *testing.T) {
	for _, refused := range []bool{false, true} {
		stream := &testControlStream{refused: refused, sent: make(chan *pb.BehaviorControlRequest, 3)}
		bot := &vector.Vector{Conn: testControlClient{stream: stream}}
		start, stop := make(chan bool, 1), make(chan bool, 1)
		BControl(bot, context.Background(), start, stop)
		select {
		case granted, open := <-start:
			if open == refused || granted == refused {
				t.Fatal("unexpected grant status")
			}
		case <-time.After(time.Second):
			t.Fatal("no grant or error")
		}
		if len(stream.sent) != 1 || (<-stream.sent).GetControlRequest() == nil {
			t.Fatal("unexpected request sequence")
		}
		if refused {
			continue
		}
		select {
		case <-stream.sent:
			t.Fatal("released before stop")
		case <-time.After(25 * time.Millisecond):
		}
		stop <- true
		select {
		case _, open := <-start:
			if open {
				t.Fatal("duplicate grant")
			}
		case <-time.After(time.Second):
			t.Fatal("owner did not finish")
		}
		if len(stream.sent) != 1 || (<-stream.sent).GetControlRelease() == nil {
			t.Fatal("expected exactly one release")
		}
	}
}

type idleEventClient struct {
	pb.ExternalInterfaceClient
	entered chan struct{}
}
type idleEventStream struct {
	pb.ExternalInterface_EventStreamClient
	ctx     context.Context
	entered chan struct{}
}

func (c idleEventClient) EventStream(ctx context.Context, _ *pb.EventRequest, _ ...grpc.CallOption) (pb.ExternalInterface_EventStreamClient, error) {
	return idleEventStream{ctx: ctx, entered: c.entered}, nil
}
func (s idleEventStream) Recv() (*pb.EventResponse, error) {
	close(s.entered)
	<-s.ctx.Done()
	return nil, s.ctx.Err()
}
func TestSpeechEndCancelsBlockedEventReceive(t *testing.T) {
	entered := make(chan struct{})
	bot := &vector.Vector{Conn: idleEventClient{entered: entered}}
	done := make(chan bool)
	result := make(chan bool, 1)
	go func() { result <- InterruptKGSimWhenTouchedOrWaked(bot, make(chan bool), done) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("listener did not start")
	}
	close(done)
	select {
	case interrupted := <-result:
		if interrupted {
			t.Fatal("unexpected interruption")
		}
	case <-time.After(time.Second):
		t.Fatal("event receiver still waiting")
	}
}
