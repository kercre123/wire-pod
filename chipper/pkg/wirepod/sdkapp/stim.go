package sdkapp

import (
	"context"

	"github.com/fforchino/vector-go-sdk/pkg/vectorpb"
	"github.com/kercre123/wire-pod/chipper/pkg/logger"
)

func (r *Robot) WatchStim() (stop func()) {
	r.stimMu.Lock()
	defer r.stimMu.Unlock()
	r.stimWatchers++
	if !r.events.running() {
		ctx, done, _ := r.events.start(r.Ctx)
		go readStim(ctx, r, done)
	}
	stopped := false
	return func() {
		r.stimMu.Lock()
		defer r.stimMu.Unlock()
		if stopped {
			return
		}
		stopped = true
		r.stimWatchers--
		if r.stimWatchers == 0 {
			r.events.stop()
			r.setStimState(0)
		}
	}
}

func (r *Robot) StimRunning() bool {
	return r.events.running()
}

func (r *Robot) setLegacyStim(on bool) {
	r.legacyMu.Lock()
	defer r.legacyMu.Unlock()
	if r.legacyStim != nil {
		r.legacyStim()
		r.legacyStim = nil
	}
	if on {
		r.legacyStim = r.WatchStim()
	}
}

func readStim(ctx context.Context, robot *Robot, done func()) {
	defer done()
	client, err := robot.Vector.Conn.EventStream(ctx, &vectorpb.EventRequest{
		ListType: &vectorpb.EventRequest_WhiteList{
			WhiteList: &vectorpb.FilterList{
				List: []string{"stimulation_info"},
			},
		},
		ConnectionId: "wirepod",
	})
	if err != nil {
		logger.Println("Event stream error: ", err)
		return
	}
	for {
		resp, err := client.Recv()
		if err != nil {
			return
		}
		stim := resp.GetEvent().GetStimulationInfo()
		if stim != nil && stim.Velocity != 0 {
			robot.setStimState(stim.Value)
		}
	}
}
