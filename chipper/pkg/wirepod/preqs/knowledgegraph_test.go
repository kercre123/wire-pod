package processreqs

import (
	"errors"
	"testing"

	pb "github.com/digital-dream-labs/api/go/chipperpb"
	"github.com/kercre123/wire-pod/chipper/pkg/vars"
	"github.com/kercre123/wire-pod/chipper/pkg/vtt"
	sr "github.com/kercre123/wire-pod/chipper/pkg/wirepod/speechrequest"
)

type mockKGStream struct {
	pb.ChipperGrpc_StreamingKnowledgeGraphServer
	sent []*pb.KnowledgeGraphResponse
}

func (m *mockKGStream) Send(r *pb.KnowledgeGraphResponse) error {
	m.sent = append(m.sent, r)
	return nil
}

func TestStreamingKGClosesStreamOnSTTErrorOrEmptyTranscript(t *testing.T) {
	origSTT := sttHandler
	origStream := streamKGFunc
	t.Cleanup(func() {
		sttHandler = origSTT
		streamKGFunc = origStream
	})

	simCalled := 0
	streamKGFunc = func(interface{}, string, string, bool) (string, error) {
		simCalled++
		return "", nil
	}
	firstReq := &pb.StreamingKnowledgeGraphRequest{InputAudio: []byte("pcm")}

	// 1. STT error sends silent KnowledgeGraphResponse instead of leaving the robot hanging.
	sttHandler = func(sr.SpeechRequest) (string, error) { return "", errors.New("audio truncated") }
	s1 := &mockKGStream{}
	streamingKG(&vtt.KnowledgeGraphRequest{Device: "00000001", Session: "s1", Stream: s1, FirstReq: firstReq}, sr.SpeechRequest{Device: "00000001"})
	if len(s1.sent) != 1 || s1.sent[0].CommandType != NoResult || s1.sent[0].SpokenText != "" || simCalled != 0 {
		t.Fatalf("expected silent KG close on STT error, sent=%+v simCalled=%d", s1.sent, simCalled)
	}

	// 2. Empty transcript after wake-wordless listen closes silently without calling StreamingKGSim.
	sttHandler = func(sr.SpeechRequest) (string, error) { return "   ", nil }
	s2 := &mockKGStream{}
	streamingKG(&vtt.KnowledgeGraphRequest{Device: "00000001", Session: "s2", Stream: s2, FirstReq: firstReq}, sr.SpeechRequest{Device: "00000001"})
	if len(s2.sent) != 1 || s2.sent[0].CommandType != NoResult || s2.sent[0].SpokenText != "" || simCalled != 0 {
		t.Fatalf("expected silent KG close on empty STT, sent=%+v simCalled=%d", s2.sent, simCalled)
	}

	// 3. Valid transcript sends thinking placeholder and invokes StreamingKGSim once.
	var gotText string
	var gotKG bool
	sttHandler = func(sr.SpeechRequest) (string, error) { return "tell me more", nil }
	streamKGFunc = func(_ interface{}, _ string, txt string, isKG bool) (string, error) {
		simCalled++
		gotText = txt
		gotKG = isKG
		return "", nil
	}
	vars.UpdateConfig(func(c *vars.APIConfig) {
		c.Knowledge.Enable = true
		c.Knowledge.Provider = "openai"
	})
	s3 := &mockKGStream{}
	streamingKG(&vtt.KnowledgeGraphRequest{Device: "00000001", Session: "s3", Stream: s3, FirstReq: firstReq}, sr.SpeechRequest{Device: "00000001"})
	if len(s3.sent) != 1 || simCalled != 1 || gotText != "tell me more" || !gotKG {
		t.Fatalf("unexpected non-empty KG run sent=%+v sim=%d text=%q isKG=%v", s3.sent, simCalled, gotText, gotKG)
	}
}
