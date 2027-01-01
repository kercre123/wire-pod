// Package alarms is the pod-hosted alarm system: stored alarms with per-day rules, tones and
// spoken messages, a scheduler, snooze/dismiss, a voice parser and an HTTP API.
//
// It is deliberately free of wire-pod imports so it can be tested without a robot: the robot
// side is the Provider interface (robot.go), the clock is the Clock interface (engine.go).
package alarms

import (
	"slices"
	"time"
)

const (
	schemaVersion = 1

	maxAlarms         = 64
	maxRulesPerAlarm  = 32
	maxRobotsPerAlarm = 16
	maxSkipDates      = 64
	maxNameRunes      = 64
	maxLabelRunes     = 64
	maxRobotNameRunes = 40
	maxMessageRunes   = 240
	maxIDRunes        = 48

	defaultTone       = "classic"
	defaultVolume     = 80
	defaultRepeatSec  = 30
	minRepeatSec      = 10
	maxRepeatSec      = 600
	defaultRingMaxSec = 300
	minRingMaxSec     = 30
	maxRingMaxSec     = 1800
	defaultSnoozeMin  = 9
	maxSnoozeMin      = 60
	defaultSnoozeMax  = 3
	maxSnoozeMax      = 10
	defaultGraceSec   = 600
	maxGraceSec       = 3600
	defaultMessage    = "Wake up. It is {time}."
	toneCustomPrefix  = "custom:"
)

// Rule is one schedule line of an alarm. Days+Time repeat weekly; Date+Time fires once.
type Rule struct {
	Label   string   `json:"label,omitempty"`
	Days    []string `json:"days,omitempty"` // mon..sun
	Date    string   `json:"date,omitempty"` // YYYY-MM-DD, one-shot (Days must be empty)
	Time    string   `json:"time"`           // HH:MM, 24 hour
	Robots  []string `json:"robots,omitempty"`
	Tone    string   `json:"tone,omitempty"` // overrides Alarm.Tone
	Message string   `json:"message,omitempty"`
	Volume  int      `json:"volume,omitempty"` // overrides Alarm.Volume (1..100)
}

// RingPolicy says how a ringing alarm repeats and when it gives up.
type RingPolicy struct {
	RepeatSec int  `json:"repeat_sec"` // gap between ring cycles
	MaxSec    int  `json:"max_sec"`    // stop ringing after this long without a response
	Escalate  bool `json:"escalate"`   // tone volume steps up each cycle
}

// SnoozePolicy says how long a snooze lasts and how many are allowed. Max 0 means the default
// (3); Disabled refuses every snooze request.
type SnoozePolicy struct {
	Minutes  int  `json:"minutes"`
	Max      int  `json:"max"`
	Disabled bool `json:"disabled,omitempty"`
}

// Alarm is one stored alarm.
type Alarm struct {
	ID                 string         `json:"id"`
	Name               string         `json:"name"`
	Enabled            bool           `json:"enabled"`
	Robots             []string       `json:"robots"`                  // ESNs; empty = every enrolled robot
	RobotVolumes       map[string]int `json:"robot_volumes,omitempty"` // optional per-robot volume override (1..100)
	Timezone           string         `json:"timezone,omitempty"`      // IANA; empty = settings default
	Rules              []Rule         `json:"rules"`
	Tone               string         `json:"tone"`
	Message            string         `json:"message"`
	Volume             int            `json:"volume"`
	Ring               RingPolicy     `json:"ring"`
	Snooze             SnoozePolicy   `json:"snooze"`
	OverrideQuiet      bool           `json:"override_quiet"`                // ring even while the robot is in quiet mode
	IndependentDismiss bool           `json:"independent_dismiss,omitempty"` // dismiss/snooze only the speaking robot instead of all siblings
	AutoDelete         bool           `json:"auto_delete,omitempty"`         // a one-off made by voice: removed once it has rung
	DisabledBy         string         `json:"disabled_by,omitempty"`         // set by a voice "cancel all"; "turn on all" restores only these
	SkipDates          []string       `json:"skip_dates,omitempty"`
	CreatedAt          time.Time      `json:"created_at"`
	UpdatedAt          time.Time      `json:"updated_at"`
}

// TargetsRobot reports whether the alarm (or any of its per-rule overrides) targets esn.
func (a Alarm) TargetsRobot(esn string) bool {
	if len(a.Robots) == 0 || slices.Contains(a.Robots, esn) {
		return true
	}
	for _, r := range a.Rules {
		if len(r.Robots) > 0 && slices.Contains(r.Robots, esn) {
			return true
		}
	}
	return false
}

// Settings are the pod-wide alarm settings.
type Settings struct {
	Timezone     string            `json:"timezone"`                // default IANA zone; empty = the pod's local zone
	GraceSec     int               `json:"grace_sec"`               // how late a missed alarm may still ring after downtime
	Paused       bool              `json:"paused"`                  // master switch: nothing rings while true
	PausedRobots []string          `json:"paused_robots,omitempty"` // per-robot pause ESNs
	RobotNames   map[string]string `json:"robot_names,omitempty"`   // optional user-assigned nicknames by ESN
}

// IsRobotPaused reports whether alarms are paused individually for esn.
func (s Settings) IsRobotPaused(esn string) bool {
	return slices.Contains(s.PausedRobots, esn)
}

// Event is one line of the persisted alarm history.
type Event struct {
	At      time.Time `json:"at"`
	Kind    string    `json:"kind"` // fired, snoozed, dismissed, expired, missed, suppressed, error, created, deleted, ...
	AlarmID string    `json:"alarm_id,omitempty"`
	Alarm   string    `json:"alarm,omitempty"`
	Robot   string    `json:"robot,omitempty"`
	Detail  string    `json:"detail,omitempty"`
}

// SessionState is the lifecycle of one ringing alarm on one robot.
type SessionState string

const (
	StateRinging SessionState = "ringing"
	StateSnoozed SessionState = "snoozed"
)

// SessionSnap is the persisted, restart-surviving view of a live session.
type SessionSnap struct {
	AlarmID     string       `json:"alarm_id"`
	Robot       string       `json:"robot"`
	Rule        int          `json:"rule"`
	State       SessionState `json:"state"`
	StartedAt   time.Time    `json:"started_at"`   // first fire
	WindowStart time.Time    `json:"window_start"` // start of the current ring window (resets after snooze)
	SnoozeUntil time.Time    `json:"snooze_until,omitempty"`
	Snoozes     int          `json:"snoozes"`
	Cycles      int          `json:"cycles"`
	Test        bool         `json:"test,omitempty"`
}

// Defaults fills unset policy fields. It never changes an explicit value.
func (a *Alarm) applyDefaults() {
	if a.Tone == "" {
		a.Tone = defaultTone
	}
	if a.Volume == 0 {
		a.Volume = defaultVolume
	}
	if a.Message == "" {
		a.Message = defaultMessage
	}
	if a.Ring.RepeatSec == 0 {
		a.Ring.RepeatSec = defaultRepeatSec
	}
	if a.Ring.MaxSec == 0 {
		a.Ring.MaxSec = defaultRingMaxSec
	}
	if a.Snooze.Minutes == 0 {
		a.Snooze.Minutes = defaultSnoozeMin
	}
	if a.Snooze.Max == 0 {
		a.Snooze.Max = defaultSnoozeMax
	}
}
