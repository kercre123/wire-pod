package alarms

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxScanWait    = 15 * time.Second // wall-clock jumps are corrected at least this often
	minScanWait    = 100 * time.Millisecond
	missedLookback = 24 * time.Hour
	lateNote       = 90 * time.Second
	shutdownWait   = 5 * time.Second
	maxSnoozeLoops = 64
)

// Engine owns the scheduler loop and every live ring session.
type Engine struct {
	store *Store
	tones *ToneLibrary
	prov  Provider
	clock Clock

	mu            sync.Mutex
	sessions      map[string]*session
	lastMissedAt  time.Time
	lastMissedRev uint64
	quietMu       sync.Mutex
	quietRefs     map[string]int
	persistMu     sync.Mutex
	wake          chan struct{}
	ctx           context.Context
	cancel        context.CancelFunc
	wg            sync.WaitGroup
	started       bool
}

type session struct {
	key       string
	alarm     Alarm
	fireAt    time.Time
	snap      SessionSnap
	sig       chan struct{}
	cancel    context.CancelFunc
	stop      string
	snoozeAt  time.Time
	quietHeld bool
	toneWarn  bool
}

// NewEngine builds an engine. clock may be nil (real time).
func NewEngine(store *Store, tones *ToneLibrary, prov Provider, clock Clock) *Engine {
	if clock == nil {
		clock = realClock{}
	}
	return &Engine{
		store: store, tones: tones, prov: prov, clock: clock,
		sessions: map[string]*session{}, quietRefs: map[string]int{}, wake: make(chan struct{}, 1),
	}
}

// Store exposes the engine's store to the API layer.
func (e *Engine) Store() *Store { return e.store }

// Tones exposes the tone library to the API layer.
func (e *Engine) Tones() *ToneLibrary { return e.tones }

// Provider exposes the robot side to the API layer.
func (e *Engine) Provider() Provider { return e.prov }

// Now returns the engine clock's time.
func (e *Engine) Now() time.Time { return e.clock.Now() }

// DefaultLocation is the pod-wide zone: the configured one, else the process's local zone.
func (e *Engine) DefaultLocation() *time.Location {
	if tz := e.store.Settings().Timezone; tz != "" {
		if l, err := cachedLocation(tz); err == nil {
			return l
		}
	}
	return time.Local
}

// Wake makes the scheduler rescan now (call after any change to alarms or settings).
func (e *Engine) Wake() {
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// Start runs the scheduler. It restores a quiet mode a previous run lifted and resumes sessions.
func (e *Engine) Start(parent context.Context) error {
	e.mu.Lock()
	if e.started {
		e.mu.Unlock()
		return errors.New("alarm engine already started")
	}
	e.started = true
	e.ctx, e.cancel = context.WithCancel(parent)
	e.mu.Unlock()
	e.recoverQuiet()
	e.resumeSessions()
	e.wg.Add(1)
	go e.loop()
	return nil
}

// Close stops the scheduler and every session, restoring any quiet mode it lifted.
func (e *Engine) Close() {
	e.mu.Lock()
	cancel := e.cancel
	e.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	done := make(chan struct{})
	go func() { e.wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(shutdownWait):
		Logf("shutdown timed out waiting for sessions")
	}
}

// loop is the scheduler. P10 RELAXATIONS: its only exit is context cancellation (a daemon loop has
// no iteration bound); every wait inside it is capped at maxScanWait.
func (e *Engine) loop() {
	defer e.wg.Done()
	for e.ctx.Err() == nil {
		now := e.clock.Now()
		e.scan(now)
		wait := e.untilNext(now)
		select {
		case <-e.ctx.Done():
			return
		case <-e.wake:
		case <-e.clock.After(wait):
		}
	}
}

func (e *Engine) untilNext(now time.Time) time.Duration {
	wait := maxScanWait
	loc := e.DefaultLocation()
	for _, a := range e.store.Alarms() {
		if !a.Enabled {
			continue
		}
		if f, ok := a.NextFire(now, loc); ok {
			if d := f.At.Sub(now); d < wait {
				wait = d
			}
		}
	}
	if wait < minScanWait {
		wait = minScanWait
	}
	return wait
}

// scan fires what is due and records what was missed. It is idempotent per fire key.
func (e *Engine) scan(now time.Time) {
	set := e.store.Settings()
	grace := time.Duration(set.GraceSec) * time.Second
	loc := e.DefaultLocation()
	missedSince := e.missedWindowStart(now, e.store.ConfigRev())
	for _, a := range e.store.Alarms() {
		if !a.Enabled {
			continue
		}
		for _, f := range a.Due(now, grace, loc) {
			if e.store.Fired(f.Key) {
				continue
			}
			if set.Paused {
				e.recordPassed(a, f, now, "alarms are paused")
				continue
			}
			e.fire(a, f, now, set)
		}
		for _, f := range a.Missed(missedSince, now, grace, loc) {
			if !e.store.Fired(f.Key) {
				e.recordPassed(a, f, now, "the pod was not running or the grace window had passed")
			}
		}
	}
	e.mu.Lock()
	e.lastMissedAt, e.lastMissedRev = now, e.store.ConfigRev()
	e.mu.Unlock()
}

func (e *Engine) missedWindowStart(now time.Time, rev uint64) time.Time {
	full := now.Add(-missedLookback)
	e.mu.Lock()
	prevAt, prevRev := e.lastMissedAt, e.lastMissedRev
	e.mu.Unlock()
	if prevAt.IsZero() || prevRev != rev || !now.After(prevAt) {
		return full
	}
	if delta := prevAt.Add(-time.Minute); delta.After(full) {
		return delta
	}
	return full
}

func (e *Engine) recordPassed(a Alarm, f Fire, now time.Time, why string) {
	if err := e.store.MarkFired(f.Key, f.At, now); err != nil {
		Logf("could not record %s: %v", f.Key, err)
	}
	kind := "missed"
	if strings.Contains(why, "paused") {
		kind = "suppressed"
	}
	e.event(kind, &a, "", fmt.Sprintf("%s at %s: %s", a.Name, f.At.In(e.DefaultLocation()).Format("Mon 15:04"), why))
}

func (e *Engine) targets(a Alarm) []string {
	if len(a.Robots) > 0 {
		return a.Robots
	}
	var out []string
	for _, s := range e.prov.Enrolled() {
		if esn, err := NormalizeESN(s); err == nil {
			out = append(out, esn)
		}
	}
	sort.Strings(out)
	return out
}

func (e *Engine) ruleTargets(a Alarm, ruleIdx int) []string {
	if ruleIdx >= 0 && ruleIdx < len(a.Rules) && len(a.Rules[ruleIdx].Robots) > 0 {
		return a.Rules[ruleIdx].Robots
	}
	return e.targets(a)
}

func (e *Engine) fire(a Alarm, f Fire, now time.Time, set Settings) {
	late := lateText(now, f.At)
	targets := e.ruleTargets(a, f.Rule)
	if len(targets) == 0 {
		_ = e.store.MarkFired(f.Key, f.At, now)
		e.event("error", &a, "", "no robots to ring"+late)
		return
	}
	created, events := e.stageFireSessions(a, f, now, set, targets, late)
	e.mu.Lock()
	snaps := e.collectSnapsLocked()
	e.mu.Unlock()
	if err := e.store.RecordFire(f.Key, f.At, now, events, snaps); err != nil {
		e.abortStagedSessions(created)
		Logf("not ringing %s: could not record the fire: %v", a.Name, err)
		e.event("error", &a, "", "could not persist the fire record, so the alarm did not ring")
		return
	}
	for _, ev := range events {
		Logf("%s robot=%s %s", ev.Kind, ev.Robot, ev.Detail)
	}
	for _, s := range created {
		go e.run(s)
	}
	if _, more := a.NextFire(f.At, e.DefaultLocation()); !more && !a.AutoDelete {
		e.disableAfterLast(a)
	}
}

func lateText(now, fireAt time.Time) string {
	if d := now.Sub(fireAt); d > lateNote {
		return fmt.Sprintf(" (%s late)", d.Round(time.Second))
	}
	return ""
}

func (e *Engine) stageFireSessions(a Alarm, f Fire, now time.Time, set Settings, targets []string, late string) ([]*session, []Event) {
	var created []*session
	events := make([]Event, 0, len(targets))
	e.mu.Lock()
	for _, esn := range targets {
		if set.IsRobotPaused(esn) {
			events = append(events, Event{At: now, Kind: "suppressed", AlarmID: a.ID, Alarm: a.Name,
				Robot: esn, Detail: "alarms are paused on this robot"})
			continue
		}
		key := sessionKey(a.ID, esn)
		if _, busy := e.sessions[key]; busy {
			events = append(events, Event{At: now, Kind: "coalesced", AlarmID: a.ID, Alarm: a.Name,
				Robot: esn, Detail: "already ringing; the new fire was merged into the live session"})
			continue
		}
		s := newSession(key, a, f.Rule, esn, f.At, now, false, nil)
		e.sessions[key] = s
		e.wg.Add(1)
		created = append(created, s)
		events = append(events, Event{At: now, Kind: "fired", AlarmID: a.ID, Alarm: a.Name,
			Robot: esn, Detail: fmt.Sprintf("%s rule %d%s", a.Name, f.Rule+1, late)})
	}
	e.mu.Unlock()
	return created, events
}

func (e *Engine) abortStagedSessions(created []*session) {
	if len(created) == 0 {
		return
	}
	e.mu.Lock()
	for _, s := range created {
		delete(e.sessions, s.key)
		e.wg.Done()
	}
	e.mu.Unlock()
}

func newSession(key string, a Alarm, rule int, esn string, fireAt, now time.Time, test bool, resume *SessionSnap) *session {
	s := &session{key: key, alarm: a, fireAt: fireAt, sig: make(chan struct{}, 1)}
	s.snap = SessionSnap{AlarmID: a.ID, Robot: esn, Rule: rule, State: StateRinging,
		StartedAt: now, WindowStart: now, Test: test}
	if resume != nil {
		s.snap = *resume
		if s.snap.State == StateSnoozed {
			s.snoozeAt = s.snap.SnoozeUntil
		}
	}
	return s
}

func (e *Engine) disableAfterLast(a Alarm) {
	cur, ok := e.store.Get(a.ID)
	if !ok || !cur.Enabled {
		return
	}
	cur.Enabled = false
	if _, err := e.store.Put(cur, e.clock.Now()); err != nil {
		Logf("could not disable finished one-off %s: %v", a.Name, err)
		return
	}
	e.event("disabled", &a, "", "one-off alarm finished; switched off")
}

func (e *Engine) event(kind string, a *Alarm, esn, detail string) {
	ev := Event{At: e.clock.Now(), Kind: kind, Robot: esn, Detail: detail}
	if a != nil {
		ev.AlarmID, ev.Alarm = a.ID, a.Name
	}
	if err := e.store.AddEvent(ev); err != nil {
		Logf("could not record event %s: %v", kind, err)
	}
	Logf("%s robot=%s %s", kind, esn, detail)
}

func sessionKey(alarmID, esn string) string { return alarmID + "|" + esn }

func (e *Engine) startSession(a Alarm, rule int, esn string, fireAt, now time.Time, test bool, resume *SessionSnap) {
	key := sessionKey(a.ID, esn)
	if test {
		key = "test|" + key
	}
	s := newSession(key, a, rule, esn, fireAt, now, test, resume)
	e.mu.Lock()
	if _, busy := e.sessions[key]; busy {
		e.mu.Unlock()
		e.event("coalesced", &a, esn, "already ringing; the new fire was merged into the live session")
		return
	}
	e.sessions[key] = s
	e.wg.Add(1)
	e.mu.Unlock()
	e.persist()
	go e.run(s)
}

func (e *Engine) run(s *session) {
	defer e.wg.Done()
	e.finish(s, e.runWindows(s))
}

// runWindows is the whole life of a session: a ring window, then (if snoozed) a wait, repeated at
// most Snooze.Max+1 times.
func (e *Engine) runWindows(s *session) string {
	bound := s.alarm.Snooze.Max + 1
	if bound > maxSnoozeMax+1 {
		bound = maxSnoozeMax + 1
	}
	for range bound + 1 {
		e.mu.Lock()
		waiting := s.snap.State == StateSnoozed
		e.mu.Unlock()
		if waiting {
			if r := e.waitSnooze(s); r != "" {
				return r
			}
		}
		reason, snoozed := e.ringWindow(s)
		if !snoozed {
			return reason
		}
	}
	return "expired"
}

func (e *Engine) signalState(s *session) (stop string, snoozed bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if s.stop != "" {
		return s.stop, false
	}
	if e.ctx.Err() != nil {
		return "shutdown", false
	}
	return "", s.snap.State == StateSnoozed
}

func (e *Engine) ringWindow(s *session) (string, bool) {
	e.mu.Lock()
	needPersist := s.snap.State != StateRinging || s.snap.WindowStart.IsZero()
	if s.snap.State != StateRinging {
		s.snap.State = StateRinging
	}
	if s.snap.WindowStart.IsZero() {
		s.snap.WindowStart = e.clock.Now()
	}
	start := s.snap.WindowStart
	e.mu.Unlock()
	if needPersist {
		e.persist()
	}
	return e.ringLoop(s, start)
}

func (e *Engine) ringLoop(s *session, start time.Time) (string, bool) {
	repeat := time.Duration(s.alarm.Ring.RepeatSec) * time.Second
	limit := time.Duration(s.alarm.Ring.MaxSec) * time.Second
	maxCycles := s.alarm.Ring.MaxSec/s.alarm.Ring.RepeatSec + 2
	for c := range maxCycles {
		if stop, snoozed := e.signalState(s); stop != "" || snoozed {
			return stop, snoozed
		}
		if e.clock.Now().Sub(start) >= limit {
			return "expired", false
		}
		if r := e.cycleOutcome(s, c); r != "" {
			return r, false
		}
		select {
		case <-e.ctx.Done():
		case <-s.sig:
		case <-e.clock.After(repeat):
		}
	}
	return "expired", false
}

// cycleOutcome rings once and says whether the session must end ("" = keep going).
func (e *Engine) cycleOutcome(s *session, cycle int) string {
	err := e.ringCycle(s, cycle)
	if s.snap.Test {
		if err != nil && !errors.Is(err, context.Canceled) {
			e.event("error", &s.alarm, s.snap.Robot, "test ring failed: "+err.Error())
		}
		return "test"
	}
	var sup *SuppressedError
	switch {
	case err == nil, errors.Is(err, context.Canceled):
		return ""
	case errors.As(err, &sup):
		e.event("suppressed", &s.alarm, s.snap.Robot, sup.Reason)
		return "suppressed"
	default:
		if cycle == 0 || cycle%5 == 0 {
			e.event("error", &s.alarm, s.snap.Robot, "ring failed: "+err.Error())
		}
		return ""
	}
}

func (e *Engine) ringCycle(s *session, cycle int) error {
	e.mu.Lock() // snapshot the fields Snooze and Dismiss write; buildPlan must not read them unlocked
	rule, snoozes, robot := s.snap.Rule, s.snap.Snoozes, s.snap.Robot
	e.mu.Unlock()
	plan := e.buildPlan(s, cycle, rule, snoozes, robot)
	if s.alarm.OverrideQuiet && !e.liftQuiet(s) && e.prov.Quiet(robot) {
		plan.OverrideQuiet = false // the lift failed and the robot is still quiet: let the provider suppress the ring
	}
	ctx, cancel := context.WithCancel(e.ctx)
	e.mu.Lock()
	if s.stop != "" || s.snap.State == StateSnoozed {
		e.mu.Unlock()
		cancel()
		return context.Canceled
	}
	s.cancel = cancel
	s.snap.Cycles++
	e.mu.Unlock()
	defer func() {
		cancel()
		e.mu.Lock()
		s.cancel = nil
		e.mu.Unlock()
	}()
	return e.prov.Ring(ctx, plan)
}

func (e *Engine) robotDisplayName(esn string) string {
	if nick := e.store.Settings().RobotNames[esn]; nick != "" {
		return nick
	}
	if n, ok := e.prov.(RobotNamer); ok {
		if hw := strings.TrimSpace(n.Name(esn)); hw != "" {
			return hw
		}
	}
	return esn
}

func (e *Engine) buildPlan(s *session, cycle, ruleIdx, snoozes int, robot string) RingPlan {
	a := s.alarm
	rule := Rule{}
	if ruleIdx >= 0 && ruleIdx < len(a.Rules) {
		rule = a.Rules[ruleIdx]
	}
	toneID := firstNonEmpty(rule.Tone, a.Tone)
	pcm, err := e.tones.PCM(toneID)
	if err != nil {
		if !s.toneWarn {
			s.toneWarn = true
			e.event("error", &a, robot, fmt.Sprintf("tone %q unavailable, using %s", toneID, defaultTone))
		}
		pcm, _ = e.tones.PCM(defaultTone)
	}
	vol := effectiveVolume(a, rule, robot, cycle)
	loc := a.Location(e.DefaultLocation())
	msg := ExpandMessageForRobot(firstNonEmpty(rule.Message, a.Message), a, s.fireAt, loc, snoozes, e.robotDisplayName(robot))
	return RingPlan{ESN: robot, PCM: pcm, Volume: vol, Say: msg, OverrideQuiet: a.OverrideQuiet, Test: s.snap.Test}
}

func effectiveVolume(a Alarm, rule Rule, robot string, cycle int) int {
	vol := a.Volume
	if rv := a.RobotVolumes[robot]; rv > 0 {
		vol = rv
	}
	if rule.Volume > 0 {
		vol = rule.Volume
	}
	if a.Ring.Escalate {
		pct := min(40+15*cycle, 100)
		vol = max(1, vol*pct/100)
	}
	return vol
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

// waitSnooze holds a snoozed session until its time, a dismissal, or shutdown. "" means ring again.
func (e *Engine) waitSnooze(s *session) string {
	e.restoreQuiet(s)
	e.persist()
	for range maxSnoozeLoops {
		e.mu.Lock()
		stop, until := s.stop, s.snoozeAt
		e.mu.Unlock()
		if stop != "" {
			return stop
		}
		d := until.Sub(e.clock.Now())
		if d <= 0 {
			break
		}
		select {
		case <-e.ctx.Done():
			return "shutdown"
		case <-s.sig:
		case <-e.clock.After(d):
		}
	}
	e.mu.Lock()
	s.snoozeAt = time.Time{}
	s.snap.SnoozeUntil = time.Time{}
	s.snap.State = StateRinging
	s.snap.WindowStart = e.clock.Now()
	e.mu.Unlock()
	e.persist()
	return ""
}

func (e *Engine) finish(s *session, reason string) {
	e.restoreQuiet(s)
	e.mu.Lock()
	delete(e.sessions, s.key)
	cycles, snoozes := s.snap.Cycles, s.snap.Snoozes
	e.mu.Unlock()
	e.persist()
	switch reason {
	case "shutdown", "suppressed", "test":
		// suppressed and test already reported themselves; shutdown keeps the session for resume
	default:
		e.event(reason, &s.alarm, s.snap.Robot, fmt.Sprintf("after %d ring cycles, %d snoozes", cycles, snoozes))
	}
	if !s.snap.Test && reason != "shutdown" {
		e.removeFinishedOneOff(s.alarm)
	}
}

func (e *Engine) removeFinishedOneOff(fired Alarm) {
	a, ok := e.store.Get(fired.ID) // the session holds a copy from fire time; the stored alarm may since have been edited
	if !ok || !a.AutoDelete {
		return
	}
	if _, more := a.NextFire(e.clock.Now(), e.DefaultLocation()); more {
		return
	}
	e.mu.Lock()
	for _, s := range e.sessions {
		if s.alarm.ID == a.ID {
			e.mu.Unlock()
			return // another robot is still ringing this alarm
		}
	}
	e.mu.Unlock()
	if err := e.store.Delete(a.ID); err != nil && !errors.Is(err, ErrNotFound) {
		Logf("could not remove finished one-off %s: %v", a.Name, err)
	}
}

func (e *Engine) collectSnapsLocked() []SessionSnap {
	snaps := make([]SessionSnap, 0, len(e.sessions))
	for _, s := range e.sessions {
		if !s.snap.Test {
			snaps = append(snaps, s.snap)
		}
	}
	sort.Slice(snaps, func(i, j int) bool {
		return sessionKey(snaps[i].AlarmID, snaps[i].Robot) < sessionKey(snaps[j].AlarmID, snaps[j].Robot)
	})
	return snaps
}

func (e *Engine) persist() {
	e.persistMu.Lock()
	defer e.persistMu.Unlock()
	e.mu.Lock()
	snaps := e.collectSnapsLocked()
	e.mu.Unlock()
	if e.ctx != nil && e.ctx.Err() != nil {
		return // shutting down: keep the last persisted view so the sessions can resume
	}
	if err := e.store.SaveSessions(snaps); err != nil {
		Logf("could not persist sessions: %v", err)
	}
}

func (e *Engine) resumeSessions() {
	now := e.clock.Now()
	for _, snap := range e.store.Sessions() {
		a, ok := e.store.Get(snap.AlarmID)
		if !ok || snap.Test {
			continue
		}
		limit := time.Duration(a.Ring.MaxSec) * time.Second
		stale := now.Sub(snap.WindowStart) >= limit
		if snap.State == StateSnoozed {
			stale = now.Sub(snap.SnoozeUntil) >= limit
		}
		if stale {
			e.event("expired", &a, snap.Robot, "the pod restarted and the ring window had passed")
			continue
		}
		cp := snap
		e.event("resumed", &a, snap.Robot, "ring session resumed after a restart")
		e.startSession(a, snap.Rule, snap.Robot, snap.StartedAt, now, false, &cp)
	}
	e.persist()
}

// liftQuiet turns quiet mode off for the ring. It returns true when the robot is not quiet afterwards
// (lifted now, already lifted by another ring, or never quiet) and false when the lift failed.
func (e *Engine) liftQuiet(s *session) bool {
	e.mu.Lock()
	held := s.quietHeld
	e.mu.Unlock()
	if held {
		return true
	}
	esn := s.snap.Robot
	e.quietMu.Lock()
	defer e.quietMu.Unlock()
	if e.quietRefs[esn] == 0 {
		if !e.prov.Quiet(esn) {
			return true
		}
		if err := e.store.SetQuietLifted(esn, true); err != nil {
			e.event("error", &s.alarm, esn, "not lifting quiet mode: could not record the marker: "+err.Error())
			return false
		}
		if err := e.prov.SetQuiet(esn, false); err != nil {
			_ = e.store.SetQuietLifted(esn, false) // nothing was lifted
			e.event("error", &s.alarm, esn, "could not lift quiet mode: "+err.Error())
			return false
		}
		e.event("quiet-lifted", &s.alarm, esn, "quiet mode lifted for the alarm")
	}
	e.quietRefs[esn]++
	e.mu.Lock()
	s.quietHeld = true
	e.mu.Unlock()
	return true
}

func (e *Engine) restoreQuiet(s *session) {
	e.mu.Lock()
	held := s.quietHeld
	s.quietHeld = false
	e.mu.Unlock()
	if !held {
		return
	}
	esn := s.snap.Robot
	e.quietMu.Lock()
	defer e.quietMu.Unlock()
	if e.quietRefs[esn] > 0 {
		e.quietRefs[esn]--
	}
	if e.quietRefs[esn] > 0 {
		return
	}
	if err := e.prov.SetQuiet(esn, true); err != nil {
		e.event("error", &s.alarm, esn, "could not restore quiet mode (will retry at next start): "+err.Error())
		return
	}
	if err := e.store.SetQuietLifted(esn, false); err != nil {
		Logf("quiet marker for %s not cleared: %v", esn, err)
	}
	e.event("quiet-restored", &s.alarm, esn, "quiet mode restored")
}

func (e *Engine) recoverQuiet() {
	for _, esn := range e.store.QuietLifted() {
		if err := e.prov.SetQuiet(esn, true); err != nil {
			e.event("error", nil, esn, "could not restore quiet mode left lifted by a previous run: "+err.Error())
			continue
		}
		_ = e.store.SetQuietLifted(esn, false)
		e.event("quiet-restored", nil, esn, "quiet mode restored after a restart")
	}
}
