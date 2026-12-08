package wirepod_ttr

import (
	"strings"
	"sync"
	"time"

	"github.com/fforchino/vector-go-sdk/pkg/vector"
)

const (
	maxAutoFollowUpTurns = 4
	maxAutoFollowUpBots  = 16
	autoFollowUpTTL      = 45 * time.Second
)

var (
	followUpTriggerFn   = DoNewRequest
	autoFollowUpTracker = newFollowUpTurnStore()
)

type followUpTurnState struct {
	turns     int
	expiresAt time.Time
}

type followUpTurnStore struct {
	mu     sync.Mutex
	byESN  map[string]followUpTurnState
	nowFun func() time.Time
}

func newFollowUpTurnStore() *followUpTurnStore {
	return &followUpTurnStore{
		byESN:  map[string]followUpTurnState{},
		nowFun: time.Now,
	}
}

func responseEndsWithQuestion(sentences []string) bool {
	for i := len(sentences) - 1; i >= 0; i-- {
		s := strings.TrimSpace(sentences[i])
		if s == "" {
			continue
		}
		trimmed := strings.TrimSpace(strings.TrimRight(s, "\"'”’)"))
		return strings.HasSuffix(trimmed, "?")
	}
	return false
}

func (s *followUpTurnStore) pruneExpiredLocked(now time.Time) {
	for k, st := range s.byESN {
		if !now.Before(st.expiresAt) {
			delete(s.byESN, k)
		}
	}
}

func (s *followUpTurnStore) evictOldestLocked() {
	if len(s.byESN) < maxAutoFollowUpBots {
		return
	}
	var oldestKey string
	var oldestAt time.Time
	first := true
	for k, st := range s.byESN {
		if first || st.expiresAt.Before(oldestAt) {
			oldestKey = k
			oldestAt = st.expiresAt
			first = false
		}
	}
	if oldestKey != "" {
		delete(s.byESN, oldestKey)
	}
}

func (s *followUpTurnStore) clear(esn string) {
	key := strings.ToLower(strings.TrimSpace(esn))
	if key == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.byESN, key)
}

func (s *followUpTurnStore) shouldTrigger(esn string, isKG, requestedFollowUp, saveChat bool, sentences []string) bool {
	key := strings.ToLower(strings.TrimSpace(esn))
	if key == "" || !saveChat {
		s.clear(esn)
		return false
	}
	if !requestedFollowUp && !responseEndsWithQuestion(sentences) {
		s.clear(esn)
		return false
	}
	now := s.nowFun()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneExpiredLocked(now)
	turns := 1
	if isKG {
		if prev, ok := s.byESN[key]; ok {
			turns = prev.turns + 1
		}
	} else {
		if _, ok := s.byESN[key]; !ok {
			s.evictOldestLocked()
		}
	}
	if turns > maxAutoFollowUpTurns {
		delete(s.byESN, key)
		return false
	}
	if _, ok := s.byESN[key]; !ok {
		s.evictOldestLocked()
	}
	s.byESN[key] = followUpTurnState{
		turns:     turns,
		expiresAt: now.Add(autoFollowUpTTL),
	}
	return true
}

func triggerFollowUpIfNeeded(robot *vector.Vector, esn string, isKG, requestedFollowUp, saveChat bool, sentences []string) {
	if robot == nil || !autoFollowUpTracker.shouldTrigger(esn, isKG, requestedFollowUp, saveChat, sentences) {
		return
	}
	go followUpTriggerFn(robot)
}
