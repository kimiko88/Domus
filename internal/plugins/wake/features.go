package wake

import "math"

// Bands is the number of mel-spaced band log-energies per frame.
const Bands = 20

// FeatureDim is Bands plus one log-energy dimension. The energy contour
// matters: without it a silence+tone window can diagonally resemble a
// phrase whose first segment it never produced.
const FeatureDim = Bands + 1

func mel(f float64) float64    { return 2595 * math.Log10(1+f/700) }
func invMel(m float64) float64 { return 700 * (math.Pow(10, m/2595) - 1) }

// bandCenters returns mel-spaced center frequencies 100Hz..~8kHz.
func bandCenters(sampleRate int) []float64 {
	hi := math.Min(8000, float64(sampleRate)/2*0.95)
	lo := 100.0
	centers := make([]float64, Bands)
	for i := range centers {
		centers[i] = invMel(mel(lo) + (mel(hi)-mel(lo))*float64(i)/float64(Bands-1))
	}
	return centers
}

// extractFeature computes one frame's normalized log band energies and
// its RMS. Goertzel per band center: Bands*frameLen operations, trivial
// at a 10ms hop, and no FFT dependency.
func extractFeature(frame []float64, sampleRate int) ([]float64, float64) {
	n := len(frame)
	windowed := make([]float64, n)
	sumSq := 0.0
	for i, s := range frame {
		sumSq += s * s
		hann := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(n-1))
		windowed[i] = s * hann
	}
	rms := math.Sqrt(sumSq / float64(n))
	feat := make([]float64, Bands)
	for b, freq := range bandCenters(sampleRate) {
		w := 2 * math.Pi * freq / float64(sampleRate)
		coeff := 2 * math.Cos(w)
		var s0, s1, s2 float64
		for _, x := range windowed {
			s0 = x + coeff*s1 - s2
			s2, s1 = s1, s0
		}
		power := s1*s1 + s2*s2 - coeff*s1*s2
		if power < 0 {
			power = 0
		}
		feat[b] = math.Log(power/float64(n*n) + 1e-12)
	}
	if rms < 0.004 {
		// Silence/room tone: a defined zero vector instead of amplified
		// noise-floor shape.
		return make([]float64, FeatureDim), rms
	}
	// Normalize by the peak band (level invariance) with a bounded
	// dynamic range below it. Mean subtraction + clamping saturates a
	// wide plateau for tonal sounds and makes different pitches look
	// alike; peak-relative log energies keep the spectral shape.
	peak := feat[0]
	for _, v := range feat {
		if v > peak {
			peak = v
		}
	}
	for i := range feat {
		// Softmax-like peak emphasis: a band far below the peak carries
		// almost no weight, so different spectral peaks are far apart
		// instead of sharing a large equal-valued floor.
		feat[i] = 2 * math.Exp(math.Max(-6, math.Min(0, feat[i]-peak)))
	}
	// Smooth across neighbouring bands: small pitch/formant shifts
	// between repeats should not move energy to a disjoint feature.
	smoothed := make([]float64, FeatureDim)
	for i := range feat {
		lo, hi := feat[max(0, i-1)], feat[min(Bands-1, i+1)]
		smoothed[i] = 0.25*lo + 0.5*feat[i] + 0.25*hi
	}
	smoothed[Bands] = 2.5 * math.Max(0, math.Min(2, math.Log10(rms+1e-4)+2))
	return smoothed, rms
}

// featuresFromSamples frames a whole utterance (enrollment / scoring a
// recorded clip). Returns features and per-frame RMS.
func featuresFromSamples(samples []int16, sampleRate int) ([][]float64, []float64) {
	frameLen := sampleRate * frameMS / 1000
	hopLen := sampleRate * hopMS / 1000
	floats := make([]float64, len(samples))
	for i, s := range samples {
		floats[i] = float64(s) / 32768.0
	}
	var feats [][]float64
	var rms []float64
	for start := 0; start+frameLen <= len(floats); start += hopLen {
		f, r := extractFeature(floats[start:start+frameLen], sampleRate)
		feats = append(feats, f)
		rms = append(rms, r)
	}
	return feats, rms
}

// trimSilence drops leading/trailing low-energy frames, keeping a small
// pad so phrase onsets/offsets survive.
func trimSilence(feats [][]float64, rms []float64) [][]float64 {
	peak := 0.0
	for _, r := range rms {
		if r > peak {
			peak = r
		}
	}
	if peak < minRMS {
		return nil
	}
	threshold := math.Max(minRMS, peak*0.08)
	first, last := -1, -1
	for i, r := range rms {
		if r >= threshold {
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if first < 0 {
		return nil
	}
	first = max(0, first-2)
	last = min(len(feats)-1, last+2)
	return feats[first : last+1]
}
