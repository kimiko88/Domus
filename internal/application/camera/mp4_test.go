package camera

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func muxFixture(t *testing.T) []byte {
	t.Helper()
	d := newH264Depacketizer()
	samples := feedFixture(t, d)
	require.NotEmpty(t, samples)
	var buf bytes.Buffer
	mux, err := newFMP4Muxer(&buf, samples[0].SPS, samples[0].PPS, 320, 240)
	require.NoError(t, err)
	for _, s := range samples {
		require.NoError(t, mux.WriteSample(s, h264ClockRate/10))
	}
	require.NoError(t, mux.Flush())
	return buf.Bytes()
}

func TestMP4_FragmentedMuxerBoxesAndDuration(t *testing.T) {
	data := muxFixture(t)
	probe, err := probeMP4(data)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(probe.Boxes), 4)
	assert.Equal(t, []string{"ftyp", "moov"}, probe.Boxes[:2])
	assert.Contains(t, probe.Boxes, "moof")
	assert.Contains(t, probe.Boxes, "mdat")
	assert.Equal(t, 320, probe.Width)
	assert.Equal(t, 240, probe.Height)
	assert.True(t, probe.HasAVCC)
	assert.Equal(t, 20, probe.Samples)
	assert.Equal(t, 2, probe.Fragments, "one fragment per GOP")
	// 20 samples x 9000 ticks (0.1 s) = 2.0 s.
	assert.Equal(t, uint64(20*h264ClockRate/10), probe.DurationTicks)
}

func TestMP4_FFprobeParsesAndDecodes(t *testing.T) {
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("ffprobe not installed")
	}
	path := filepath.Join(t.TempDir(), "segment.mp4")
	require.NoError(t, os.WriteFile(path, muxFixture(t), 0o600))
	out, err := exec.Command(ffprobe, "-hide_banner", "-v", "error",
		"-select_streams", "v:0",
		"-show_entries", "stream=codec_name,width,height,nb_read_frames",
		"-show_entries", "format=duration",
		"-count_frames", "-of", "default=noprint_wrappers=1", path).CombinedOutput()
	require.NoError(t, err, string(out))
	text := string(out)
	assert.Contains(t, text, "codec_name=h264")
	assert.Contains(t, text, "width=320")
	assert.Contains(t, text, "height=240")
	assert.Contains(t, text, "nb_read_frames=20")
	// duration=2.000000 (allow formatting variance)
	assert.True(t, strings.Contains(text, "duration=2."), text)
}

func TestMP4_RecorderSegmentFinalizedAndRetention(t *testing.T) {
	dir := t.TempDir()
	rec, err := newSegmentRecorder(dir, "cam1", 0, 0, 0)
	require.NoError(t, err)
	d := newH264Depacketizer()
	for _, s := range feedFixture(t, d) {
		require.NoError(t, rec.WriteSample(s))
	}
	require.NoError(t, rec.Close())
	assert.Equal(t, 1, rec.MP4Segments())

	entries, err := os.ReadDir(rec.dir)
	require.NoError(t, err)
	var mp4Path string
	for _, e := range entries {
		assert.NotContains(t, e.Name(), ".part", "finalized segments are renamed")
		if strings.HasSuffix(e.Name(), ".mp4") {
			mp4Path = filepath.Join(rec.dir, e.Name())
			info, _ := e.Info()
			assert.Equal(t, os.FileMode(0o600), info.Mode().Perm())
		}
	}
	require.NotEmpty(t, mp4Path)
	data, err := os.ReadFile(mp4Path)
	require.NoError(t, err)
	probe, err := probeMP4(data)
	require.NoError(t, err)
	assert.Equal(t, 20, probe.Samples)
	// Duration from RTP timestamp deltas: 19 intervals + last sample at
	// last known duration = 2.0 s.
	assert.Equal(t, uint64(2*h264ClockRate), probe.DurationTicks)
}
