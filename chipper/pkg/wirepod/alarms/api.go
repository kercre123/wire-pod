package alarms

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"strings"
	"time"
)

const (
	maxJSONBody   = 128 << 10
	uiHeader      = "X-Requested-With"
	uiHeaderVal   = "alarms-ui"
	stateEvents   = 40
	apiTimeLayout = time.RFC3339
)

// RobotNamer is an optional Provider capability: a friendly name for a serial.
type RobotNamer interface{ Name(esn string) string }

// AlarmView is an alarm as the UI sees it: the stored fields plus computed ones.
type AlarmView struct {
	Alarm
	NextFire      string   `json:"next_fire,omitempty"`       // RFC3339
	NextFireLocal string   `json:"next_fire_local,omitempty"` // "Mon Dec 7, 6:45 AM"
	NextRule      int      `json:"next_rule"`
	Warnings      []string `json:"warnings,omitempty"`
}

// RobotView is one reachable robot.
type RobotView struct {
	ESN      string `json:"esn"`
	Name     string `json:"name,omitempty"`
	Quiet    bool   `json:"quiet"`
	Enrolled bool   `json:"enrolled"` // false: an alarm names this robot but the pod does not know it
}

type apiError struct {
	Error string `json:"error"`
}

// zoneLabel names a zone for people. time.Local prints as "Local", which says nothing, so ask the
// environment (TZ, /etc/timezone) and fall back to the current abbreviation and UTC offset.
func zoneLabel(loc *time.Location, now time.Time) string {
	name := loc.String()
	if name != "Local" {
		return name
	}
	if tz := strings.TrimSpace(os.Getenv("TZ")); tz != "" && !strings.HasPrefix(tz, ":") {
		return tz
	}
	if b, err := os.ReadFile("/etc/timezone"); err == nil {
		if tz := strings.TrimSpace(string(b)); tz != "" && len(tz) < 64 && !strings.ContainsAny(tz, "\n\r") {
			return tz
		}
	}
	abbr, off := now.In(loc).Zone()
	return fmt.Sprintf("%s (UTC%+d:%02d)", abbr, off/3600, (off%3600)/60)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		Logf("api: write failed: %v", err)
	}
}

func fail(w http.ResponseWriter, code int, msg string) { writeJSON(w, code, apiError{Error: msg}) }

func wantsJSON(r *http.Request) bool {
	mt, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mt == "application/json"
}

func decodeBody(w http.ResponseWriter, r *http.Request, v any) bool {
	if !wantsJSON(r) {
		fail(w, http.StatusUnsupportedMediaType, "content-type must be application/json")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSONBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		fail(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return false
	}
	return true
}

// ServeAPI handles /api/alarms/<sub>. The caller (the wire-pod web server) has already applied
// its host and origin guard.
func (e *Engine) ServeAPI(w http.ResponseWriter, r *http.Request, sub string) {
	reads := map[string]func(http.ResponseWriter, *http.Request){
		"state": e.apiState, "list": e.apiList, "tones": e.apiTones, "tone_preview": e.apiTonePreview,
	}
	writes := map[string]func(http.ResponseWriter, *http.Request){
		"save": e.apiSave, "delete": e.apiDelete, "toggle": e.apiToggle, "skip_next": e.apiSkipNext,
		"unskip": e.apiUnskip, "test": e.apiTest, "dismiss": e.apiDismiss, "snooze": e.apiSnooze,
		"settings": e.apiSettings, "tone_upload": e.apiToneUpload, "tone_delete": e.apiToneDelete,
	}
	if h, ok := reads[sub]; ok {
		if r.Method != http.MethodGet {
			fail(w, http.StatusMethodNotAllowed, "GET only")
			return
		}
		h(w, r)
		return
	}
	if h, ok := writes[sub]; ok {
		if r.Method != http.MethodPost {
			fail(w, http.StatusMethodNotAllowed, "POST only")
			return
		}
		h(w, r)
		return
	}
	fail(w, http.StatusNotFound, "no such alarms endpoint")
}

func (e *Engine) robotViews() []RobotView {
	seen := map[string]bool{}
	var out []RobotView
	add := func(esn string, enrolled bool) {
		esn, err := NormalizeESN(esn)
		if err != nil || seen[esn] {
			return
		}
		seen[esn] = true
		v := RobotView{ESN: esn, Quiet: e.prov.Quiet(esn), Enrolled: enrolled}
		if n, ok := e.prov.(RobotNamer); ok {
			v.Name = n.Name(esn)
		}
		out = append(out, v)
	}
	for _, s := range e.prov.Enrolled() {
		add(s, true)
	}
	for _, a := range e.store.Alarms() {
		for _, s := range a.Robots {
			add(s, false)
		}
	}
	return out
}

func (e *Engine) view(a Alarm, now time.Time, robots map[string]RobotView) AlarmView {
	loc := a.Location(e.DefaultLocation())
	v := AlarmView{Alarm: a, NextRule: -1}
	if a.Enabled {
		if f, ok := a.NextFire(now, e.DefaultLocation()); ok {
			v.NextFire = f.At.UTC().Format(apiTimeLayout)
			v.NextFireLocal = f.At.In(loc).Format("Mon Jan 2, 3:04 PM")
			v.NextRule = f.Rule
		}
	}
	v.Warnings = e.warnings(a, robots)
	return v
}

func (e *Engine) warnings(a Alarm, robots map[string]RobotView) []string {
	var w []string
	targets := a.Robots
	if len(targets) == 0 {
		for esn := range robots {
			targets = append(targets, esn)
		}
		if len(targets) == 0 {
			w = append(w, "no robots are enrolled on this pod")
		}
	}
	for _, esn := range targets {
		r, known := robots[esn]
		switch {
		case !known || !r.Enrolled:
			w = append(w, "robot "+esn+" is not enrolled on this pod")
		case r.Quiet && !a.OverrideQuiet:
			w = append(w, "robot "+esn+" is in quiet mode: this alarm will not sound unless you allow it to override quiet mode")
		}
	}
	if !e.tones.Exists(a.Tone) {
		w = append(w, "tone "+a.Tone+" is missing; the classic tone will be used")
	}
	for i, r := range a.Rules {
		if r.Tone != "" && !e.tones.Exists(r.Tone) {
			w = append(w, fmt.Sprintf("rule %d tone %s is missing; the alarm's tone will be used", i+1, r.Tone))
		}
	}
	return w
}

func (e *Engine) apiList(w http.ResponseWriter, _ *http.Request) {
	now := e.clock.Now()
	robots := map[string]RobotView{}
	for _, r := range e.robotViews() {
		robots[r.ESN] = r
	}
	alarms := e.store.Alarms()
	out := make([]AlarmView, 0, len(alarms))
	for _, a := range alarms {
		out = append(out, e.view(a, now, robots))
	}
	writeJSON(w, http.StatusOK, map[string]any{"alarms": out})
}

func (e *Engine) apiState(w http.ResponseWriter, _ *http.Request) {
	events := e.store.Events()
	if len(events) > stateEvents {
		events = events[len(events)-stateEvents:]
	}
	loc := e.DefaultLocation()
	writeJSON(w, http.StatusOK, map[string]any{
		"now":        e.clock.Now().UTC().Format(apiTimeLayout),
		"timezone":   zoneLabel(loc, e.clock.Now()),
		"settings":   e.store.Settings(),
		"robots":     e.robotViews(),
		"sessions":   e.Sessions(),
		"events":     events,
		"load_error": e.store.LoadError(),
	})
}

func (e *Engine) checkTones(a Alarm) error {
	if a.Tone != "" && !e.tones.Exists(a.Tone) {
		return fmt.Errorf("unknown tone %q", a.Tone)
	}
	for i, r := range a.Rules {
		if r.Tone != "" && !e.tones.Exists(r.Tone) {
			return fmt.Errorf("rule %d: unknown tone %q", i+1, r.Tone)
		}
	}
	return nil
}

func (e *Engine) apiSave(w http.ResponseWriter, r *http.Request) {
	var a Alarm
	if !decodeBody(w, r, &a) {
		return
	}
	if err := e.checkTones(a); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	a.DisabledBy = "" // the marker belongs to the voice bulk switch-off, never to a client
	saved, err := e.store.Put(a, e.clock.Now())
	switch {
	case errors.Is(err, ErrNotFound):
		fail(w, http.StatusNotFound, err.Error())
		return
	case err != nil:
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if !saved.Enabled {
		e.Dismiss(Selector{AlarmID: saved.ID})
	}
	e.event("saved", &saved, "", fmt.Sprintf("%d rule(s), enabled=%v", len(saved.Rules), saved.Enabled))
	e.Wake()
	e.respondAlarm(w, saved)
}

func (e *Engine) respondAlarm(w http.ResponseWriter, a Alarm) {
	robots := map[string]RobotView{}
	for _, r := range e.robotViews() {
		robots[r.ESN] = r
	}
	writeJSON(w, http.StatusOK, map[string]any{"alarm": e.view(a, e.clock.Now(), robots)})
}

type idBody struct {
	ID string `json:"id"`
}

func (e *Engine) apiDelete(w http.ResponseWriter, r *http.Request) {
	var b idBody
	if !decodeBody(w, r, &b) {
		return
	}
	a, ok := e.store.Get(b.ID)
	if !ok {
		fail(w, http.StatusNotFound, ErrNotFound.Error())
		return
	}
	e.Dismiss(Selector{AlarmID: b.ID})
	if err := e.store.Delete(b.ID); err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	e.event("deleted", &a, "", "deleted from the alarm list")
	e.Wake()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (e *Engine) apiToggle(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ID      string `json:"id"`
		Enabled bool   `json:"enabled"`
	}
	if !decodeBody(w, r, &b) {
		return
	}
	a, ok := e.store.Get(b.ID)
	if !ok {
		fail(w, http.StatusNotFound, ErrNotFound.Error())
		return
	}
	a.Enabled = b.Enabled
	saved, err := e.store.Put(a, e.clock.Now())
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if !saved.Enabled {
		e.Dismiss(Selector{AlarmID: saved.ID})
	}
	e.Wake()
	e.respondAlarm(w, saved)
}

func (e *Engine) apiSkipNext(w http.ResponseWriter, r *http.Request) {
	var b idBody
	if !decodeBody(w, r, &b) {
		return
	}
	date, err := e.SkipNext(b.ID, e.clock.Now())
	switch {
	case errors.Is(err, ErrNotFound):
		fail(w, http.StatusNotFound, err.Error())
	case err != nil:
		fail(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusOK, map[string]any{"skipped": date})
	}
}

func (e *Engine) apiUnskip(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ID   string `json:"id"`
		Date string `json:"date"`
	}
	if !decodeBody(w, r, &b) {
		return
	}
	a, ok := e.store.Get(b.ID)
	if !ok {
		fail(w, http.StatusNotFound, ErrNotFound.Error())
		return
	}
	kept := make([]string, 0, len(a.SkipDates))
	for _, d := range a.SkipDates {
		if d != b.Date {
			kept = append(kept, d)
		}
	}
	a.SkipDates = kept
	saved, err := e.store.Put(a, e.clock.Now())
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	e.Wake()
	e.respondAlarm(w, saved)
}

func (e *Engine) apiTest(w http.ResponseWriter, r *http.Request) {
	var b struct {
		ID    string `json:"id"`
		Alarm *Alarm `json:"alarm"`
		Robot string `json:"robot"`
		Rule  int    `json:"rule"`
	}
	if !decodeBody(w, r, &b) {
		return
	}
	var a Alarm
	switch {
	case b.Alarm != nil:
		a = *b.Alarm
	default:
		stored, ok := e.store.Get(b.ID)
		if !ok {
			fail(w, http.StatusNotFound, ErrNotFound.Error())
			return
		}
		a = stored
	}
	if err := e.checkTones(a); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	esn := b.Robot
	if esn == "" && len(a.Robots) > 0 {
		esn = a.Robots[0]
	}
	if err := e.RingNow(a, esn, b.Rule); err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"started": true})
}

type selBody struct {
	Robot   string `json:"robot"`
	AlarmID string `json:"alarm_id"`
	All     bool   `json:"all"`
	Minutes int    `json:"minutes"`
}

func (b selBody) selector() (Selector, string) {
	sel := Selector{AlarmID: b.AlarmID}
	if b.Robot != "" {
		esn, err := NormalizeESN(b.Robot)
		if err != nil {
			return sel, err.Error()
		}
		sel.ESN = esn
	}
	if sel.ESN == "" && sel.AlarmID == "" && !b.All {
		return sel, "say which robot or alarm, or set all=true"
	}
	return sel, ""
}

func (e *Engine) apiDismiss(w http.ResponseWriter, r *http.Request) {
	var b selBody
	if !decodeBody(w, r, &b) {
		return
	}
	sel, msg := b.selector()
	if msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"dismissed": e.Dismiss(sel)})
}

func (e *Engine) apiSnooze(w http.ResponseWriter, r *http.Request) {
	var b selBody
	if !decodeBody(w, r, &b) {
		return
	}
	sel, msg := b.selector()
	if msg != "" {
		fail(w, http.StatusBadRequest, msg)
		return
	}
	if b.Minutes < 0 || b.Minutes > maxSnoozeMin {
		fail(w, http.StatusBadRequest, fmt.Sprintf("minutes must be 0-%d", maxSnoozeMin))
		return
	}
	writeJSON(w, http.StatusOK, e.Snooze(sel, b.Minutes))
}

func (e *Engine) apiSettings(w http.ResponseWriter, r *http.Request) {
	var s Settings
	if !decodeBody(w, r, &s) {
		return
	}
	saved, err := e.store.SetSettings(s)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	if saved.Paused {
		e.Dismiss(Selector{})
	}
	e.Wake()
	writeJSON(w, http.StatusOK, map[string]any{"settings": saved})
}

func (e *Engine) apiTones(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"tones": e.tones.List()})
}

func (e *Engine) apiTonePreview(w http.ResponseWriter, r *http.Request) {
	pcm, err := e.tones.PCM(r.URL.Query().Get("id"))
	if err != nil {
		fail(w, http.StatusNotFound, err.Error())
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(EncodeWAV(pcm))
}

func (e *Engine) apiToneUpload(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get(uiHeader) != uiHeaderVal {
		fail(w, http.StatusBadRequest, "missing "+uiHeader+" header")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes+(64<<10))
	if err := r.ParseMultipartForm(maxUploadBytes); err != nil {
		fail(w, http.StatusBadRequest, "upload too large or malformed: "+err.Error())
		return
	}
	file, _, err := r.FormFile("file")
	if err != nil {
		fail(w, http.StatusBadRequest, "attach the WAV as the form field \"file\"")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxUploadBytes+1))
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	id, err := e.tones.AddWAV(strings.TrimSpace(r.FormValue("name")), data)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	e.event("tone", nil, "", "custom tone "+id+" added")
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "tones": e.tones.List()})
}

func (e *Engine) apiToneDelete(w http.ResponseWriter, r *http.Request) {
	var b idBody
	if !decodeBody(w, r, &b) {
		return
	}
	for _, a := range e.store.Alarms() {
		if a.Tone == b.ID {
			fail(w, http.StatusConflict, "the alarm "+a.Name+" uses this tone")
			return
		}
		for _, rl := range a.Rules {
			if rl.Tone == b.ID {
				fail(w, http.StatusConflict, "the alarm "+a.Name+" uses this tone in a rule")
				return
			}
		}
	}
	switch err := e.tones.Delete(b.ID); {
	case errors.Is(err, ErrNotFound):
		fail(w, http.StatusNotFound, err.Error())
	case err != nil:
		fail(w, http.StatusBadRequest, err.Error())
	default:
		e.event("tone", nil, "", "custom tone "+b.ID+" removed")
		writeJSON(w, http.StatusOK, map[string]any{"tones": e.tones.List()})
	}
}
