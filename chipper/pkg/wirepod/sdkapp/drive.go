package sdkapp

import (
	"time"

	"github.com/fforchino/vector-go-sdk/pkg/vectorpb"
	"github.com/kercre123/wire-pod/chipper/pkg/logger"
)

const (
	driveTimeout     = time.Second
	driveCallTimeout = 3 * time.Second
)

type Motion struct {
	Left  float32 `json:"left"`
	Right float32 `json:"right"`
	Lift  float32 `json:"lift"`
	Head  float32 `json:"head"`
}

func (r *Robot) Drive(motion Motion) error {
	r.driveMu.Lock()
	defer r.driveMu.Unlock()
	r.driveCount++
	err := r.applyMotionLocked(motion)
	if motion != (Motion{}) || err != nil {
		r.stopLater(r.driveCount)
	}
	return err
}

func (r *Robot) stopLater(command int) {
	time.AfterFunc(driveTimeout, func() {
		r.stopIfNoCommandSince(command)
	})
}

func (r *Robot) stopIfNoCommandSince(command int) {
	r.driveMu.Lock()
	defer r.driveMu.Unlock()
	if r.driveCount != command || r.Ctx.Err() != nil {
		return
	}
	if err := r.applyMotionLocked(Motion{}); err != nil {
		r.stopLater(command)
		return
	}
	logger.Println("Stopped the motors of " + r.ESN + ", no drive command came in for a second")
}

func (r *Robot) stopMotors() error {
	r.driveMu.Lock()
	moving := r.motion != (Motion{}) || r.motionUnknown
	r.driveMu.Unlock()
	if !moving {
		return nil
	}
	return r.Drive(Motion{})
}

func (r *Robot) changeMotion(change func(motion *Motion)) error {
	r.driveMu.Lock()
	defer r.driveMu.Unlock()
	r.driveCount++
	motion := r.motion
	change(&motion)
	return r.applyMotionLocked(motion)
}

func (r *Robot) applyMotionLocked(motion Motion) error {
	ctx, cancel := r.withTimeout(driveCallTimeout)
	defer cancel()
	if motion.Left != r.motion.Left || motion.Right != r.motion.Right || r.motionUnknown {
		_, err := r.Vector.Conn.DriveWheels(ctx, &vectorpb.DriveWheelsRequest{
			LeftWheelMmps:   motion.Left,
			RightWheelMmps:  motion.Right,
			LeftWheelMmps2:  motion.Left,
			RightWheelMmps2: motion.Right,
		})
		if err != nil {
			r.motionUnknown = true
			return err
		}
	}
	if motion.Lift != r.motion.Lift || r.motionUnknown {
		_, err := r.Vector.Conn.MoveLift(ctx, &vectorpb.MoveLiftRequest{SpeedRadPerSec: motion.Lift})
		if err != nil {
			r.motionUnknown = true
			return err
		}
	}
	if motion.Head != r.motion.Head || r.motionUnknown {
		_, err := r.Vector.Conn.MoveHead(ctx, &vectorpb.MoveHeadRequest{SpeedRadPerSec: motion.Head})
		if err != nil {
			r.motionUnknown = true
			return err
		}
	}
	r.motion = motion
	r.motionUnknown = false
	return nil
}
