package wake

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"strings"
)

// ModelVersion is the on-disk template model format version.
const ModelVersion = 1

// DefaultThreshold for enrolled template models. Calibrated on the
// synthetic phrases in wake_test.go: same-phrase repeats peak at
// 0.75-0.85, reversed/different/partial/single-tone/noise at <=0.71.
// Real rooms/speakers differ: the threshold is per-model configurable
// and enrollment should be validated in situ.
const DefaultThreshold = 0.73

const maxModelBytes = 4 << 20

// TemplateModel is a speaker-dependent wake model: one or more enrolled
// feature templates of the phrase. It is the JSON file written by
// Enroll/SaveModelFile and loaded by LoadModelFile.
type TemplateModel struct {
	Version        int           `json:"version"`
	PhraseName     string        `json:"name"`
	Rate           int           `json:"sample_rate"`
	ThresholdValue float64       `json:"threshold"`
	Bands          int           `json:"bands"`
	Templates      [][][]float64 `json:"templates"` // [template][frame][band]

	augmented [][][]float64 // cached delta-augmented templates
}

func (m *TemplateModel) Name() string       { return m.PhraseName }
func (m *TemplateModel) Threshold() float64 { return m.ThresholdValue }
func (m *TemplateModel) SampleRate() int    { return m.Rate }

// Validate checks structural sanity; a model that fails is unusable
// (fail-closed) rather than partially trusted.
func (m *TemplateModel) Validate() error {
	if m == nil {
		return ErrNoModel
	}
	if m.Version != ModelVersion {
		return fmt.Errorf("%w: version %d, want %d", ErrInvalidModel, m.Version, ModelVersion)
	}
	if strings.TrimSpace(m.PhraseName) == "" || len(m.PhraseName) > 96 {
		return fmt.Errorf("%w: name must be 1-96 characters", ErrInvalidModel)
	}
	if m.Rate < 8000 || m.Rate > 48000 {
		return fmt.Errorf("%w: sample_rate %d outside 8000..48000", ErrInvalidModel, m.Rate)
	}
	if m.ThresholdValue <= 0 || m.ThresholdValue >= 1 {
		return fmt.Errorf("%w: threshold %v outside (0,1)", ErrInvalidModel, m.ThresholdValue)
	}
	if m.Bands != Bands {
		return fmt.Errorf("%w: bands %d, want %d", ErrInvalidModel, m.Bands, Bands)
	}
	if len(m.Templates) == 0 || len(m.Templates) > 32 {
		return fmt.Errorf("%w: %d templates, want 1..32", ErrInvalidModel, len(m.Templates))
	}
	for ti, template := range m.Templates {
		// 0.2s..3s of phrase at a 10ms hop.
		if len(template) < 20 || len(template) > 300 {
			return fmt.Errorf("%w: template %d has %d frames, want 20..300", ErrInvalidModel, ti, len(template))
		}
		for fi, frame := range template {
			if len(frame) != FeatureDim {
				return fmt.Errorf("%w: template %d frame %d has %d bands", ErrInvalidModel, ti, fi, len(frame))
			}
			for _, v := range frame {
				if math.IsNaN(v) || math.IsInf(v, 0) || math.Abs(v) > 100 {
					return fmt.Errorf("%w: template %d frame %d has non-finite feature", ErrInvalidModel, ti, fi)
				}
			}
		}
	}
	return nil
}

// Enroll builds a model from recorded utterances of the phrase
// (PCM16 samples at sampleRate). Enroll at least 3 repeats in the
// target room/speaker for usable accuracy; 1 is accepted but weaker.
func Enroll(name string, sampleRate int, threshold float64, utterances [][]int16) (*TemplateModel, error) {
	if threshold == 0 {
		threshold = DefaultThreshold
	}
	if len(utterances) == 0 {
		return nil, fmt.Errorf("%w: no enrollment utterances", ErrInvalidModel)
	}
	model := &TemplateModel{
		Version: ModelVersion, PhraseName: strings.TrimSpace(name),
		Rate: sampleRate, ThresholdValue: threshold, Bands: Bands,
	}
	for i, utterance := range utterances {
		feats, rms := featuresFromSamples(utterance, sampleRate)
		trimmed := trimSilence(feats, rms)
		if len(trimmed) < 20 {
			return nil, fmt.Errorf("%w: utterance %d is silence or shorter than 0.2s of speech", ErrInvalidModel, i)
		}
		if len(trimmed) > 300 {
			return nil, fmt.Errorf("%w: utterance %d longer than 3s of speech; trim the recording", ErrInvalidModel, i)
		}
		model.Templates = append(model.Templates, trimmed)
	}
	if err := model.Validate(); err != nil {
		return nil, err
	}
	return model, nil
}

// LoadModelFile reads and validates a model file. A missing file is
// ErrNoModel (fail-closed), never a silently disabled detector that
// still reports healthy.
func LoadModelFile(path string) (*TemplateModel, error) {
	if strings.TrimSpace(path) == "" {
		return nil, ErrNoModel
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %s", ErrNoModel, path)
		}
		return nil, fmt.Errorf("wake: stat model file: %w", err)
	}
	if info.Size() > maxModelBytes {
		return nil, fmt.Errorf("%w: model file exceeds %d bytes", ErrInvalidModel, maxModelBytes)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("wake: read model file: %w", err)
	}
	var model TemplateModel
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&model); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidModel, err)
	}
	if err := model.Validate(); err != nil {
		return nil, err
	}
	return &model, nil
}

// SaveModelFile writes a model atomically with owner-only permissions
// (templates are derived from the operator's voice).
func SaveModelFile(path string, model *TemplateModel) error {
	if err := model.Validate(); err != nil {
		return err
	}
	raw, err := json.Marshal(model)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return fmt.Errorf("wake: write model file: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("wake: write model file: %w", err)
	}
	return nil
}

// Score returns the best template match over suffix windows of the
// feature stream, allowing ±25% speaking-rate variation around each
// template length (DTW absorbs the rest).
func (m *TemplateModel) Score(features [][]float64) (float64, error) {
	if err := m.Validate(); err != nil {
		return 0, err
	}
	best := 0.0
	if m.augmented == nil {
		for _, template := range m.Templates {
			m.augmented = append(m.augmented, augment(template))
		}
	}
	for ti, template := range m.Templates {
		augTemplate := m.augmented[ti]
		templateSilence := silenceFraction(template)
		for _, scale := range []float64{0.88, 1.0, 1.14} {
			window := int(float64(len(template)) * scale)
			if window < 10 || window > len(features) {
				continue
			}
			suffix := features[len(features)-window:]
			// A window that is mostly silence cannot be the phrase,
			// however well its zero vectors warp onto the template.
			if silenceFraction(suffix) > templateSilence+0.15 {
				continue
			}
			augSuffix := augment(suffix)
			dist := dtwDistance(augTemplate, augSuffix)
			// Segment coverage: every third of the phrase must match
			// the corresponding part of the window. Whole-phrase DTW
			// alone lets a single sustained sound (or a reversed
			// phrase) warp through segments it never produced.
			if third := worstThirdDistance(augTemplate, augSuffix); third*0.85 > dist {
				dist = third * 0.85
			}
			if score := math.Exp(-3 * dist); score > best {
				best = score
			}
		}
	}
	return best, nil
}

// dtwDistance is classic DTW with a Sakoe-Chiba band (±25% of length)
// and path-length normalization. Local distance is RMS feature diff.
func dtwDistance(a, b [][]float64) float64 { return dtwDistancePenalty(a, b, 1.8) }

func dtwDistancePenalty(a, b [][]float64, warpPenalty float64) float64 {
	n, m := len(a), len(b)
	band := max(n, m)/8 + 2
	const inf = math.MaxFloat64 / 4
	prev := make([]float64, m+1)
	curr := make([]float64, m+1)
	for j := range prev {
		prev[j] = inf
	}
	prev[0] = 0
	for i := 1; i <= n; i++ {
		for j := range curr {
			curr[j] = inf
		}
		lo := max(1, i-band)
		hi := min(m, i+band)
		// Keep the diagonal reachable when lengths differ.
		center := i * m / n
		lo = min(lo, max(1, center-band))
		hi = max(hi, min(m, center+band))
		for j := lo; j <= hi; j++ {
			cost := frameDistance(a[i-1], b[j-1])
			// Warp penalty: without it DTW can park on one template
			// frame while consuming the window, matching phrases
			// whose segments are in the wrong order.
			curr[j] = cost + math.Min(prev[j-1],
				math.Min(prev[j]+warpPenalty, curr[j-1]+warpPenalty))
		}
		prev, curr = curr, prev
	}
	if prev[m] >= inf/2 {
		return inf
	}
	return prev[m] / float64(n+m)
}

func frameDistance(a, b []float64) float64 {
	sum := 0.0
	for i := range a {
		d := a[i] - b[i]
		sum += d * d
	}
	return math.Sqrt(sum / float64(len(a)))
}

// augment appends scaled frame-to-frame deltas: spectral trajectory
// (which segment follows which) discriminates phrase order far better
// than static spectra alone.
func augment(feats [][]float64) [][]float64 {
	out := make([][]float64, len(feats))
	for i, f := range feats {
		row := make([]float64, 0, 2*len(f))
		row = append(row, f...)
		for j := range f {
			prev := 0.0
			if i > 0 {
				prev = feats[i-1][j]
			}
			row = append(row, 0.7*(f[j]-prev))
		}
		out[i] = row
	}
	return out
}

func silenceFraction(feats [][]float64) float64 {
	if len(feats) == 0 {
		return 1
	}
	silent := 0
	for _, f := range feats {
		zero := true
		for _, v := range f {
			if v != 0 {
				zero = false
				break
			}
		}
		if zero {
			silent++
		}
	}
	return float64(silent) / float64(len(feats))
}

func worstThirdDistance(template, window [][]float64) float64 {
	worst := 0.0
	n, m := len(template), len(window)
	for k := 0; k < 3; k++ {
		t := template[k*n/3 : (k+1)*n/3]
		lo := max(0, (k*m/3)-m/16)
		hi := min(m, ((k+1)*m/3)+m/16)
		if d := dtwDistancePenalty(t, window[lo:hi], 0.2); d > worst {
			worst = d
		}
	}
	return worst
}
