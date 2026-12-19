package wake_test

import (
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/domus-hub/domus/internal/plugins/wake"
	"github.com/stretchr/testify/require"
)

const sr = 16000

// phrase synthesizes a deterministic "utterance": tone segments with a
// harmonic, amplitude envelope and seeded noise.
func phrase(freqs []float64, segmentMS int, amplitude, noise float64, seed int64) []int16 {
	rng := rand.New(rand.NewSource(seed))
	var out []int16
	phase := 0.0
	for _, freq := range freqs {
		n := sr * segmentMS / 1000
		for i := 0; i < n; i++ {
			phase += 2 * math.Pi * freq / sr
			env := math.Min(1, math.Min(float64(i), float64(n-i))/(0.02*sr))
			v := amplitude * env * (0.8*math.Sin(phase) + 0.2*math.Sin(2*phase))
			v += noise * (rng.Float64()*2 - 1)
			out = append(out, int16(math.Max(-1, math.Min(1, v))*32767))
		}
	}
	return out
}

func silence(ms int) []int16 { return make([]int16, sr*ms/1000) }

func join(parts ...[]int16) []int16 {
	var out []int16
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func enrolledModel(t *testing.T) *wake.TemplateModel {
	t.Helper()
	model, err := wake.Enroll("ehi_domus", sr, 0, [][]int16{
		join(silence(100), phrase([]float64{400, 800, 1200}, 200, 0.5, 0.005, 1), silence(100)),
		join(silence(80), phrase([]float64{410, 790, 1210}, 210, 0.45, 0.005, 2), silence(80)),
		join(silence(120), phrase([]float64{395, 810, 1190}, 190, 0.55, 0.005, 3), silence(120)),
	})
	require.NoError(t, err)
	return model
}

// stream pushes audio in 100ms frames like the satellite and reports
// whether/when detection fired and the best score seen.
func stream(t *testing.T, d *wake.Detector, audio []int16) (bool, float64) {
	t.Helper()
	frame := sr / 10
	detected := false
	best := 0.0
	for start := 0; start < len(audio); start += frame {
		end := min(len(audio), start+frame)
		result, err := d.PushSamples(audio[start:end])
		require.NoError(t, err)
		if result.Score > best {
			best = result.Score
		}
		if result.Detected {
			detected = true
		}
	}
	return detected, best
}

func TestLocalWakePositiveAndNegative(t *testing.T) {
	model := enrolledModel(t)

	positives := map[string][]int16{
		"same phrase":    join(silence(500), phrase([]float64{400, 800, 1200}, 200, 0.5, 0.01, 10), silence(300)),
		"quieter slower": join(silence(400), phrase([]float64{405, 795, 1205}, 240, 0.25, 0.01, 11), silence(300)),
		"faster noisier": join(silence(400), phrase([]float64{398, 805, 1195}, 165, 0.6, 0.03, 12), silence(300)),
	}
	probe := *model
	probe.ThresholdValue = 0.99
	for name, audio := range positives {
		detector, err := wake.NewDetector(&probe, sr)
		require.NoError(t, err)
		_, peak := stream(t, detector, audio)
		t.Logf("positive %-16s peak=%.3f", name, peak)
		detector, err = wake.NewDetector(model, sr)
		require.NoError(t, err)
		detected, score := stream(t, detector, audio)
		t.Logf("positive %-16s detected=%v best=%.3f threshold=%.2f", name, detected, score, model.Threshold())
		require.True(t, detected, name)
	}

	negatives := map[string][]int16{
		"reversed phrase":  join(silence(400), phrase([]float64{1200, 800, 400}, 200, 0.5, 0.01, 20), silence(300)),
		"different phrase": join(silence(400), phrase([]float64{1500, 300, 900}, 200, 0.5, 0.01, 21), silence(300)),
		"single tone":      join(silence(400), phrase([]float64{800, 800, 800}, 200, 0.5, 0.01, 22), silence(300)),
		"silence":          silence(2000),
		"noise only":       phrase([]float64{0, 0, 0}, 400, 0, 0.2, 23),
		"partial phrase":   join(silence(400), phrase([]float64{400, 800}, 200, 0.5, 0.01, 24), silence(600)),
	}
	for name, audio := range negatives {
		detector, err := wake.NewDetector(&probe, sr)
		require.NoError(t, err)
		_, peak := stream(t, detector, audio)
		t.Logf("negative %-16s peak=%.3f", name, peak)
		detector, err = wake.NewDetector(model, sr)
		require.NoError(t, err)
		detected, score := stream(t, detector, audio)
		t.Logf("negative %-16s detected=%v best=%.3f threshold=%.2f", name, detected, score, model.Threshold())
		require.False(t, detected, name)
	}
}

func TestPrivacyMuteDiscardsAudio(t *testing.T) {
	model := enrolledModel(t)
	detector, err := wake.NewDetector(model, sr)
	require.NoError(t, err)
	detector.SetMuted(true)
	audio := join(silence(200), phrase([]float64{400, 800, 1200}, 200, 0.5, 0.01, 30), silence(200))
	detected, score := stream(t, detector, audio)
	require.False(t, detected)
	require.Zero(t, score)
	// Unmuting must not resurrect muted audio: only silence follows.
	detector.SetMuted(false)
	detected, _ = stream(t, detector, silence(1000))
	require.False(t, detected)
	// And a fresh phrase after unmute still works.
	detected, _ = stream(t, detector, audio)
	require.True(t, detected)
}

func TestAbsentOrInvalidModelFailsClosed(t *testing.T) {
	_, err := wake.NewDetector(nil, sr)
	require.ErrorIs(t, err, wake.ErrNoModel)

	_, err = wake.LoadModelFile(filepath.Join(t.TempDir(), "missing.json"))
	require.ErrorIs(t, err, wake.ErrNoModel)
	_, err = wake.LoadModelFile("")
	require.ErrorIs(t, err, wake.ErrNoModel)

	bad := filepath.Join(t.TempDir(), "bad.json")
	require.NoError(t, os.WriteFile(bad, []byte(`{"version":1,"name":"x"}`), 0o600))
	_, err = wake.LoadModelFile(bad)
	require.ErrorIs(t, err, wake.ErrInvalidModel)

	// Silence cannot be enrolled as a phrase.
	_, err = wake.Enroll("x", sr, 0, [][]int16{silence(1000)})
	require.ErrorIs(t, err, wake.ErrInvalidModel)

	// Sample-rate mismatch is an error, not a silent resample guess.
	model := enrolledModel(t)
	_, err = wake.NewDetector(model, 8000)
	require.Error(t, err)
}

func TestModelSaveLoadRoundTrip(t *testing.T) {
	model := enrolledModel(t)
	path := filepath.Join(t.TempDir(), "ehi_domus.json")
	require.NoError(t, wake.SaveModelFile(path, model))
	info, err := os.Stat(path)
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o600), info.Mode().Perm())

	loaded, err := wake.LoadModelFile(path)
	require.NoError(t, err)
	require.Equal(t, "ehi_domus", loaded.Name())
	detector, err := wake.NewDetector(loaded, sr)
	require.NoError(t, err)
	detected, _ := stream(t, detector,
		join(silence(300), phrase([]float64{400, 800, 1200}, 200, 0.5, 0.01, 40), silence(300)))
	require.True(t, detected)
}
