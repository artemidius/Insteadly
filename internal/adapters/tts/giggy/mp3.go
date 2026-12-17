package giggy

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"

	"github.com/hajimehoshi/go-mp3"
)

// decodeMP3 decodes a complete MP3 and feeds its left channel through emit as normalized
// samples. go-mp3 always emits stereo 16-bit little-endian (4 bytes per sample, L==R for
// mono sources), so only the left two bytes of each sample are used.
func decodeMP3(data []byte, emit func([]float64)) error {
	dec, err := mp3.NewDecoder(bytes.NewReader(data))
	if err != nil {
		return &ProtocolError{Code: "malformed audio"}
	}
	if dec.SampleRate() != ttsInputRate {
		return &ProtocolError{Code: "unexpected sample rate"}
	}
	buf := make([]byte, audioReadChunk)
	for {
		n, rerr := dec.Read(buf)
		if n > 0 {
			if n%4 != 0 {
				return &ProtocolError{Code: "malformed audio"}
			}
			samples := make([]float64, 0, n/4)
			for i := 0; i < n; i += 4 {
				left := int16(binary.LittleEndian.Uint16(buf[i : i+2]))
				samples = append(samples, float64(left)/32768.0)
			}
			emit(samples)
		}
		switch {
		case errors.Is(rerr, io.EOF):
			return nil
		case rerr != nil:
			return &ProtocolError{Code: "malformed audio"}
		}
	}
}
