package main

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/domus-hub/domus/internal/plugins/wake"
	"github.com/stretchr/testify/require"
)

func wavBytes(samples []int16, rate int) []byte {
	data := make([]byte, len(samples)*2)
	for i, s := range samples {
		binary.LittleEndian.PutUint16(data[i*2:], uint16(s))
	}
	out := []byte("RIFF")
	out = binary.LittleEndian.AppendUint32(out, uint32(36+len(data)))
	out = append(out, []byte("WAVEfmt ")...)
	out = binary.LittleEndian.AppendUint32(out, 16)
	out = binary.LittleEndian.AppendUint16(out, 1) // PCM
	out = binary.LittleEndian.AppendUint16(out, 1) // mono
	out = binary.LittleEndian.AppendUint32(out, uint32(rate))
	out = binary.LittleEndian.AppendUint32(out, uint32(rate*2))
	out = binary.LittleEndian.AppendUint16(out, 2)
	out = binary.LittleEndian.AppendUint16(out, 16)
	out = append(out, []byte("data")...)
	out = binary.LittleEndian.AppendUint32(out, uint32(len(data)))
	return append(out, data...)
}

func TestEnrollFromWAVRecordings(t *testing.T) {
	dir := t.TempDir()
	var paths []string
	for take := 0; take < 3; take++ {
		samples := make([]int16, 1600)
		phase := 0.0
		for _, freq := range []float64{400, 800, 1200} {
			for i := 0; i < 3200; i++ {
				phase += 2 * math.Pi * freq / 16000
				samples = append(samples, int16(0.4*math.Sin(phase)*32767))
			}
		}
		samples = append(samples, make([]int16, 1600)...)
		path := filepath.Join(dir, "take.wav")
		if take > 0 {
			path = filepath.Join(dir, "take"+string(rune('0'+take))+".wav")
		}
		require.NoError(t, os.WriteFile(path, wavBytes(samples, 16000), 0o600))
		paths = append(paths, path)
	}
	var utterances [][]int16
	for _, path := range paths {
		samples, rate, err := readRecording(path, 16000)
		require.NoError(t, err)
		require.Equal(t, 16000, rate)
		utterances = append(utterances, samples)
	}
	model, err := wake.Enroll("ehi_domus", 16000, 0, utterances)
	require.NoError(t, err)
	require.Len(t, model.Templates, 3)

	// Stereo / non-PCM WAV is rejected, not mis-decoded.
	bad := wavBytes(make([]int16, 100), 16000)
	bad[22] = 2 // channels = 2
	_, _, err = parseWAV(bad)
	require.Error(t, err)
}
