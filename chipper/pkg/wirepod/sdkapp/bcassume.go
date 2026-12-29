package sdkapp

import (
	"context"
	"errors"
	"time"

	"github.com/fforchino/vector-go-sdk/pkg/vectorpb"
	"github.com/kercre123/wire-pod/chipper/pkg/logger"
)

const controlTimeout = 10 * time.Second

func (r *Robot) TakeControl() error {
	release, done, _ := r.bc.start(r.Ctx)
	result := make(chan error, 1)
	go holdBehaviorControl(r, vectorpb.ControlRequest_OVERRIDE_BEHAVIORS, release, done, result)
	select {
	case err := <-result:
		return err
	case <-time.After(controlTimeout):
		r.bc.stop()
		return errors.New("the robot didn't give up control")
	}
}

func (r *Robot) ReleaseControl() error {
	err := r.stopMotors()
	r.bc.stop()
	return err
}

func assumeBehaviorControl(robot *Robot, priority string) {
	prio := vectorpb.ControlRequest_DEFAULT
	if priority == "high" {
		prio = vectorpb.ControlRequest_OVERRIDE_BEHAVIORS
	}
	release, done, _ := robot.bc.start(robot.Ctx)
	go holdBehaviorControl(robot, prio, release, done, make(chan error, 1))
}

func holdBehaviorControl(robot *Robot, prio vectorpb.ControlRequest_Priority, release context.Context, done func(), result chan error) {
	defer done()
	report := func(err error) {
		select {
		case result <- err:
		default:
		}
	}
	streamCtx, cancel := context.WithCancel(robot.Ctx)
	defer cancel()
	stream, err := robot.Vector.Conn.BehaviorControl(streamCtx)
	if err != nil {
		logger.Println("Behavior control error: ", err)
		report(err)
		return
	}
	err = stream.Send(&vectorpb.BehaviorControlRequest{
		RequestType: &vectorpb.BehaviorControlRequest_ControlRequest{
			ControlRequest: &vectorpb.ControlRequest{
				Priority: prio,
			},
		},
	})
	if err != nil {
		logger.Println("Behavior control error: ", err)
		report(err)
		return
	}
	go func() {
		for {
			resp, err := stream.Recv()
			if err != nil {
				report(err)
				return
			}
			if resp.GetControlGrantedResponse() != nil {
				report(nil)
			}
		}
	}()
	<-release.Done()
	err = stream.Send(&vectorpb.BehaviorControlRequest{
		RequestType: &vectorpb.BehaviorControlRequest_ControlRelease{
			ControlRelease: &vectorpb.ControlRelease{},
		},
	})
	if err != nil && streamCtx.Err() == nil {
		logger.Println("Behavior control release error: ", err)
	}
}
