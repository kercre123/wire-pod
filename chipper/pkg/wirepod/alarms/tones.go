package alarms

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

const (
	// ToneRate is the sample rate of every tone handed to a robot (16 kHz, mono, signed 16 bit LE).
	ToneRate        = 16000
	toneDirName     = "alarm-tones"
	maxToneSeconds  = 20
	maxToneBytes    = ToneRate * 2 * maxToneSeconds
	maxCustomTones  = 24
	maxUploadBytes  = 3 << 20
	toneNameMaxRune = 40
)

// ToneInfo describes one selectable tone.
type ToneInfo struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Builtin  bool    `json:"builtin"`
	Seconds  float64 `json:"seconds"`
	Describe string  `json:"describe,omitempty"`
}

type builtinTone struct {
	id, name, describe string
	gen                func() []int16
}

var builtinTones = []builtinTone{
	{"classic", "Classic beeps", "Two sets of four digital beeps", genClassic},
	{"chime", "Rising chime", "Three bell notes climbing", genChime},
	{"bell", "Bell", "One long struck bell", genBell},
	{"gentle", "Gentle arpeggio", "Soft slow rising arpeggio", genGentle},
	{"urgent", "Urgent siren", "Rapid alternating pitch", genUrgent},
	{"sunrise", "Sunrise sweep", "A slow rising glide", genSunrise},
	{"none", "No tone (message only)", "Silence; only the spoken message", func() []int16 { return nil }},
}

var (
	builtinOnce sync.Once
	builtinPCM  map[string][]byte
)

func builtinCache() map[string][]byte {
	builtinOnce.Do(func() {
		builtinPCM = make(map[string][]byte, len(builtinTones))
		for _, t := range builtinTones {
			builtinPCM[t.id] = pcmBytes(t.gen())
		}
	})
	return builtinPCM
}

func pcmBytes(s []int16) []byte {
	out := make([]byte, len(s)*2)
	for i, v := range s {
		out[2*i] = byte(uint16(v))
		out[2*i+1] = byte(uint16(v) >> 8)
	}
	return out
}

func samples(seconds float64) int { return int(seconds * ToneRate) }

// env is a short attack and a linear release so a note never clicks.
func env(i, n int) float64 {
	const edge = ToneRate / 200 // 5 ms
	a, r := 1.0, 1.0
	if i < edge {
		a = float64(i) / edge
	}
	if n-i < edge {
		r = float64(n-i) / edge
	}
	return math.Min(a, r)
}

func beep(freq, seconds, amp float64) []int16 {
	n := samples(seconds)
	out := make([]int16, n)
	for i := range out {
		t := float64(i) / ToneRate
		v := math.Sin(2*math.Pi*freq*t) + 0.25*math.Sin(2*math.Pi*2*freq*t)
		out[i] = int16(amp * 0.8 * v * env(i, n) * math.MaxInt16)
	}
	return out
}

func silence(seconds float64) []int16 { return make([]int16, samples(seconds)) }

func concat(parts ...[]int16) []int16 {
	var out []int16
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// struck is a decaying bell-like note: inharmonic partials with exponential decay.
func struck(freq, seconds, amp float64) []int16 {
	partials := []struct{ ratio, gain, decay float64 }{{1, 1, 3.0}, {2.0, 0.5, 4.5}, {2.76, 0.35, 6.0}, {5.4, 0.15, 9.0}}
	n := samples(seconds)
	out := make([]int16, n)
	for i := range out {
		t := float64(i) / ToneRate
		v := 0.0
		for _, p := range partials {
			v += p.gain * math.Sin(2*math.Pi*freq*p.ratio*t) * math.Exp(-p.decay*t)
		}
		out[i] = int16(amp * 0.55 * v * env(i, n) * math.MaxInt16)
	}
	return out
}

func genClassic() []int16 {
	group := concat(beep(1760, 0.12, 1), silence(0.08), beep(1760, 0.12, 1), silence(0.08),
		beep(1760, 0.12, 1), silence(0.08), beep(1760, 0.12, 1))
	return concat(group, silence(0.45), group, silence(0.2))
}

func genChime() []int16 {
	return concat(struck(523.25, 1.1, 1), struck(659.25, 1.1, 1), struck(783.99, 1.8, 1))
}

func genBell() []int16 { return concat(struck(440, 3.2, 1), silence(0.2)) }

func genGentle() []int16 {
	notes := []float64{261.63, 329.63, 392.0, 523.25, 392.0, 329.63}
	var out []int16
	for _, f := range notes {
		out = append(out, struck(f, 0.7, 0.6)...)
	}
	return concat(out, silence(0.3))
}

func genUrgent() []int16 {
	var out []int16
	for range 6 {
		out = append(out, beep(1200, 0.18, 1)...)
		out = append(out, beep(800, 0.18, 1)...)
	}
	return concat(out, silence(0.2))
}

func genSunrise() []int16 {
	const seconds = 4.0
	n := samples(seconds)
	out := make([]int16, n)
	phase := 0.0
	for i := range out {
		p := float64(i) / float64(n)
		freq := 392 * math.Pow(2, 1.6*p) // ~1.6 octaves
		phase += 2 * math.Pi * freq / ToneRate
		amp := 0.15 + 0.7*p
		out[i] = int16(amp * 0.8 * math.Sin(phase) * env(i, n) * math.MaxInt16)
	}
	return concat(out, silence(0.3))
}

type customTone struct {
	slug string
	pcm  []byte
	sec  float64
}

// ToneLibrary is the builtin set plus the custom tones stored under dir/alarm-tones.
type ToneLibrary struct {
	dir          string
	mu           sync.Mutex
	customLoaded bool
	custom       map[string]customTone
}

// NewToneLibrary opens (and creates) the custom tone directory.
func NewToneLibrary(dataDir string) (*ToneLibrary, error) {
	d := filepath.Join(dataDir, toneDirName)
	if err := os.MkdirAll(d, 0o700); err != nil {
		return nil, err
	}
	return &ToneLibrary{dir: d, custom: map[string]customTone{}}, nil
}

var toneSlug = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(name string) string {
	s := strings.Trim(toneSlug.ReplaceAllString(strings.ToLower(name), "-"), "-")
	if len(s) > toneNameMaxRune {
		s = strings.Trim(s[:toneNameMaxRune], "-")
	}
	return s
}

func (l *ToneLibrary) customPath(id string) (string, error) {
	slug := strings.TrimPrefix(id, toneCustomPrefix)
	if slug == id || !tonePattern.MatchString(id) || slug == "" || strings.ContainsAny(slug, "/\\.") {
		return "", errors.New("invalid custom tone id")
	}
	return filepath.Join(l.dir, slug+".pcm"), nil
}

func (l *ToneLibrary) ensureLoadedLocked() {
	if l.customLoaded {
		return
	}
	l.customLoaded = true
	entries, err := os.ReadDir(l.dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".pcm") {
			continue
		}
		slug := strings.TrimSuffix(name, ".pcm")
		id := toneCustomPrefix + slug
		if !tonePattern.MatchString(id) {
			continue
		}
		data, rerr := os.ReadFile(filepath.Join(l.dir, name))
		if rerr != nil || len(data) > maxToneBytes || len(data)%2 != 0 {
			continue
		}
		l.custom[id] = customTone{slug: slug, pcm: data, sec: toneSeconds(data)}
	}
}

// PCM returns the tone as 16 kHz mono signed 16-bit little-endian samples.
func (l *ToneLibrary) PCM(id string) ([]byte, error) {
	if id == "" {
		id = defaultTone
	}
	if pcm, ok := builtinCache()[id]; ok {
		return pcm, nil
	}
	if !strings.HasPrefix(id, toneCustomPrefix) || l == nil {
		return nil, fmt.Errorf("unknown tone %q", id)
	}
	if _, err := l.customPath(id); err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLoadedLocked()
	ct, ok := l.custom[id]
	if !ok {
		return nil, fmt.Errorf("unknown tone %q", id)
	}
	return ct.pcm, nil
}

// Exists reports whether id names a usable tone.
func (l *ToneLibrary) Exists(id string) bool {
	_, err := l.PCM(id)
	return err == nil
}

func toneSeconds(pcm []byte) float64 { return float64(len(pcm)/2) / ToneRate }

// List returns builtin tones first, then custom tones by name.
func (l *ToneLibrary) List() []ToneInfo {
	out := make([]ToneInfo, 0, len(builtinTones)+4)
	for _, t := range builtinTones {
		out = append(out, ToneInfo{ID: t.id, Name: t.name, Builtin: true, Describe: t.describe,
			Seconds: toneSeconds(builtinCache()[t.id])})
	}
	if l == nil {
		return out
	}
	l.mu.Lock()
	l.ensureLoadedLocked()
	custom := make([]ToneInfo, 0, len(l.custom))
	for id, ct := range l.custom {
		custom = append(custom, ToneInfo{ID: id, Name: ct.slug, Seconds: ct.sec})
	}
	l.mu.Unlock()
	sort.Slice(custom, func(i, j int) bool { return custom[i].Name < custom[j].Name })
	return append(out, custom...)
}

// AddWAV decodes an uploaded WAV file, normalises it to 16 kHz mono and stores it as a custom tone
// named after name. It returns the tone id.
func (l *ToneLibrary) AddWAV(name string, wav []byte) (string, error) {
	slug := slugify(name)
	if slug == "" {
		return "", errors.New("tone name must contain letters or digits")
	}
	if len(wav) > maxUploadBytes {
		return "", fmt.Errorf("upload larger than %d bytes", maxUploadBytes)
	}
	samples, err := decodeWAV(wav)
	if err != nil {
		return "", err
	}
	if len(samples) == 0 {
		return "", errors.New("the file contains no audio")
	}
	if len(samples) > ToneRate*maxToneSeconds {
		return "", fmt.Errorf("tone is longer than %d seconds", maxToneSeconds)
	}
	return l.storeCustom(slug, pcmBytes(samples))
}

func (l *ToneLibrary) storeCustom(slug string, pcm []byte) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLoadedLocked()
	id := toneCustomPrefix + slug
	path, err := l.customPath(id)
	if err != nil {
		return "", err
	}
	if _, exists := l.custom[id]; !exists && len(l.custom) >= maxCustomTones {
		return "", fmt.Errorf("at most %d custom tones", maxCustomTones)
	}
	if err = atomicWrite(path, pcm, 0o600); err != nil {
		return "", err
	}
	l.custom[id] = customTone{slug: slug, pcm: pcm, sec: toneSeconds(pcm)}
	return id, nil
}

// Delete removes a custom tone. Builtin tones cannot be removed.
func (l *ToneLibrary) Delete(id string) error {
	path, err := l.customPath(id)
	if err != nil {
		return err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureLoadedLocked()
	if err = os.Remove(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			delete(l.custom, id)
			return ErrNotFound
		}
		return err
	}
	delete(l.custom, id)
	return nil
}
