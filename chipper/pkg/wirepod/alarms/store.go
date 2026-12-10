package alarms

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const (
	configFileName = "alarms.json"
	stateFileName  = "alarmState.json"
	maxEvents      = 100
	maxFiredKeys   = 2048
	firedKeepFor   = 72 * time.Hour
)

// maxFileBytes bounds a data file on read AND on write, so the loader never refuses what the saver wrote.
var maxFileBytes int64 = 4 << 20

// ErrNotFound is returned when an alarm id does not exist.
var ErrNotFound = errors.New("alarm not found")

type configFile struct {
	Version  int      `json:"version"`
	Settings Settings `json:"settings"`
	Alarms   []Alarm  `json:"alarms"`
}

type stateFile struct {
	Version     int                  `json:"version"`
	Fired       map[string]time.Time `json:"fired"`
	Sessions    []SessionSnap        `json:"sessions"`
	Events      []Event              `json:"events"`
	QuietLifted []string             `json:"quiet_lifted,omitempty"`
}

// Store persists alarms (alarms.json) and runtime state (alarmState.json) under one directory.
// Every mutation is written atomically before it returns.
type Store struct {
	mu      sync.Mutex
	dir     string
	cfg     configFile
	state   stateFile
	loadErr string
}

// OpenStore loads the store at dir, creating the directory if needed. A file that cannot be
// parsed is moved aside (never overwritten) and reported through LoadError.
func OpenStore(dir string) (*Store, error) {
	if dir == "" {
		return nil, errors.New("alarm store: empty directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("alarm store: %w", err)
	}
	s := &Store{dir: dir}
	s.cfg = configFile{Version: schemaVersion, Settings: Settings{GraceSec: defaultGraceSec}}
	s.state = stateFile{Version: schemaVersion, Fired: map[string]time.Time{}}
	s.loadInto(configFileName, &s.cfg)
	s.loadInto(stateFileName, &s.state)
	if s.state.Fired == nil {
		s.state.Fired = map[string]time.Time{}
	}
	if st, err := NormalizeSettings(s.cfg.Settings); err == nil {
		s.cfg.Settings = st
	} else {
		s.loadErr += " settings invalid: " + err.Error()
		s.cfg.Settings = Settings{GraceSec: defaultGraceSec}
	}
	return s, nil
}

func (s *Store) loadInto(name string, v any) {
	path := filepath.Join(s.dir, name)
	data, err := readLimited(path)
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err == nil {
		err = json.Unmarshal(data, v)
	}
	if err != nil {
		aside := fmt.Sprintf("%s.corrupt-%d", path, time.Now().Unix())
		if rerr := os.Rename(path, aside); rerr != nil {
			aside = "(could not move aside: " + rerr.Error() + ")"
		}
		s.loadErr += fmt.Sprintf(" %s unreadable (%v), kept as %s;", name, err, aside)
	}
}

func readLimited(path string) ([]byte, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if st.Size() > maxFileBytes {
		return nil, fmt.Errorf("file is %d bytes, limit %d", st.Size(), maxFileBytes)
	}
	return os.ReadFile(path)
}

// LoadError reports files that were unreadable at open time ("" when clean).
func (s *Store) LoadError() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadErr
}

// atomicWrite writes data to path through a temp file in the same directory.
func atomicWrite(path string, data []byte, perm os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	cleanup := func() { _ = os.Remove(name) }
	if err = tmp.Chmod(perm); err != nil {
		tmp.Close()
		cleanup()
		return err
	}
	if _, err = tmp.Write(data); err != nil {
		tmp.Close()
		cleanup()
		return err
	}
	if err = tmp.Sync(); err != nil {
		tmp.Close()
		cleanup()
		return err
	}
	if err = tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err = os.Rename(name, path); err != nil {
		cleanup()
		return err
	}
	if d, derr := os.Open(filepath.Dir(path)); derr == nil {
		_ = d.Sync() // durability of the rename; a failure here cannot undo it
		d.Close()
	}
	return nil
}

// errTooLarge is returned instead of writing a file the loader would refuse on the next start.
var errTooLarge = errors.New("alarm data would exceed the size limit; remove an alarm or shorten messages")

func (s *Store) saveConfigLocked() error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false) // "&" and "<" in a message must not triple in size on disk
	enc.SetIndent("", "  ")
	if err := enc.Encode(s.cfg); err != nil {
		return err
	}
	if int64(buf.Len()) > maxFileBytes {
		return errTooLarge
	}
	return atomicWrite(filepath.Join(s.dir, configFileName), buf.Bytes(), 0o600)
}

func (s *Store) saveStateLocked() error {
	b, err := json.Marshal(s.state)
	if err != nil {
		return err
	}
	return atomicWrite(filepath.Join(s.dir, stateFileName), b, 0o600)
}

func newID() (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return "a_" + hex.EncodeToString(b[:]), nil
}

// Settings returns the pod-wide settings.
func (s *Store) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg.Settings
}

// SetSettings validates and stores pod-wide settings.
func (s *Store) SetSettings(in Settings) (Settings, error) {
	st, err := NormalizeSettings(in)
	if err != nil {
		return st, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.cfg.Settings
	s.cfg.Settings = st
	if err = s.saveConfigLocked(); err != nil {
		s.cfg.Settings = old
		return old, err
	}
	return st, nil
}

// Alarms returns a copy of every alarm, ordered by name then id.
func (s *Store) Alarms() []Alarm {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Alarm, len(s.cfg.Alarms))
	copy(out, s.cfg.Alarms)
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Get returns one alarm by id.
func (s *Store) Get(id string) (Alarm, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, a := range s.cfg.Alarms {
		if a.ID == id {
			return a, true
		}
	}
	return Alarm{}, false
}

// Put creates (empty ID) or replaces (existing ID) an alarm. The alarm is validated; UpdatedAt is
// set to now, which also stops the edit from retroactively firing an earlier time today.
func (s *Store) Put(in Alarm, now time.Time) (Alarm, error) {
	in.SkipDates = pruneSkipDates(in.SkipDates, now)
	a, err := Normalize(in)
	if err != nil {
		return a, err
	}
	if a.Enabled {
		a.DisabledBy = "" // only a bulk switch-off may leave a marker, and it is gone once the alarm is on
	}
	if hasDays(a) {
		a.AutoDelete = false // a voice one-off that was edited into a recurring alarm is no longer a one-off
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if in.ID != "" && !idPatternOK(in.ID) {
		return a, errors.New("invalid alarm id")
	}
	idx := -1
	for i, e := range s.cfg.Alarms {
		if in.ID != "" && e.ID == in.ID {
			idx = i
		}
	}
	if in.ID != "" && idx < 0 {
		return a, ErrNotFound
	}
	old := append([]Alarm(nil), s.cfg.Alarms...)
	if idx < 0 {
		if len(s.cfg.Alarms) >= maxAlarms {
			return a, fmt.Errorf("at most %d alarms", maxAlarms)
		}
		if a.ID, err = s.freshIDLocked(); err != nil {
			return a, err
		}
		a.CreatedAt = now
		s.cfg.Alarms = append(s.cfg.Alarms, a)
	} else {
		a.ID = in.ID
		a.CreatedAt = s.cfg.Alarms[idx].CreatedAt
		s.cfg.Alarms[idx] = a
	}
	a.UpdatedAt = now
	for i := range s.cfg.Alarms {
		if s.cfg.Alarms[i].ID == a.ID {
			s.cfg.Alarms[i].UpdatedAt = now
		}
	}
	if err = s.saveConfigLocked(); err != nil {
		s.cfg.Alarms = old
		return a, err
	}
	return a, nil
}

func idPatternOK(id string) bool { return idPattern.MatchString(id) }

func hasDays(a Alarm) bool {
	for _, r := range a.Rules {
		if len(r.Days) > 0 {
			return true
		}
	}
	return false
}

// pruneSkipDates drops skip dates that are safely in the past. Two days of slack covers every zone,
// so a date that is still "today" somewhere is never dropped.
func pruneSkipDates(in []string, now time.Time) []string {
	cut := now.UTC().AddDate(0, 0, -2).Format(dateLayout)
	out := make([]string, 0, len(in))
	for _, d := range in {
		if len(d) != len(dateLayout) || d >= cut {
			out = append(out, d)
		}
	}
	return out
}

func (s *Store) freshIDLocked() (string, error) {
	for range 16 {
		id, err := newID()
		if err != nil {
			return "", err
		}
		taken := false
		for _, e := range s.cfg.Alarms {
			if e.ID == id {
				taken = true
			}
		}
		if !taken {
			return id, nil
		}
	}
	return "", errors.New("could not allocate an alarm id")
}

// Delete removes an alarm and any state that refers to it.
func (s *Store) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, e := range s.cfg.Alarms {
		if e.ID == id {
			idx = i
		}
	}
	if idx < 0 {
		return ErrNotFound
	}
	old := append([]Alarm(nil), s.cfg.Alarms...)
	s.cfg.Alarms = append(s.cfg.Alarms[:idx:idx], s.cfg.Alarms[idx+1:]...)
	if err := s.saveConfigLocked(); err != nil {
		s.cfg.Alarms = old
		return err
	}
	return nil
}

// Fired reports whether key has already rung (or been recorded as missed).
func (s *Store) Fired(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.state.Fired[key]
	return ok
}

// MarkFired records key and prunes records older than firedKeepFor (bounded at maxFiredKeys).
func (s *Store) MarkFired(key string, at, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous := make(map[string]time.Time, len(s.state.Fired))
	for k, v := range s.state.Fired {
		previous[k] = v
	}
	s.state.Fired[key] = at
	for k, v := range s.state.Fired {
		if now.Sub(v) > firedKeepFor {
			delete(s.state.Fired, k)
		}
	}
	for len(s.state.Fired) > maxFiredKeys {
		oldest, oldestAt := "", time.Time{}
		for k, v := range s.state.Fired {
			if oldest == "" || v.Before(oldestAt) {
				oldest, oldestAt = k, v
			}
		}
		delete(s.state.Fired, oldest)
	}
	if err := s.saveStateLocked(); err != nil {
		s.state.Fired = previous
		return err
	}
	return nil
}

// Sessions returns the persisted live sessions.
func (s *Store) Sessions() []SessionSnap {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]SessionSnap(nil), s.state.Sessions...)
}

// SaveSessions replaces the persisted live sessions.
func (s *Store) SaveSessions(snaps []SessionSnap) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Sessions = append([]SessionSnap(nil), snaps...)
	return s.saveStateLocked()
}

// AddEvent appends to the capped history.
func (s *Store) AddEvent(e Event) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state.Events = append(s.state.Events, e)
	if len(s.state.Events) > maxEvents {
		s.state.Events = append([]Event(nil), s.state.Events[len(s.state.Events)-maxEvents:]...)
	}
	return s.saveStateLocked()
}

// Events returns the history, newest last.
func (s *Store) Events() []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Event(nil), s.state.Events...)
}

// QuietLifted lists robots whose quiet mode this system lifted and has not yet restored.
func (s *Store) QuietLifted() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.state.QuietLifted...)
}

// SetQuietLifted records (on=true) or clears (on=false) a lifted-quiet marker for esn.
func (s *Store) SetQuietLifted(esn string, on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	kept := make([]string, 0, len(s.state.QuietLifted)+1)
	for _, e := range s.state.QuietLifted {
		if e != esn {
			kept = append(kept, e)
		}
	}
	if on {
		kept = append(kept, esn)
	}
	s.state.QuietLifted = kept
	return s.saveStateLocked()
}
