package alarms

import (
	"context"
	"sync"
	"testing"
	"time"
)

// fakeClock is a manual clock: After channels fire only from Advance.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

type fakeTimer struct {
	at time.Time
	ch chan time.Time
}

func newFakeClock(t time.Time) *fakeClock { return &fakeClock{now: t} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) After(d time.Duration) <-chan time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	ft := &fakeTimer{at: c.now.Add(d), ch: make(chan time.Time, 1)}
	if d <= 0 {
		ft.ch <- c.now
		return ft.ch
	}
	c.timers = append(c.timers, ft)
	return ft.ch
}

// Advance moves time forward and fires every timer that has come due.
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	var keep []*fakeTimer
	var fire []*fakeTimer
	for _, t := range c.timers {
		if !t.at.After(c.now) {
			fire = append(fire, t)
		} else {
			keep = append(keep, t)
		}
	}
	c.timers = keep
	now := c.now
	c.mu.Unlock()
	for _, t := range fire {
		t.ch <- now
	}
}

func (c *fakeClock) Set(t time.Time) {
	c.mu.Lock()
	c.now = t
	c.mu.Unlock()
}

// fakeProvider records ring cycles and lets a test script the robot.
type fakeProvider struct {
	mu       sync.Mutex
	enrolled []string
	rings    []RingPlan
	quiet    map[string]bool
	hook     func(ctx context.Context, p RingPlan) error
	setQuiet []string // "esn:on" / "esn:off" in call order
	failSet  bool
}

func newFakeProvider(esns ...string) *fakeProvider {
	return &fakeProvider{enrolled: esns, quiet: map[string]bool{}}
}

func (f *fakeProvider) Enrolled() []string { return append([]string(nil), f.enrolled...) }

func (f *fakeProvider) Ring(ctx context.Context, p RingPlan) error {
	f.mu.Lock()
	f.rings = append(f.rings, p)
	hook := f.hook
	f.mu.Unlock()
	if hook != nil {
		return hook(ctx, p)
	}
	return nil
}

func (f *fakeProvider) Quiet(esn string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.quiet[esn]
}

func (f *fakeProvider) SetQuiet(esn string, on bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failSet {
		return context.DeadlineExceeded
	}
	f.quiet[esn] = on
	state := "off"
	if on {
		state = "on"
	}
	f.setQuiet = append(f.setQuiet, esn+":"+state)
	return nil
}

func (f *fakeProvider) ringCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.rings)
}

func (f *fakeProvider) lastRing() RingPlan {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.rings[len(f.rings)-1]
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(2 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func mustLoc(t *testing.T, name string) *time.Location {
	t.Helper()
	l, err := time.LoadLocation(name)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// testRig is a started engine on a temp dir with fake time and a fake robot.
type testRig struct {
	t     *testing.T
	dir   string
	clock *fakeClock
	prov  *fakeProvider
	store *Store
	tones *ToneLibrary
	eng   *Engine
	loc   *time.Location
}

func newRig(t *testing.T, start time.Time, esns ...string) *testRig {
	t.Helper()
	dir := t.TempDir()
	r := &testRig{t: t, dir: dir, clock: newFakeClock(start), prov: newFakeProvider(esns...), loc: mustLoc(t, "America/Toronto")}
	r.open()
	return r
}

func (r *testRig) open() {
	var err error
	if r.store, err = OpenStore(r.dir); err != nil {
		r.t.Fatal(err)
	}
	if r.tones, err = NewToneLibrary(r.dir); err != nil {
		r.t.Fatal(err)
	}
	if _, err = r.store.SetSettings(Settings{Timezone: "America/Toronto", GraceSec: defaultGraceSec}); err != nil {
		r.t.Fatal(err)
	}
	r.eng = NewEngine(r.store, r.tones, r.prov, r.clock)
}

func (r *testRig) start() {
	r.t.Helper()
	if err := r.eng.Start(context.Background()); err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(r.eng.Close)
}

// restart simulates a pod restart: stop the engine, reopen the store from disk, start again.
func (r *testRig) restart() {
	r.t.Helper()
	r.eng.Close()
	r.open()
	if err := r.eng.Start(context.Background()); err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(r.eng.Close)
}

func (r *testRig) add(a Alarm) Alarm {
	r.t.Helper()
	saved, err := r.store.Put(a, r.clock.Now())
	if err != nil {
		r.t.Fatal(err)
	}
	r.eng.Wake()
	return saved
}

// settle advances the clock in steps so timers and the scan loop see every intermediate time.
func (r *testRig) settle(total, step time.Duration) {
	r.t.Helper()
	for done := time.Duration(0); done < total; done += step {
		r.clock.Advance(step)
		r.eng.Wake()
		time.Sleep(3 * time.Millisecond)
	}
}

func weekdayAlarm(name, hhmm string, esn string) Alarm {
	return Alarm{Name: name, Enabled: true, Robots: []string{esn},
		Rules: []Rule{{Days: []string{"mon", "tue", "wed", "thu", "fri"}, Time: hhmm}}}
}

func eventKinds(evs []Event) []string {
	out := make([]string, len(evs))
	for i, e := range evs {
		out[i] = e.Kind
	}
	return out
}

func countKind(evs []Event, kind string) int {
	n := 0
	for _, e := range evs {
		if e.Kind == kind {
			n++
		}
	}
	return n
}
