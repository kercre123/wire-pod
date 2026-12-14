package alarms

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

// Selector picks live sessions. An empty field matches everything.
type Selector struct {
	ESN     string
	AlarmID string
}

func (sel Selector) matches(s *session) bool {
	return (sel.ESN == "" || sel.ESN == s.snap.Robot) && (sel.AlarmID == "" || sel.AlarmID == s.snap.AlarmID)
}

// SessionView is the API/UI view of one live session.
type SessionView struct {
	AlarmID     string       `json:"alarm_id"`
	Alarm       string       `json:"alarm"`
	Robot       string       `json:"robot"`
	State       SessionState `json:"state"`
	StartedAt   time.Time    `json:"started_at"`
	WindowStart time.Time    `json:"window_start"`
	SnoozeUntil time.Time    `json:"snooze_until,omitempty"`
	Snoozes     int          `json:"snoozes"`
	SnoozesLeft int          `json:"snoozes_left"`
	Cycles      int          `json:"cycles"`
	Test        bool         `json:"test,omitempty"`
}

// Sessions lists live sessions in a stable order.
func (e *Engine) Sessions() []SessionView {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]SessionView, 0, len(e.sessions))
	for _, s := range e.sessions {
		left := s.alarm.Snooze.Max - s.snap.Snoozes
		if s.alarm.Snooze.Disabled || left < 0 {
			left = 0
		}
		out = append(out, SessionView{
			AlarmID: s.snap.AlarmID, Alarm: s.alarm.Name, Robot: s.snap.Robot, State: s.snap.State,
			StartedAt: s.snap.StartedAt, WindowStart: s.snap.WindowStart, SnoozeUntil: s.snap.SnoozeUntil,
			Snoozes: s.snap.Snoozes, SnoozesLeft: left, Cycles: s.snap.Cycles, Test: s.snap.Test,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return sessionKey(out[i].AlarmID, out[i].Robot) < sessionKey(out[j].AlarmID, out[j].Robot)
	})
	return out
}

// Active reports whether any session is live for esn (ringing or snoozed).
func (e *Engine) Active(esn string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.sessions {
		if s.snap.Robot == esn && !s.snap.Test {
			return true
		}
	}
	return false
}

func (e *Engine) voiceSelectors(esn string) []Selector {
	e.mu.Lock()
	defer e.mu.Unlock()
	seen := map[Selector]bool{}
	var out []Selector
	for _, s := range e.sessions {
		if s.snap.Robot != esn || s.snap.Test || s.stop != "" {
			continue
		}
		sel := Selector{AlarmID: s.snap.AlarmID}
		if s.alarm.IndependentDismiss {
			sel.ESN = esn
		}
		if !seen[sel] {
			seen[sel] = true
			out = append(out, sel)
		}
	}
	return out
}

func poke(s *session) {
	select {
	case s.sig <- struct{}{}:
	default:
	}
}

// Dismiss ends every matching session. The tone is cut within one audio chunk.
func (e *Engine) Dismiss(sel Selector) int {
	e.mu.Lock()
	n := 0
	for _, s := range e.sessions {
		if !sel.matches(s) || s.stop != "" {
			continue
		}
		s.stop = "dismissed"
		if s.cancel != nil {
			s.cancel()
		}
		poke(s)
		n++
	}
	e.mu.Unlock()
	return n
}

// SnoozeResult reports what a snooze request did.
type SnoozeResult struct {
	Snoozed int    `json:"snoozed"`
	Refused int    `json:"refused"`
	Minutes int    `json:"minutes"`
	Reason  string `json:"reason,omitempty"`
}

// Snooze silences matching ringing sessions for minutes (0 = each alarm's own setting).
func (e *Engine) Snooze(sel Selector, minutes int) SnoozeResult {
	var res SnoozeResult
	var events []func()
	now := e.clock.Now()
	e.mu.Lock()
	for _, s := range e.sessions {
		if !sel.matches(s) || s.stop != "" || s.snap.State != StateRinging {
			continue
		}
		e.applySessionSnoozeLocked(s, minutes, now, &res, &events)
	}
	e.mu.Unlock()
	for _, f := range events {
		f()
	}
	if res.Snoozed > 0 {
		e.persist()
	}
	return res
}

func (e *Engine) applySessionSnoozeLocked(s *session, minutes int, now time.Time, res *SnoozeResult, events *[]func()) {
	if s.alarm.Snooze.Disabled {
		res.Refused++
		res.Reason = "snooze is turned off for this alarm"
		return
	}
	if s.snap.Snoozes >= s.alarm.Snooze.Max {
		res.Refused++
		res.Reason = "no snoozes left"
		return
	}
	m := minutes
	if m <= 0 {
		m = s.alarm.Snooze.Minutes
	}
	m = min(max(m, 1), maxSnoozeMin)
	s.snoozeAt = now.Add(time.Duration(m) * time.Minute)
	s.snap.SnoozeUntil = s.snoozeAt
	s.snap.State = StateSnoozed
	s.snap.Snoozes++
	if s.cancel != nil {
		s.cancel()
	}
	poke(s)
	res.Snoozed++
	res.Minutes = m
	al, robot, used := s.alarm, s.snap.Robot, s.snap.Snoozes
	*events = append(*events, func() {
		e.event("snoozed", &al, robot, fmt.Sprintf("for %d minutes (snooze %d of %d)", m, used, al.Snooze.Max))
	})
}

// RingNow starts a one-cycle test ring of a (saved or unsaved) alarm on esn using rule's tone and
// message overrides. It returns once the session has started; failures are reported as events.
func (e *Engine) RingNow(a Alarm, esn string, rule int) error {
	if _, err := NormalizeESN(esn); err != nil {
		return err
	}
	_, err := e.RingNowTargets(a, []string{esn}, rule)
	return err
}

// RingNowTargets starts a one-cycle test ring on the given robots, or all rule targets if empty.
func (e *Engine) RingNowTargets(a Alarm, robots []string, rule int) ([]string, error) {
	if e.ctx == nil || e.ctx.Err() != nil {
		return nil, errors.New("alarm engine is not running")
	}
	norm, err := Normalize(a)
	if err != nil {
		return nil, err
	}
	norm.ID = firstNonEmpty(a.ID, "preview")
	if rule < 0 || rule >= len(norm.Rules) {
		rule = 0
	}
	targets, err := e.resolveTestTargets(norm, robots, rule)
	if err != nil {
		return nil, err
	}
	now := e.clock.Now()
	for _, esn := range targets {
		e.event("test", &norm, esn, "test ring requested")
		e.startSession(norm, rule, esn, now, now, true, nil)
	}
	return targets, nil
}

func (e *Engine) resolveTestTargets(norm Alarm, robots []string, rule int) ([]string, error) {
	if len(robots) > 0 {
		return normalizeRobots(robots)
	}
	targets := e.ruleTargets(norm, rule)
	if len(targets) == 0 {
		return nil, errors.New("no robots to test on")
	}
	return targets, nil
}

const cycleEndWait = 2 * time.Second

// waitCycleEnd blocks (real time, at most max) until no ring cycle is in flight for esn, so a spoken
// reply does not start while the alarm still holds the robot's behaviour control.
func (e *Engine) waitCycleEnd(esn string, max time.Duration) {
	deadline := time.Now().Add(max)
	for time.Now().Before(deadline) {
		e.mu.Lock()
		busy := false
		for _, s := range e.sessions {
			if s.snap.Robot == esn && s.cancel != nil {
				busy = true
			}
		}
		e.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}
