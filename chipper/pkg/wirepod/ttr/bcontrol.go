package wirepod_ttr

import (
	"context"
	"log"
	"time"

	"github.com/fforchino/vector-go-sdk/pkg/vector"
	"github.com/fforchino/vector-go-sdk/pkg/vectorpb"
	"github.com/kercre123/wire-pod/chipper/pkg/logger"
)

func sayText(robot *vector.Vector, text string) {
	controlRequest := &vectorpb.BehaviorControlRequest{
		RequestType: &vectorpb.BehaviorControlRequest_ControlRequest{
			ControlRequest: &vectorpb.ControlRequest{
				Priority: vectorpb.ControlRequest_OVERRIDE_BEHAVIORS,
			},
		},
	}
	go func() {
		start := make(chan bool)
		stop := make(chan bool)
		go func() {
			// * begin - modified from official vector-go-sdk
			r, err := robot.Conn.BehaviorControl(
				context.Background(),
			)
			if err != nil {
				log.Println(err)
				return
			}

			if err := r.Send(controlRequest); err != nil {
				log.Println(err)
				return
			}

			for {
				ctrlresp, err := r.Recv()
				if err != nil {
					log.Println(err)
					return
				}
				if ctrlresp.GetControlGrantedResponse() != nil {
					start <- true
					break
				}
			}

			<-stop
			if err := r.Send(
				&vectorpb.BehaviorControlRequest{
					RequestType: &vectorpb.BehaviorControlRequest_ControlRelease{
						ControlRelease: &vectorpb.ControlRelease{},
					},
				},
			); err != nil {
				log.Println(err)
			}
			// * end - modified from official vector-go-sdk
		}()
		for range start {
			robot.Conn.SayText(
				context.Background(),
				&vectorpb.SayTextRequest{
					Text:           text,
					UseVectorVoice: true,
					DurationScalar: 1.0,
				},
			)
			stop <- true
		}
	}()
}

// kgControlStream is the subset needed to maintain behavior control.
type kgControlStream interface {
	Send(*vectorpb.BehaviorControlRequest) error
	Recv() (*vectorpb.BehaviorControlResponse, error)
}

func BControl(robot *vector.Vector, ctx context.Context, start, stop chan bool) {
	go func() {
		streamCtx, cancel := context.WithCancel(ctx)
		defer cancel()
		stream, err := robot.Conn.BehaviorControl(streamCtx)
		if err != nil {
			logger.Println(err)
			return
		}
		if err := runKGControl(ctx, stream, start, stop, time.Second); err != nil {
			logger.Println(err)
		}
	}()
}

// runKGControl leaves mandatory robot reactions enabled, and asks again after
// a control loss while the caller still wants control. All sends are serialized.
func runKGControl(ctx context.Context, stream kgControlStream, start, stop chan bool, delay time.Duration) error {
	request := &vectorpb.BehaviorControlRequest{RequestType: &vectorpb.BehaviorControlRequest_ControlRequest{ControlRequest: &vectorpb.ControlRequest{Priority: vectorpb.ControlRequest_DEFAULT}}}
	release := &vectorpb.BehaviorControlRequest{RequestType: &vectorpb.BehaviorControlRequest_ControlRelease{ControlRelease: &vectorpb.ControlRelease{}}}
	if err := stream.Send(request); err != nil {
		return err
	}
	responses := make(chan *vectorpb.BehaviorControlResponse, 1)
	failures := make(chan error, 1)
	recvCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		for {
			resp, err := stream.Recv()
			if err != nil {
				select {
				case failures <- err:
				case <-recvCtx.Done():
				}
				return
			}
			select {
			case responses <- resp:
			case <-recvCtx.Done():
				return
			}
		}
	}()
	var regain <-chan time.Time
	granted := false
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-stop:
			return stream.Send(release)
		case err := <-failures:
			return err
		case resp := <-responses:
			if resp == nil {
				continue
			}
			if resp.GetControlGrantedResponse() != nil && !granted {
				granted = true
				select {
				case start <- true:
				case <-stop:
					return stream.Send(release)
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			if resp.GetControlLostEvent() != nil && regain == nil {
				regain = time.After(delay)
			}
		case <-regain:
			regain = nil
			select {
			case <-stop:
				return stream.Send(release)
			case <-ctx.Done():
				return ctx.Err()
			default:
			}
			if err := stream.Send(request); err != nil {
				return err
			}
		}
	}
}
