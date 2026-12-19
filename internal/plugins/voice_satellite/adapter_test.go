package voice_satellite

import (
	"bytes"
	"context"
	"encoding/binary"
	"math"
	"os"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/plugins/wake"
	"github.com/stretchr/testify/require"
)

func TestNewAdapterValidatesSecuritySensitiveConfiguration(t *testing.T) {
	base := Config{
		SatelliteID: "sat_kitchen",
		ServerURL:   "https://domus.example.ts.net:8080",
		BearerToken: "session-secret",
		WakeAddress: "127.0.0.1:10400", WakeWords: []string{"hey_jarvis"}, AllowWakeEgress: true, AllowCommandEgress: true,
	}
	adapter, err := NewAdapter(base, nil)
	require.NoError(t, err)
	require.Equal(t, "sat_kitchen", adapter.ID())
	require.Equal(t, "voice_satellite", adapter.Type())
	require.NotContains(t, adapter.endpoint, "session-secret")

	base.ServerURL = "javascript:alert(1)"
	_, err = NewAdapter(base, nil)
	require.Error(t, err)
	base.ServerURL = "https://domus.example.ts.net:8080"
	base.BearerToken = ""
	_, err = NewAdapter(base, nil)
	require.Error(t, err)
	base.BearerToken = "token\r\nX-Evil: yes"
	_, err = NewAdapter(base, nil)
	require.Error(t, err)
}

func TestCaptureCommandStopsAfterSpeechAndTrailingSilence(t *testing.T) {
	adapter, err := NewAdapter(Config{
		SatelliteID: "sat_test", ServerURL: "http://127.0.0.1:8080",
		BearerToken: "test-token", WakeAddress: "127.0.0.1:10400", WakeWords: []string{"hey_jarvis"}, AllowWakeEgress: true, AllowCommandEgress: true,
		FrameDuration: 100 * time.Millisecond, SilenceDuration: 300 * time.Millisecond,
		MaxCommandDuration: 2 * time.Second, SpeechThreshold: 0.01,
	}, nil)
	require.NoError(t, err)

	const frameSize = 3200
	audio := make([]byte, frameSize*8)
	for frame := 0; frame < 2; frame++ {
		for offset := frame * frameSize; offset < (frame+1)*frameSize; offset += 2 {
			binary.LittleEndian.PutUint16(audio[offset:offset+2], uint16(int16(12000)))
		}
	}
	pcm, speech, err := adapter.captureCommand(context.Background(), bytes.NewReader(audio), frameSize)
	require.NoError(t, err)
	require.True(t, speech)
	require.NotEmpty(t, pcm)
	require.LessOrEqual(t, len(pcm), frameSize*5) // 2 speech frames + 3 silence frames
}

func TestCaptureCommandReturnsEmptyForSilence(t *testing.T) {
	adapter, err := NewAdapter(Config{
		SatelliteID: "sat_test", ServerURL: "http://127.0.0.1:8080",
		BearerToken: "test-token", WakeAddress: "127.0.0.1:10400", WakeWords: []string{"hey_jarvis"}, AllowWakeEgress: true, AllowCommandEgress: true,
		FrameDuration: 100 * time.Millisecond, MaxCommandDuration: 2 * time.Second,
	}, nil)
	require.NoError(t, err)
	pcm, speech, err := adapter.captureCommand(context.Background(), bytes.NewReader(make([]byte, 3200*40)), 3200)
	require.NoError(t, err)
	require.False(t, speech)
	require.Nil(t, pcm)
}

func TestNewAdapterRequiresExplicitWakeWordModel(t *testing.T) {
	_, err := NewAdapter(Config{
		SatelliteID: "sat_test", ServerURL: "http://127.0.0.1:8080",
		BearerToken: "test-token", WakeAddress: "127.0.0.1:10400", AllowWakeEgress: true,
	}, nil)
	require.ErrorContains(t, err, "no wake-word model")
}

func TestPrivacyMuteFlagAndFile(t *testing.T) {
	muteFile := t.TempDir() + "/muted"
	adapter, err := NewAdapter(Config{
		SatelliteID: "sat_test", ServerURL: "http://127.0.0.1:8080",
		BearerToken: "test-token", WakeAddress: "127.0.0.1:10400",
		WakeWords: []string{"hey_jarvis"}, AllowWakeEgress: true, PrivacyMuteFile: muteFile,
	}, nil)
	require.NoError(t, err)
	require.False(t, adapter.PrivacyMuted())
	adapter.SetPrivacyMuted(true)
	require.True(t, adapter.PrivacyMuted())
	adapter.SetPrivacyMuted(false)
	require.False(t, adapter.PrivacyMuted())
	require.NoError(t, writeFileForTest(muteFile))
	require.True(t, adapter.PrivacyMuted())
}

func writeFileForTest(path string) error { return os.WriteFile(path, []byte("1"), 0o600) }

func TestWyomingWakeRequiresEgressConsent(t *testing.T) {
	_, err := NewAdapter(Config{
		SatelliteID: "sat_test", ServerURL: "http://127.0.0.1:8080",
		BearerToken: "test-token", WakeAddress: "127.0.0.1:10400",
		WakeWords: []string{"hey_jarvis"}, // AllowWakeEgress deliberately false
	}, nil)
	require.ErrorContains(t, err, "allow_wake_egress")
}

func TestCommandEgressRequiresConsent(t *testing.T) {
	adapter, err := NewAdapter(Config{
		SatelliteID: "sat_test", ServerURL: "http://127.0.0.1:8080",
		BearerToken: "test-token", WakeAddress: "127.0.0.1:10400",
		WakeWords: []string{"hey_jarvis"}, AllowWakeEgress: true,
		// AllowCommandEgress deliberately false
	}, nil)
	require.NoError(t, err)
	err = adapter.processCommand(context.Background(), make([]byte, 3200))
	require.ErrorContains(t, err, "allow_command_egress")
}

func synthPhrase(freqs []float64, segmentMS int, amplitude float64) []int16 {
	var out []int16
	phase := 0.0
	for _, freq := range freqs {
		n := 16000 * segmentMS / 1000
		for i := 0; i < n; i++ {
			phase += 2 * 3.141592653589793 * freq / 16000
			env := min(1, min(float64(i), float64(n-i))/(0.02*16000))
			v := amplitude * env * (0.8*math.Sin(phase) + 0.2*math.Sin(2*phase))
			out = append(out, int16(v*32767))
		}
	}
	return out
}

func TestLocalWakeModeDetectsWithoutEgress(t *testing.T) {
	utterance := func() []int16 {
		out := make([]int16, 1600)
		out = append(out, synthPhrase([]float64{400, 800, 1200}, 200, 0.5)...)
		return append(out, make([]int16, 1600)...)
	}
	model, err := wake.Enroll("ehi_domus", 16000, 0, [][]int16{utterance(), utterance(), utterance()})
	require.NoError(t, err)
	modelPath := t.TempDir() + "/ehi_domus.json"
	require.NoError(t, wake.SaveModelFile(modelPath, model))

	// Missing model fails closed at construction.
	_, err = NewAdapter(Config{
		SatelliteID: "sat_test", ServerURL: "http://127.0.0.1:8080", BearerToken: "test-token",
		WakeMode: WakeModeLocal, LocalWakeModelPath: t.TempDir() + "/missing.json",
	}, nil)
	require.ErrorIs(t, err, wake.ErrNoModel)

	// Local mode refuses a Wyoming address (ambiguous egress).
	_, err = NewAdapter(Config{
		SatelliteID: "sat_test", ServerURL: "http://127.0.0.1:8080", BearerToken: "test-token",
		WakeMode: WakeModeLocal, LocalWakeModelPath: modelPath, WakeAddress: "127.0.0.1:10400",
	}, nil)
	require.ErrorContains(t, err, "wake_address must be empty")

	adapter, err := NewAdapter(Config{
		SatelliteID: "sat_test", ServerURL: "http://127.0.0.1:8080", BearerToken: "test-token",
		WakeMode: WakeModeLocal, LocalWakeModelPath: modelPath,
	}, nil)
	require.NoError(t, err)

	frames := make(chan []byte, 64)
	frameErr := make(chan error, 1)
	push := func(samples []int16) {
		for start := 0; start < len(samples); start += 1600 { // 100ms frames
			end := min(len(samples), start+1600)
			frame := make([]byte, 3200)
			for i, s := range samples[start:end] {
				binary.LittleEndian.PutUint16(frame[i*2:], uint16(s))
			}
			frames <- frame
		}
	}
	// Muted: phrase must not detect; waitWake keeps consuming, so run
	// it in a goroutine and verify no result while muted.
	adapter.SetPrivacyMuted(true)
	var preRoll [][]byte
	done := make(chan string, 1)
	go func() {
		name, err := adapter.waitWake(context.Background(), frames, frameErr, &preRoll, 5)
		if err != nil {
			done <- "err:" + err.Error()
			return
		}
		done <- name
	}()
	push(append(make([]int16, 4800), synthPhrase([]float64{400, 800, 1200}, 200, 0.5)...))
	select {
	case name := <-done:
		t.Fatalf("detected while privacy-muted: %s", name)
	case <-time.After(300 * time.Millisecond):
	}
	adapter.SetPrivacyMuted(false)
	push(append(make([]int16, 4800), synthPhrase([]float64{400, 800, 1200}, 200, 0.5)...))
	select {
	case name := <-done:
		require.Equal(t, "ehi_domus", name)
	case <-time.After(3 * time.Second):
		t.Fatal("local wake did not detect phrase after unmute")
	}
}
