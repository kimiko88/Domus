package camera

import (
	"encoding/base64"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testNow() time.Time { return time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC) }

func TestH264_DepacketizeFixtureFramesKeyframesDimensionsFPS(t *testing.T) {
	d := newH264Depacketizer()
	samples := feedFixture(t, d)

	require.Len(t, samples, 20, "2 s at 10 fps")
	keyframes := 0
	for i, s := range samples {
		assert.Equal(t, 320, s.Width)
		assert.Equal(t, 240, s.Height)
		assert.NotEmpty(t, s.SPS)
		assert.NotEmpty(t, s.PPS)
		if s.KeyFrame {
			keyframes++
			assert.Contains(t, []int{0, 10}, i, "IDR at GOP starts")
		}
	}
	assert.Equal(t, 2, keyframes)

	stats := d.Stats()
	assert.Equal(t, "H264", stats.Codec)
	assert.Equal(t, uint64(20), stats.Frames)
	assert.Equal(t, uint64(2), stats.KeyFrames)
	assert.Equal(t, uint64(0), stats.DroppedPackets)
	assert.Equal(t, uint64(0), stats.DroppedFrames)
	assert.InDelta(t, 10.0, stats.FPS, 0.01, "measured from RTP timestamps")
}

func TestH264_SPSParseDimensionsAndFPS(t *testing.T) {
	var sps []byte
	for _, nal := range fixtureNALs(t) {
		if nal[0]&0x1F == nalTypeSPS {
			sps = nal
			break
		}
	}
	require.NotEmpty(t, sps)
	info, err := parseSPS(sps)
	require.NoError(t, err)
	assert.Equal(t, 320, info.Width)
	assert.Equal(t, 240, info.Height)
	assert.Equal(t, 66, info.ProfileIDC, "Constrained Baseline")
	// x264 signals fps in VUI timing_info for this fixture.
	assert.InDelta(t, 10.0, info.FPS, 0.01)
}

func TestH264_PacketLossDropsFrameNotFabricates(t *testing.T) {
	aus := fixtureAccessUnits(t)
	d := newH264Depacketizer()
	var seq uint16 = 500
	var samples []*VideoSample
	// First AU (IDR, FU-A fragmented): drop a middle fragment.
	packets := packetizeAU(&seq, 0, aus[0], 300)
	require.Greater(t, len(packets), 3)
	for i, pkt := range packets {
		if i == 2 {
			continue // lost packet
		}
		if s := d.Feed(pkt, testNow()); s != nil {
			samples = append(samples, s)
		}
	}
	assert.Empty(t, samples, "corrupt IDR must not be emitted")
	stats := d.Stats()
	assert.Equal(t, uint64(1), stats.DroppedPackets)
	assert.Equal(t, uint64(1), stats.DroppedFrames)

	// Next AU arrives intact and is emitted.
	for _, pkt := range packetizeAU(&seq, h264ClockRate/10, aus[1], 1200) {
		if s := d.Feed(pkt, testNow()); s != nil {
			samples = append(samples, s)
		}
	}
	require.Len(t, samples, 1)
	assert.False(t, samples[0].KeyFrame)
}

func TestH264_MalformedPacketsCounted(t *testing.T) {
	d := newH264Depacketizer()
	assert.Nil(t, d.Feed([]byte{0x00, 0x01}, testNow()))
	assert.Nil(t, d.Feed(makeRTPPacket(1, 0, true, []byte{}), testNow()))
	assert.Equal(t, uint64(2), d.Stats().DroppedPackets)
}

func TestSDP_ParseH264FmtpAndSprop(t *testing.T) {
	// sprop from the fixture SPS/PPS.
	var sps, pps []byte
	for _, nal := range fixtureNALs(t) {
		switch nal[0] & 0x1F {
		case nalTypeSPS:
			sps = nal
		case nalTypePPS:
			pps = nal
		}
	}
	sdp := "v=0\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\n" +
		"a=fmtp:96 packetization-mode=1;profile-level-id=42c00b;sprop-parameter-sets=" +
		base64.StdEncoding.EncodeToString(sps) + "," + base64.StdEncoding.EncodeToString(pps) + "\r\na=control:trackID=0\r\n" +
		"m=audio 0 RTP/AVP 97\r\na=rtpmap:97 MPEG4-GENERIC/8000\r\na=control:trackID=1\r\n"
	tracks := parseSDP(sdp, "rtsp://cam/live")
	require.Len(t, tracks, 2)
	assert.Equal(t, "H264", tracks[0].Codec)
	assert.Equal(t, 96, tracks[0].PayloadType)
	assert.Equal(t, 90000, tracks[0].ClockRate)
	gotSPS, gotPPS := tracks[0].ParameterSets()
	assert.Equal(t, sps, gotSPS)
	assert.Equal(t, pps, gotPPS)
}
