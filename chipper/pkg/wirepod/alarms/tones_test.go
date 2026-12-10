package alarms

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"
)

func peakAndRMS(pcm []byte) (peak int, rms float64) {
	n := len(pcm) / 2
	sum := 0.0
	for i := range n {
		v := int(int16(binary.LittleEndian.Uint16(pcm[2*i:])))
		if v < 0 {
			v = -v
		}
		peak = max(peak, v)
		sum += float64(v) * float64(v)
	}
	return peak, math.Sqrt(sum / float64(n))
}

func TestBuiltinTonesAreAudibleBoundedAndCleanlyEnded(t *testing.T) {
	lib, _ := NewToneLibrary(t.TempDir())
	for _, info := range lib.List() {
		if !info.Builtin {
			t.Fatalf("unexpected custom tone %v", info)
		}
		pcm, err := lib.PCM(info.ID)
		if err != nil {
			t.Fatal(err)
		}
		if info.ID == "none" {
			if len(pcm) != 0 {
				t.Fatal("the none tone must be empty")
			}
			continue
		}
		peak, rms := peakAndRMS(pcm)
		if peak < 10000 || peak > 32767 {
			t.Errorf("%s: peak %d is inaudible or clipping", info.ID, peak)
		}
		if rms < 1500 {
			t.Errorf("%s: rms %.0f too quiet", info.ID, rms)
		}
		if info.Seconds < 1 || info.Seconds > 8 {
			t.Errorf("%s: %.2f s is outside the 1-8 s ring-cycle budget", info.ID, info.Seconds)
		}
		tail := pcm[len(pcm)-64:]
		if p, _ := peakAndRMS(tail); p > 800 {
			t.Errorf("%s: ends at amplitude %d, which clicks", info.ID, p)
		}
	}
}

func TestUnknownAndHostileToneIDs(t *testing.T) {
	lib, _ := NewToneLibrary(t.TempDir())
	for _, id := range []string{"nope", "custom:missing", "custom:../x", "../etc/passwd", "custom:"} {
		if _, err := lib.PCM(id); err == nil {
			t.Errorf("%q resolved", id)
		}
	}
}

func buildWAV(format uint16, ch, rate, bits int, data []byte) []byte {
	var b bytes.Buffer
	w := func(v any) { _ = binary.Write(&b, binary.LittleEndian, v) }
	b.WriteString("RIFF")
	w(uint32(36 + len(data)))
	b.WriteString("WAVEfmt ")
	w(uint32(16))
	w(format)
	w(uint16(ch))
	w(uint32(rate))
	w(uint32(rate * ch * bits / 8))
	w(uint16(ch * bits / 8))
	w(uint16(bits))
	b.WriteString("data")
	w(uint32(len(data)))
	b.Write(data)
	return b.Bytes()
}

func sineS16(rate int, freq float64, seconds float64, ch int) []byte {
	n := int(float64(rate) * seconds)
	var b bytes.Buffer
	for i := range n {
		v := int16(0.5 * math.Sin(2*math.Pi*freq*float64(i)/float64(rate)) * 32767)
		for range ch {
			_ = binary.Write(&b, binary.LittleEndian, v)
		}
	}
	return b.Bytes()
}

func TestDecodeWAVResamplesAndDownmixes(t *testing.T) {
	cases := []struct {
		name string
		wav  []byte
		sec  float64
	}{
		{"16k mono", buildWAV(1, 1, 16000, 16, sineS16(16000, 440, 1, 1)), 1},
		{"44.1k stereo", buildWAV(1, 2, 44100, 16, sineS16(44100, 440, 1, 2)), 1},
		{"8k mono", buildWAV(1, 1, 8000, 16, sineS16(8000, 440, 0.5, 1)), 0.5},
		{"48k mono", buildWAV(1, 1, 48000, 16, sineS16(48000, 440, 2, 1)), 2},
	}
	for _, c := range cases {
		s, err := decodeWAV(c.wav)
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if got := float64(len(s)) / ToneRate; math.Abs(got-c.sec) > 0.01 {
			t.Errorf("%s: %.3f s, want %.3f", c.name, got, c.sec)
		}
		peak, _ := peakAndRMS(pcmBytes(s))
		if peak < 12000 || peak > 17500 { // a 0.5 amplitude sine peaks near 16383
			t.Errorf("%s: peak %d, want about 16383", c.name, peak)
		}
	}
}

func TestDecodeWAVDetectsFrequencyAfterResample(t *testing.T) {
	s, err := decodeWAV(buildWAV(1, 1, 44100, 16, sineS16(44100, 1000, 1, 1)))
	if err != nil {
		t.Fatal(err)
	}
	crossings := 0
	for i := 1; i < len(s); i++ {
		if (s[i-1] < 0) != (s[i] < 0) {
			crossings++
		}
	}
	if hz := float64(crossings) / 2; math.Abs(hz-1000) > 15 {
		t.Fatalf("zero-crossing frequency %.0f Hz, want 1000", hz)
	}
}

func TestDecodeWAVRejectsGarbage(t *testing.T) {
	good := buildWAV(1, 1, 16000, 16, sineS16(16000, 440, 0.1, 1))
	bad := map[string][]byte{
		"empty":       nil,
		"not riff":    []byte("hello world, this is not a wav file at all"),
		"no data":     good[:36],
		"adpcm":       buildWAV(2, 1, 16000, 4, []byte{1, 2, 3, 4}),
		"zero rate":   buildWAV(1, 1, 0, 16, []byte{1, 2}),
		"too many ch": buildWAV(1, 9, 16000, 16, sineS16(16000, 440, 0.1, 9)),
		"short fmt":   append(append([]byte("RIFF\x10\x00\x00\x00WAVEfmt \x04\x00\x00\x00"), 1, 0, 1, 0), []byte("data\x00\x00\x00\x00")...),
	}
	for name, b := range bad {
		if _, err := decodeWAV(b); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestAddWAVLibraryLifecycle(t *testing.T) {
	lib, _ := NewToneLibrary(t.TempDir())
	wav := buildWAV(1, 1, 22050, 16, sineS16(22050, 660, 1.5, 1))
	id, err := lib.AddWAV("My Rooster!", wav)
	if err != nil || id != "custom:my-rooster" {
		t.Fatalf("id %q err %v", id, err)
	}
	if !lib.Exists(id) {
		t.Fatal("tone missing after upload")
	}
	found := false
	for _, ti := range lib.List() {
		if ti.ID == id && !ti.Builtin && math.Abs(ti.Seconds-1.5) < 0.01 {
			found = true
		}
	}
	if !found {
		t.Fatalf("library list: %+v", lib.List())
	}
	if _, err = lib.AddWAV("!!!", wav); err == nil {
		t.Fatal("a name with no letters must be rejected")
	}
	long := buildWAV(1, 1, 16000, 16, sineS16(16000, 440, maxToneSeconds+2, 1))
	if _, err = lib.AddWAV("long", long); err == nil {
		t.Fatal("a tone over the length limit must be rejected")
	}
	if err = lib.Delete(id); err != nil || lib.Exists(id) {
		t.Fatalf("delete: %v", err)
	}
	if err = lib.Delete("classic"); err == nil {
		t.Fatal("builtin tones must not be deletable")
	}
	if err = lib.Delete(id); err != ErrNotFound {
		t.Fatalf("second delete: %v", err)
	}
}

func TestEncodeWAVHeader(t *testing.T) {
	pcm := []byte{1, 0, 2, 0}
	w := EncodeWAV(pcm)
	if len(w) != 48 || string(w[0:4]) != "RIFF" || string(w[8:12]) != "WAVE" || binary.LittleEndian.Uint32(w[40:]) != 4 {
		t.Fatalf("bad header % x", w[:44])
	}
	if s, err := decodeWAV(w); err != nil || len(s) != 2 {
		t.Fatalf("round trip: %v %v", s, err)
	}
}
