package wirepod_ttr

import (
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	pb "github.com/digital-dream-labs/api/go/chipperpb"
	"github.com/fforchino/vector-go-sdk/pkg/vector"
	"github.com/kercre123/wire-pod/chipper/pkg/vars"
	"github.com/kercre123/wire-pod/chipper/pkg/vtt"
)

type stubKGServerStream struct {
	pb.ChipperGrpc_StreamingKnowledgeGraphServer
	sent []*pb.KnowledgeGraphResponse
}

func (s *stubKGServerStream) Send(r *pb.KnowledgeGraphResponse) error {
	s.sent = append(s.sent, r)
	return nil
}

func TestIntentPassHandlesKnowledgeGraphRequestWithoutPanic(t *testing.T) {
	stream := &stubKGServerStream{}
	req := &vtt.KnowledgeGraphRequest{
		Device:  "00000001",
		Session: "s-kg-1",
		Stream:  stream,
	}
	resp, err := IntentPass(req, "intent_system_unmatched", "hello", map[string]string{}, false)
	if err != nil {
		t.Fatalf("unexpected IntentPass error on KnowledgeGraphRequest: %v", err)
	}
	if len(stream.sent) != 1 || stream.sent[0].CommandType != "NoResultCommand" || stream.sent[0].SpokenText != "" {
		t.Fatalf("unexpected KnowledgeGraphResponse sent: %+v", stream.sent)
	}
	if _, ok := resp.(*vtt.KnowledgeGraphResponse); !ok {
		t.Fatalf("expected *vtt.KnowledgeGraphResponse, got %T", resp)
	}
	if _, err := IntentPass("invalid-req", "intent_system_noaudio", "", nil, false); err == nil {
		t.Fatal("expected error for unsupported request type")
	}
}

func TestCreatePromptEnablesConversationModeWheneverSaveChatEnabled(t *testing.T) {
	origCfg := vars.Config()
	t.Cleanup(func() {
		vars.UpdateConfig(func(c *vars.APIConfig) { *c = origCfg })
	})
	vars.UpdateConfig(func(c *vars.APIConfig) {
		c.Knowledge.CommandsEnable = true
		c.Knowledge.SaveChat = true
	})

	nonKG := CreatePrompt("Base prompt.", "gpt-4o-mini", false)
	if !strings.Contains(nonKG, "You are in 'conversation' mode") {
		t.Fatalf("expected conversation mode prompt on wake-word turn when SaveChat=true, got: %s", nonKG)
	}

	vars.UpdateConfig(func(c *vars.APIConfig) {
		c.Knowledge.SaveChat = false
	})
	off := CreatePrompt("Base prompt.", "gpt-4o-mini", true)
	if !strings.Contains(off, "You are NOT in 'conversation' mode") {
		t.Fatalf("expected conversation mode off when SaveChat=false, got: %s", off)
	}
}

func TestPerformActionsDefersNewRequestWhenFlagProvided(t *testing.T) {
	robot := &vector.Vector{}
	robot.Cfg.SerialNo = "00000001"
	var triggered atomic.Bool
	origTrigger := followUpTriggerFn
	followUpTriggerFn = func(*vector.Vector) { triggered.Store(true) }
	t.Cleanup(func() { followUpTriggerFn = origTrigger })

	var want atomic.Bool
	acts := []RobotAction{{Action: ActionNewRequest, Parameter: "now"}}
	disconnect := performActionsWithFollowUp(nil, acts, robot, make(chan bool), &want)
	if !disconnect || !want.Load() {
		t.Fatalf("expected ActionNewRequest to disconnect and record follow-up flag, disconnect=%v want=%v", disconnect, want.Load())
	}
	if triggered.Load() {
		t.Fatal("DoNewRequest must be deferred until after BehaviorControl release")
	}
}

func TestFollowUpTriggerQuestionBoundAndReset(t *testing.T) {
	if !responseEndsWithQuestion([]string{"I found two timers.", "Which one should I cancel?"}) {
		t.Fatal("expected trailing question mark to trigger follow-up")
	}
	if !responseEndsWithQuestion([]string{`She asked "are you ready?"`}) {
		t.Fatal("expected quoted question mark to trigger follow-up")
	}
	if responseEndsWithQuestion([]string{"Done.", "The timer is set."}) {
		t.Fatal("did not expect plain statement to trigger follow-up")
	}

	store := newFollowUpTurnStore()
	cur := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	store.nowFun = func() time.Time { return cur }

	var mu sync.Mutex
	var fired []string
	origStore := autoFollowUpTracker
	origTrigger := followUpTriggerFn
	autoFollowUpTracker = store
	done := make(chan struct{}, 8)
	followUpTriggerFn = func(r *vector.Vector) {
		mu.Lock()
		fired = append(fired, r.Cfg.SerialNo)
		mu.Unlock()
		done <- struct{}{}
	}
	t.Cleanup(func() {
		autoFollowUpTracker = origStore
		followUpTriggerFn = origTrigger
	})

	robot := &vector.Vector{}
	robot.Cfg.SerialNo = "bot-a"

	// Wake-word question starts turn 1, then up to maxAutoFollowUpTurns (4) consecutive KG turns fire.
	triggerFollowUpIfNeeded(robot, "bot-a", false, false, true, []string{"What time?"})
	for i := 0; i < maxAutoFollowUpTurns-1; i++ {
		cur = cur.Add(10 * time.Second)
		triggerFollowUpIfNeeded(robot, "bot-a", true, false, true, []string{"AM or PM?"})
	}
	// Turn 5 (exceeding maxAutoFollowUpTurns) must NOT trigger.
	cur = cur.Add(5 * time.Second)
	triggerFollowUpIfNeeded(robot, "bot-a", true, false, true, []string{"Still listening?"})

	for i := 0; i < maxAutoFollowUpTurns; i++ {
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for trigger %d", i+1)
		}
	}
	select {
	case <-done:
		t.Fatal("unexpected 5th auto-follow-up trigger beyond maxAutoFollowUpTurns")
	case <-time.After(30 * time.Millisecond):
	}
	mu.Lock()
	wantFired := []string{"bot-a", "bot-a", "bot-a", "bot-a"}
	gotFired := append([]string(nil), fired...)
	mu.Unlock()
	if !reflect.DeepEqual(gotFired, wantFired) {
		t.Fatalf("unexpected triggers: got %v, want %v", gotFired, wantFired)
	}

	// Non-question clears state; fresh wake-word turn can start a new session.
	triggerFollowUpIfNeeded(robot, "bot-a", false, false, true, []string{"Okay, set for 7 AM."})
	if store.shouldTrigger("bot-a", false, false, true, []string{"Saved."}) {
		t.Fatal("plain statement must not trigger")
	}
	if !store.shouldTrigger("bot-a", false, true, true, []string{"Anything else."}) {
		t.Fatal("explicit ActionNewRequest should trigger follow-up")
	}
}
