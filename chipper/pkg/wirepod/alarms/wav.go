package alarms

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

const (
	wavFormatPCM   = 1
	wavFormatFloat = 3
	wavFormatExt   = 0xFFFE
	minWAVRate     = 4000
	maxWAVRate     = 96000
	maxWAVChannels = 8
	maxWAVChunks   = 64
)

type wavFormat struct {
	format   uint16
	channels int
	rate     int
	bits     int
}

// decodeWAV reads a RIFF/WAVE file (PCM 8/16/24/32-bit or 32-bit float, any channel count) and
// returns it as 16 kHz mono signed 16-bit samples.
func decodeWAV(b []byte) ([]int16, error) {
	if len(b) < 12 || string(b[0:4]) != "RIFF" || string(b[8:12]) != "WAVE" {
		return nil, errors.New("not a RIFF/WAVE file")
	}
	var (
		f    wavFormat
		data []byte
		have bool
	)
	pos := 12
	for chunks := 0; pos+8 <= len(b) && chunks < maxWAVChunks; chunks++ {
		id := string(b[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(b[pos+4 : pos+8]))
		body := pos + 8
		end := body + size
		if size < 0 || end > len(b) {
			end = len(b) // a truncated final chunk: take what is there
		}
		switch id {
		case "fmt ":
			var err error
			if f, err = parseFmt(b[body:end]); err != nil {
				return nil, err
			}
			have = true
		case "data":
			data = b[body:end]
		}
		pos = end + (end & 1) // chunks are word aligned
	}
	if !have || data == nil {
		return nil, errors.New("WAV file has no fmt or data chunk")
	}
	mono, err := toMono(data, f)
	if err != nil {
		return nil, err
	}
	return resampleLinear(mono, f.rate, ToneRate), nil
}

func parseFmt(c []byte) (wavFormat, error) {
	if len(c) < 16 {
		return wavFormat{}, errors.New("WAV fmt chunk too short")
	}
	f := wavFormat{
		format:   binary.LittleEndian.Uint16(c[0:2]),
		channels: int(binary.LittleEndian.Uint16(c[2:4])),
		rate:     int(binary.LittleEndian.Uint32(c[4:8])),
		bits:     int(binary.LittleEndian.Uint16(c[14:16])),
	}
	if f.format == wavFormatExt && len(c) >= 26 {
		f.format = binary.LittleEndian.Uint16(c[24:26]) // sub-format GUID starts with the real tag
	}
	switch {
	case f.channels < 1 || f.channels > maxWAVChannels:
		return f, fmt.Errorf("unsupported channel count %d", f.channels)
	case f.rate < minWAVRate || f.rate > maxWAVRate:
		return f, fmt.Errorf("unsupported sample rate %d", f.rate)
	case f.format == wavFormatPCM && (f.bits == 8 || f.bits == 16 || f.bits == 24 || f.bits == 32):
	case f.format == wavFormatFloat && f.bits == 32:
	default:
		return f, fmt.Errorf("unsupported WAV encoding (format %d, %d bit)", f.format, f.bits)
	}
	return f, nil
}

// sampleAt decodes one sample of the given width as a float in [-1, 1].
func sampleAt(p []byte, f wavFormat) float64 {
	switch {
	case f.format == wavFormatFloat:
		return float64(math.Float32frombits(binary.LittleEndian.Uint32(p)))
	case f.bits == 8:
		return (float64(p[0]) - 128) / 128
	case f.bits == 16:
		return float64(int16(binary.LittleEndian.Uint16(p))) / 32768
	case f.bits == 24:
		v := int32(p[0]) | int32(p[1])<<8 | int32(p[2])<<16
		if v&0x800000 != 0 {
			v |= ^0xFFFFFF
		}
		return float64(v) / 8388608
	default:
		return float64(int32(binary.LittleEndian.Uint32(p))) / 2147483648
	}
}

func toMono(data []byte, f wavFormat) ([]float64, error) {
	width := f.bits / 8
	frame := width * f.channels
	frames := len(data) / frame
	if frames == 0 {
		return nil, nil
	}
	out := make([]float64, frames)
	for i := range out {
		sum := 0.0
		for c := range f.channels {
			off := i*frame + c*width
			sum += sampleAt(data[off:off+width], f)
		}
		out[i] = sum / float64(f.channels)
	}
	return out, nil
}

// resampleLinear converts mono floats from rate `from` to `to` Hz and quantises to int16. When
// downsampling, each output sample averages the input span it covers to limit aliasing.
func resampleLinear(in []float64, from, to int) []int16 {
	if len(in) == 0 {
		return nil
	}
	n := int(int64(len(in)) * int64(to) / int64(from))
	out := make([]int16, n)
	ratio := float64(from) / float64(to)
	for i := range out {
		var v float64
		if ratio > 1 {
			lo := int(float64(i) * ratio)
			hi := int(float64(i+1) * ratio)
			if hi > len(in) {
				hi = len(in)
			}
			if hi <= lo {
				hi = lo + 1
			}
			sum := 0.0
			for j := lo; j < hi && j < len(in); j++ {
				sum += in[j]
			}
			v = sum / float64(hi-lo)
		} else {
			pos := float64(i) * ratio
			lo := int(pos)
			frac := pos - float64(lo)
			next := lo + 1
			if next >= len(in) {
				next = len(in) - 1
			}
			v = in[lo]*(1-frac) + in[next]*frac
		}
		out[i] = int16(math.Max(-1, math.Min(1, v)) * math.MaxInt16)
	}
	return out
}

// EncodeWAV wraps 16 kHz mono signed 16-bit PCM in a WAV container (for browser preview).
func EncodeWAV(pcm []byte) []byte {
	hdr := make([]byte, 44)
	copy(hdr[0:], "RIFF")
	binary.LittleEndian.PutUint32(hdr[4:], uint32(36+len(pcm)))
	copy(hdr[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(hdr[16:], 16)
	binary.LittleEndian.PutUint16(hdr[20:], wavFormatPCM)
	binary.LittleEndian.PutUint16(hdr[22:], 1)
	binary.LittleEndian.PutUint32(hdr[24:], ToneRate)
	binary.LittleEndian.PutUint32(hdr[28:], ToneRate*2)
	binary.LittleEndian.PutUint16(hdr[32:], 2)
	binary.LittleEndian.PutUint16(hdr[34:], 16)
	copy(hdr[36:], "data")
	binary.LittleEndian.PutUint32(hdr[40:], uint32(len(pcm)))
	return append(hdr, pcm...)
}
