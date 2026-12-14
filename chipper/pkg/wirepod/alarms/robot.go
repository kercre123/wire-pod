package alarms

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode"
)

const maxTagStrips = 64

// Logf is the package log sink. The wire-pod glue replaces it with the pod logger.
var Logf = func(format string, args ...any) { log.Printf("alarms: "+format, args...) }

// Clock is the time source. Tests substitute a manual clock.
type Clock interface {
	Now() time.Time
	After(d time.Duration) <-chan time.Time
}

type realClock struct{}

func (realClock) Now() time.Time                         { return time.Now() }
func (realClock) After(d time.Duration) <-chan time.Time { return time.After(d) }

// RingPlan is one ring cycle for one robot: an optional tone, then an optional spoken message.
type RingPlan struct {
	ESN           string
	PCM           []byte // 16 kHz mono signed 16-bit little-endian; empty means no tone
	Volume        int    // 1-100, applied to the tone stream
	Say           string // spoken at the robot's own volume; empty means no message
	OverrideQuiet bool
	Test          bool
}

// Provider is the robot side of the system.
type Provider interface {
	// Enrolled lists the serials the pod can reach.
	Enrolled() []string
	// Ring plays one cycle and returns when it has finished or ctx is cancelled. It must release
	// everything it holds (behaviour control, audio stream) before returning, including on cancel.
	// It returns *SuppressedError when the cycle was deliberately not played.
	Ring(ctx context.Context, plan RingPlan) error
	// Quiet reports whether quiet mode is on for esn; SetQuiet turns it on or off.
	Quiet(esn string) bool
	SetQuiet(esn string, on bool) error
}

// SuppressedError says a ring was deliberately not played (quiet mode).
type SuppressedError struct{ Reason string }

func (e *SuppressedError) Error() string { return "suppressed: " + e.Reason }

// ExpandMessage fills {time} {name} {day} {date} {snoozes} in a message template and makes the result
// safe to speak: unknown tags vanish, control characters and markdown stars are dropped.
func ExpandMessage(tmpl string, a Alarm, at time.Time, loc *time.Location, snoozes int) string {
	return ExpandMessageForRobot(tmpl, a, at, loc, snoozes, "")
}

// ExpandMessageForRobot also expands {robot} to the target robot's spoken name or serial.
func ExpandMessageForRobot(tmpl string, a Alarm, at time.Time, loc *time.Location, snoozes int, robotLabel string) string {
	t := at.In(loc)
	r := strings.NewReplacer(
		"{time}", t.Format("3:04 PM"),
		"{name}", a.Name,
		"{day}", t.Weekday().String(),
		"{date}", t.Format("January 2"),
		"{snoozes}", fmt.Sprint(snoozes),
		"{robot}", robotLabel,
	)
	out := r.Replace(tmpl)
	for range maxTagStrips { // each pass removes one unknown tag; a message cannot hold more than this
		i := strings.Index(out, "{")
		j := strings.Index(out, "}")
		if i < 0 || j < i {
			break
		}
		out = out[:i] + out[j+1:]
	}
	var b strings.Builder
	for _, c := range out {
		if unicode.IsControl(c) || c == '*' || c == '_' || c == '`' {
			continue
		}
		b.WriteRune(c)
	}
	s := strings.Join(strings.Fields(b.String()), " ")
	if rs := []rune(s); len(rs) > 400 {
		s = string(rs[:400])
	}
	return s
}
