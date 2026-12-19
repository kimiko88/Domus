package camera

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pion/webrtc/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// End-to-end media test: a fake RTSP camera streams the real H.264 fixture
// in a loop; Domus must depacketize it (frames/keyframes/dimensions/FPS),
// record a parseable MP4 segment, serve it over real WebRTC (pion client
// receives RTP), and decode pixels via ffmpeg when available.

// streamingFakeCamera serves RTSP and loops fixture access units.
type streamingFakeCamera struct {
	ln        net.Listener
	aus       [][][]byte
	sps       []byte
	pps       []byte
	done      chan struct{}
	once      sync.Once
	dropFirst atomic.Bool // close the first connection shortly after PLAY
	plays     atomic.Int32
}

func startStreamingFakeCamera(t *testing.T) *streamingFakeCamera {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	f := &streamingFakeCamera{ln: ln, aus: fixtureAccessUnits(t), done: make(chan struct{})}
	for _, nal := range fixtureNALs(t) {
		switch nal[0] & 0x1F {
		case nalTypeSPS:
			f.sps = nal
		case nalTypePPS:
			f.pps = nal
		}
	}
	go f.acceptLoop()
	t.Cleanup(func() {
		f.once.Do(func() { close(f.done) })
		_ = ln.Close()
	})
	return f
}

func (f *streamingFakeCamera) url() string {
	return "rtsp://" + f.ln.Addr().String() + "/live"
}

func (f *streamingFakeCamera) acceptLoop() {
	for {
		conn, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.serve(conn)
	}
}

func (f *streamingFakeCamera) serve(conn net.Conn) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	sdp := "v=0\r\n" +
		"o=- 0 0 IN IP4 127.0.0.1\r\n" +
		"s=FakeCam\r\n" +
		"m=video 0 RTP/AVP 96\r\n" +
		"a=rtpmap:96 H264/90000\r\n" +
		"a=fmtp:96 packetization-mode=1;sprop-parameter-sets=" +
		base64.StdEncoding.EncodeToString(f.sps) + "," +
		base64.StdEncoding.EncodeToString(f.pps) + "\r\n" +
		"a=control:trackID=0\r\n"
	var writeMu sync.Mutex
	streaming := false
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		parts := strings.Fields(line)
		if len(parts) < 2 {
			continue
		}
		method := parts[0]
		headers := map[string]string{}
		for {
			h, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			h = strings.TrimSpace(h)
			if h == "" {
				break
			}
			if k, v, ok := strings.Cut(h, ":"); ok {
				headers[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
			}
		}
		respond := func(extra, body string) {
			writeMu.Lock()
			defer writeMu.Unlock()
			fmt.Fprintf(conn, "RTSP/1.0 200 OK\r\nCSeq: %s\r\n%sContent-Length: %d\r\n\r\n%s",
				headers["cseq"], extra, len(body), body)
		}
		switch method {
		case "DESCRIBE":
			respond("Content-Type: application/sdp\r\n", sdp)
		case "SETUP":
			respond("Session: 42;timeout=60\r\nTransport: RTP/AVP/TCP;unicast;interleaved=0-1\r\n", "")
		case "PLAY":
			respond("Session: 42\r\n", "")
			if f.plays.Add(1) == 1 && f.dropFirst.Load() {
				go func() {
					time.Sleep(250 * time.Millisecond)
					_ = conn.Close() // simulate camera reboot / network drop
				}()
			}
			if !streaming {
				streaming = true
				go f.stream(conn, &writeMu)
			}
		case "TEARDOWN":
			respond("", "")
			return
		default:
			respond("", "")
		}
	}
}

func (f *streamingFakeCamera) stream(conn net.Conn, writeMu *sync.Mutex) {
	var seq uint16 = 2000
	var ts uint32
	for {
		for _, au := range f.aus {
			for _, pkt := range packetizeAU(&seq, ts, au, 1200) {
				frame := append([]byte{'$', 0, byte(len(pkt) >> 8), byte(len(pkt))}, pkt...)
				writeMu.Lock()
				_, err := conn.Write(frame)
				writeMu.Unlock()
				if err != nil {
					return
				}
			}
			ts += h264ClockRate / 10
			select {
			case <-f.done:
				return
			case <-time.After(15 * time.Millisecond):
			}
		}
	}
}

func waitFor(t *testing.T, timeout time.Duration, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timeout waiting for %s", what)
}

func TestMedia_E2E_RTSPToMP4WebRTCAndDecode(t *testing.T) {
	recordDir := t.TempDir()
	t.Setenv("DOMUS_NVR_RECORD_DIR", recordDir)
	_, ffmpegOK := ffmpegPath()
	if ffmpegOK {
		t.Setenv("DOMUS_NVR_PIXEL_DECODE", "1")
	}

	cam := startStreamingFakeCamera(t)
	svc := NewService(NewMemoryRepository(), nil)
	registered, err := svc.RegisterCamera(context.Background(), "Fake", cam.url(), "", nil)
	require.NoError(t, err)
	// ICE-TCP fallback port: exercises the TCP candidate path end-to-end
	// (and works where UDP is blocked).
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	tcpPort := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	nvr := NewLocalNVR(svc, nil).WithWebRTCConfig(WebRTCConfig{
		MaxSessions: 1, GatherTimeout: 5 * time.Second, TCPPort: tcpPort,
	})

	_, err = nvr.StartIngestion(context.Background(), registered.ID)
	require.NoError(t, err)

	// Depacketization stats from the real stream.
	waitFor(t, 5*time.Second, ">=15 frames", func() bool {
		st, ok := nvr.IngestionStats(registered.ID)
		return ok && st.Media.Frames >= 15
	})
	stats, _ := nvr.IngestionStats(registered.ID)
	assert.Equal(t, "H264", stats.Media.Codec)
	assert.Equal(t, 320, stats.Media.Width)
	assert.Equal(t, 240, stats.Media.Height)
	assert.InDelta(t, 10.0, stats.Media.FPS, 0.5)
	assert.GreaterOrEqual(t, stats.Media.KeyFrames, uint64(1))
	assert.True(t, stats.Recording)
	if ffmpegOK {
		assert.Equal(t, "enabled", stats.PixelDecode)
	} else {
		assert.Equal(t, "unavailable", stats.PixelDecode)
	}

	// Invalid offer against a live stream fails as invalid, not 501.
	_, err = nvr.NegotiateWebRTC(context.Background(), registered.ID, "not sdp")
	assert.ErrorIs(t, err, ErrInvalidOffer)

	// Real WebRTC: pion client receives RTP media.
	clientSE := webrtc.SettingEngine{}
	clientSE.SetIncludeLoopbackCandidate(true)
	clientSE.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeTCP4})
	clientAPI := webrtc.NewAPI(webrtc.WithSettingEngine(clientSE))
	client, err := clientAPI.NewPeerConnection(webrtc.Configuration{})
	require.NoError(t, err)
	defer client.Close()
	_, err = client.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo,
		webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
	require.NoError(t, err)
	var rtpPackets int
	var rtpMu sync.Mutex
	trackSeen := make(chan struct{}, 1)
	client.OnTrack(func(track *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		assert.Equal(t, webrtc.MimeTypeH264, track.Codec().MimeType)
		select {
		case trackSeen <- struct{}{}:
		default:
		}
		buf := make([]byte, 1500)
		for {
			if _, _, err := track.Read(buf); err != nil {
				return
			}
			rtpMu.Lock()
			rtpPackets++
			rtpMu.Unlock()
		}
	})
	offer, err := client.CreateOffer(nil)
	require.NoError(t, err)
	gather := webrtc.GatheringCompletePromise(client)
	require.NoError(t, client.SetLocalDescription(offer))
	<-gather

	result, err := nvr.NegotiateWebRTC(context.Background(), registered.ID, client.LocalDescription().SDP)
	require.NoError(t, err)
	assert.Contains(t, result.AnswerSDP, "m=video")
	assert.Contains(t, result.AnswerSDP, "H264")
	assert.Contains(t, result.AnswerSDP, "a=ice-ufrag:")
	assert.NotEmpty(t, result.SessionID)

	// Session cap enforced.
	_, err = nvr.NegotiateWebRTC(context.Background(), registered.ID, client.LocalDescription().SDP)
	assert.ErrorIs(t, err, ErrTooManyWebRTCSessions)

	require.NoError(t, client.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeAnswer, SDP: result.AnswerSDP,
	}))
	select {
	case <-trackSeen:
	case <-time.After(5 * time.Second):
		t.Fatal("no WebRTC track received")
	}
	waitFor(t, 5*time.Second, ">=10 RTP packets over WebRTC", func() bool {
		rtpMu.Lock()
		defer rtpMu.Unlock()
		return rtpPackets >= 10
	})
	stats, _ = nvr.IngestionStats(registered.ID)
	assert.Equal(t, 1, stats.WebRTCSessions)

	// Pixel decoding via ffmpeg: real frame, right size, not blank.
	if ffmpegOK {
		waitFor(t, 10*time.Second, "decoded frame", func() bool {
			_, ok := nvr.LatestFrame(registered.ID)
			return ok
		})
		frame, ok := nvr.LatestFrame(registered.ID)
		require.True(t, ok)
		assert.Equal(t, 320, frame.Image.Bounds().Dx())
		assert.Equal(t, 240, frame.Image.Bounds().Dy())
		colors := map[[3]byte]struct{}{}
		for y := 0; y < 240; y += 17 {
			for x := 0; x < 320; x += 17 {
				i := frame.Image.PixOffset(x, y)
				colors[[3]byte{frame.Image.Pix[i], frame.Image.Pix[i+1], frame.Image.Pix[i+2]}] = struct{}{}
			}
		}
		assert.Greater(t, len(colors), 4, "decoded test pattern must not be blank")
	}

	// Stop: MP4 segment finalized and parseable; raw segment present.
	require.True(t, nvr.StopIngestion(registered.ID))
	camDir := filepath.Join(recordDir, sanitizeCameraID(registered.ID))
	entries, err := os.ReadDir(camDir)
	require.NoError(t, err)
	var mp4s, raw int
	for _, e := range entries {
		switch {
		case strings.HasSuffix(e.Name(), ".mp4"):
			mp4s++
			data, err := os.ReadFile(filepath.Join(camDir, e.Name()))
			require.NoError(t, err)
			probe, err := probeMP4(data)
			require.NoError(t, err)
			assert.Equal(t, 320, probe.Width)
			assert.GreaterOrEqual(t, probe.Samples, 10)
			assert.Greater(t, probe.DurationTicks, uint64(0))
		case strings.HasSuffix(e.Name(), ".rtpseg"):
			raw++
		default:
			t.Errorf("unexpected file %s", e.Name())
		}
	}
	assert.GreaterOrEqual(t, mp4s, 1)
	assert.GreaterOrEqual(t, raw, 1)
}

func TestWebRTC_ICEConfigFromEnv(t *testing.T) {
	t.Setenv("DOMUS_WEBRTC_ICE_SERVERS", "stun:stun.example.org:3478, turn:turn.example.org:3478|user1|secret1")
	t.Setenv("DOMUS_WEBRTC_NAT_IPS", "203.0.113.10, 203.0.113.11")
	t.Setenv("DOMUS_WEBRTC_UDP_PORTS", "40000-40100")
	cfg := webRTCConfigFromEnv()
	require.Len(t, cfg.ICEServers, 2)
	assert.Equal(t, []string{"stun:stun.example.org:3478"}, cfg.ICEServers[0].URLs)
	assert.Equal(t, "user1", cfg.ICEServers[1].Username)
	assert.Equal(t, "secret1", cfg.ICEServers[1].Credential)
	assert.Equal(t, []string{"203.0.113.10", "203.0.113.11"}, cfg.NAT1To1IPs)
	assert.Equal(t, uint16(40000), cfg.UDPPortMin)
	assert.Equal(t, uint16(40100), cfg.UDPPortMax)
	assert.Equal(t, 8, cfg.MaxSessions)
}

func TestMedia_ReconnectResumesFrames(t *testing.T) {
	cam := startStreamingFakeCamera(t)
	cam.dropFirst.Store(true)
	svc := NewService(NewMemoryRepository(), nil)
	registered, err := svc.RegisterCamera(context.Background(), "Fake", cam.url(), "", nil)
	require.NoError(t, err)
	nvr := NewLocalNVR(svc, nil)
	_, err = nvr.StartIngestion(context.Background(), registered.ID)
	require.NoError(t, err)
	defer nvr.StopIngestion(registered.ID)

	// First connection drops; client must reconnect (backoff 1s) and
	// frames must resume on the same pipeline.
	waitFor(t, 10*time.Second, "reconnect + frames resume", func() bool {
		st, ok := nvr.IngestionStats(registered.ID)
		return ok && st.Reconnects >= 1 && st.Media.Frames >= 25
	})
	stats, _ := nvr.IngestionStats(registered.ID)
	assert.GreaterOrEqual(t, stats.Reconnects, uint64(1))
	assert.Equal(t, 320, stats.Media.Width)
}
