// Package wake is a local, on-device wake-word detector.
//
// No audio leaves the process: detection is a template scorer over
// mel-band log-energy features with DTW alignment, enrolled from the
// operator's own recordings of the phrase (see Enroll /
// cmd/domus-wake-enroll). There is no bundled model and no network
// code in this package; without a configured model the detector fails
// closed (ErrNoModel) instead of pretending to listen.
//
// This is deliberately not a neural model: accuracy is that of a
// speaker-dependent template matcher (good for a fixed phrase in a
// quiet room, weaker than openWakeWord in noise / across speakers).
// Scorer is the seam where an ONNX scorer could be dropped in later;
// no ONNX runtime is bundled (pure-Go options do not exist today and
// cgo would break the static appliance build).
package wake

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"sync"
)

var (
	ErrNoModel      = errors.New("wake: no local wake model configured; detection is disabled (fail-closed)")
	ErrInvalidModel = errors.New("wake: invalid wake model")
)

// Scorer scores a recent feature window against a wake phrase.
// Score is in [0,1]; Detected when Score >= Threshold.
type Scorer interface {
	Name() string
	Threshold() float64
	SampleRate() int
	// Score evaluates the suffix of features (oldest first, 10ms hop).
	Score(features [][]float64) (float64, error)
}

// Result of pushing audio into a Detector.
type Result struct {
	Detected bool
	Score    float64
	Name     string
	Muted    bool
}

const (
	frameMS     = 20
	hopMS       = 10
	maxWindowMS = 4000 // feature ring cap
	cooldownMS  = 1000
	// minRMS gates silence/room tone: below this the score is 0
	// regardless of spectral shape.
	minRMS = 0.008
)

// Detector streams PCM into a Scorer. Safe for concurrent Push/SetMuted.
type Detector struct {
	mu         sync.Mutex
	scorer     Scorer
	sampleRate int
	frameLen   int
	hopLen     int
	muted      bool

	samples  []float64 // pending samples not yet framed
	features [][]float64
	rmsRing  []float64
	cooldown int // feature frames remaining
	hops     int // score every 2nd hop (20ms): halves DTW cost, negligible latency
}

// NewDetector fails closed without a scorer or on sample-rate mismatch.
func NewDetector(scorer Scorer, sampleRate int) (*Detector, error) {
	if scorer == nil {
		return nil, ErrNoModel
	}
	if sampleRate < 8000 || sampleRate > 48000 {
		return nil, fmt.Errorf("wake: sample rate %d outside 8000..48000", sampleRate)
	}
	if scorer.SampleRate() != sampleRate {
		return nil, fmt.Errorf("wake: model %q enrolled at %d Hz, stream is %d Hz",
			scorer.Name(), scorer.SampleRate(), sampleRate)
	}
	if t := scorer.Threshold(); t <= 0 || t >= 1 {
		return nil, fmt.Errorf("%w: threshold %v outside (0,1)", ErrInvalidModel, t)
	}
	return &Detector{
		scorer: scorer, sampleRate: sampleRate,
		frameLen: sampleRate * frameMS / 1000,
		hopLen:   sampleRate * hopMS / 1000,
	}, nil
}

func (d *Detector) Name() string { return d.scorer.Name() }

// SetMuted is the privacy mute: while muted, pushed audio is discarded
// and all buffered features/samples are cleared, so nothing captured
// while muted can contribute to a later detection.
func (d *Detector) SetMuted(muted bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.muted = muted
	if muted {
		d.resetLocked()
	}
}

func (d *Detector) Muted() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.muted
}

// Reset clears buffered audio/features (e.g. after a command capture so
// playback cannot self-trigger).
func (d *Detector) Reset() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.resetLocked()
}

func (d *Detector) resetLocked() {
	d.samples = nil
	d.features = nil
	d.rmsRing = nil
	d.cooldown = 0
}

// PushPCM16 feeds signed 16-bit little-endian mono PCM.
func (d *Detector) PushPCM16(pcm []byte) (Result, error) {
	if len(pcm)%2 != 0 {
		return Result{}, errors.New("wake: PCM16 frame has odd length")
	}
	samples := make([]int16, len(pcm)/2)
	for i := range samples {
		samples[i] = int16(binary.LittleEndian.Uint16(pcm[i*2:]))
	}
	return d.PushSamples(samples)
}

// PushSamples feeds mono samples and scores every completed hop.
// A scorer error is returned and never reported as a detection.
func (d *Detector) PushSamples(samples []int16) (Result, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.muted {
		d.resetLocked()
		return Result{Muted: true, Name: d.scorer.Name()}, nil
	}
	for _, s := range samples {
		d.samples = append(d.samples, float64(s)/32768.0)
	}
	var best Result
	best.Name = d.scorer.Name()
	for len(d.samples) >= d.frameLen {
		frame := d.samples[:d.frameLen]
		feat, rms := extractFeature(frame, d.sampleRate)
		d.features = append(d.features, feat)
		d.rmsRing = append(d.rmsRing, rms)
		if max := maxWindowMS / hopMS; len(d.features) > max {
			d.features = d.features[len(d.features)-max:]
			d.rmsRing = d.rmsRing[len(d.rmsRing)-max:]
		}
		d.samples = d.samples[d.hopLen:]

		if d.cooldown > 0 {
			d.cooldown--
			continue
		}
		if meanRMS(d.rmsRing) < minRMS {
			continue
		}
		d.hops++
		if d.hops%2 != 0 {
			continue
		}
		score, err := d.scorer.Score(d.features)
		if err != nil {
			return Result{Name: d.scorer.Name()}, fmt.Errorf("wake: scorer %q: %w", d.scorer.Name(), err)
		}
		if score > best.Score {
			best.Score = score
		}
		if score >= d.scorer.Threshold() {
			best.Detected = true
			best.Score = score
			// Clear so the same phrase tail cannot retrigger, then
			// suppress detections for the cooldown period.
			cooldown := cooldownMS / hopMS
			d.resetLocked()
			d.cooldown = cooldown
			return best, nil
		}
	}
	// Bound pending samples if a caller pushes huge chunks at once.
	if len(d.samples) > d.sampleRate*2 {
		d.samples = d.samples[len(d.samples)-d.frameLen:]
	}
	return best, nil
}

func meanRMS(ring []float64) float64 {
	if len(ring) == 0 {
		return 0
	}
	// Recent 300ms: the phrase tail must still be audible.
	n := len(ring)
	if n > 30 {
		n = 30
	}
	sum := 0.0
	for _, v := range ring[len(ring)-n:] {
		sum += v * v
	}
	return math.Sqrt(sum / float64(n))
}
