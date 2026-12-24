package wirepod_ttr

import (
	"context"

	"github.com/fforchino/vector-go-sdk/pkg/vector"
	"github.com/fforchino/vector-go-sdk/pkg/vectorpb"
	"github.com/kercre123/wire-pod/chipper/pkg/logger"
)

func sayText(robot *vector.Vector, text string) {
	go func() {
		start := make(chan bool)
		stop := make(chan bool)
		BControl(robot, context.Background(), start, stop)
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

func BControl(robot *vector.Vector, ctx context.Context, start, stop chan bool) {
	controlRequest := &vectorpb.BehaviorControlRequest{
		RequestType: &vectorpb.BehaviorControlRequest_ControlRequest{
			ControlRequest: &vectorpb.ControlRequest{
				Priority: vectorpb.ControlRequest_OVERRIDE_BEHAVIORS,
			},
		},
	}

	go func() {
		// Each speech worker ranges over start. End that range even if
		// control was refused, and cancel only this RPC on the shared client.
		defer close(start)
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		r, err := robot.Conn.BehaviorControl(
			ctx,
		)
		if err != nil {
			logger.Println(err)
			return
		}

		if err := r.Send(controlRequest); err != nil {
			logger.Println(err)
			return
		}

		for {
			ctrlresp, err := r.Recv()
			if err != nil {
				logger.Println(err)
				return
			}
			if ctrlresp.GetControlGrantedResponse() != nil {
				select {
				case start <- true:
				case <-ctx.Done():
					return
				}
				break
			}
		}

		select {
		case <-stop:
		case <-ctx.Done():
			return
		}
		logger.Println("KGSim: releasing behavior control (interrupt)")
		if err := r.Send(
			&vectorpb.BehaviorControlRequest{
				RequestType: &vectorpb.BehaviorControlRequest_ControlRelease{
					ControlRelease: &vectorpb.ControlRelease{},
				},
			},
		); err != nil {
			logger.Println(err)
		}
	}()
}
