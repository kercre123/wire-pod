package wirepod_ttr

import (
	"context"
	"time"

	"github.com/fforchino/vector-go-sdk/pkg/vector"
	"github.com/fforchino/vector-go-sdk/pkg/vectorpb"
	"github.com/kercre123/wire-pod/chipper/pkg/logger"
)

func InterruptKGSimWhenTouchedOrWaked(rob *vector.Vector, stop chan bool, stopStop chan bool) bool {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Cancel a blocked Recv even when Vector sends no further events.
	go func() {
		select {
		case <-stopStop:
			cancel()
		case <-ctx.Done():
		}
	}()
	strm, err := rob.Conn.EventStream(
		ctx,
		&vectorpb.EventRequest{
			ListType: &vectorpb.EventRequest_WhiteList{
				WhiteList: &vectorpb.FilterList{
					List: []string{"robot_state", "wake_word"},
				},
			},
		},
	)
	if err != nil {
		logger.Println("Couldn't make an event stream: " + err.Error())
		return false
	}
	var origTouchValue uint32
	var origValueGotten bool
	var valsAboveValue int
	var valsAboveValueMax int = 5
	var stopResponse bool
	for {
		var resp *vectorpb.EventResponse
		resp, err = strm.Recv()
		if err != nil {
			break
		}
		switch resp.Event.EventType.(type) {
		case *vectorpb.Event_RobotState:
			origTouchValue = resp.Event.GetRobotState().TouchData.GetRawTouchValue()
			origValueGotten = true
		default:
		}
		if origValueGotten {
			break
		}
	}
	if origValueGotten {
		for {
			var resp *vectorpb.EventResponse
			resp, err = strm.Recv()
			if err != nil {
				if ctx.Err() == nil {
					logger.Println("Event stream error: " + err.Error())
				}
				return false
			}
			switch resp.Event.EventType.(type) {
			case *vectorpb.Event_RobotState:
				if resp.Event.GetRobotState().TouchData.GetRawTouchValue() > origTouchValue+50 {
					valsAboveValue++
				} else {
					valsAboveValue = 0
				}
			case *vectorpb.Event_WakeWord:
				logger.Println("Interrupting LLM response (source: wake word)")
				stopResponse = true
			default:
			}
			if valsAboveValue > valsAboveValueMax {
				logger.Println("Interrupting LLM response (source: touch sensor)")
				stopResponse = true
			}
			if stopResponse {
				select {
				case stop <- true:
				case <-ctx.Done():
					return false
				}
				time.Sleep(time.Second / 4)
				return true
			}
		}
	}
	return false
}
