package camera

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/pion/ice/v4"
	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"
	"github.com/pion/webrtc/v4/pkg/media"
)

// WebRTC live view: real ICE/DTLS/SRTP via pion/webrtc, fed with the same
// depacketized H.264 access units that go to the MP4 recorder. Signaling
// is a single authenticated HTTP offer/answer exchange (non-trickle: the
// answer is returned after ICE gathering completes, bounded by a timeout).
//
// Honest limits:
//   - H.264 video only. Audio tracks and H.265 cameras are not forwarded;
//     negotiation fails with ErrNoActiveStream instead of a fake answer.
//   - No PLI/FIR is sent to the camera (the RTSP client has no RTCP
//     feedback channel to it), so a receiver that loses packets resyncs at
//     the camera's next natural keyframe. PLI requests are counted.
//   - The camera must already be ingesting (POST /cameras/{id}/nvr/start)
//     with a recent keyframe; WebRTC does not start RTSP by itself.

var (
	// ErrNoActiveStream: camera not ingesting, not H.264, or no recent
	// keyframe — there is no media to offer.
	ErrNoActiveStream = errors.New("camera: no active H.264 stream for WebRTC (start NVR ingestion first)")
	// ErrTooManyWebRTCSessions caps concurrent viewers per camera.
	ErrTooManyWebRTCSessions = errors.New("camera: too many concurrent WebRTC sessions for this camera")
	// ErrInvalidOffer: the SDP offer could not be parsed/negotiated.
	ErrInvalidOffer = errors.New("camera: invalid WebRTC offer")
)

// ICEServerConfig mirrors the browser RTCIceServer shape.
type ICEServerConfig struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// WebRTCConfig is operator configuration for ICE. Defaults are LAN-first:
// no STUN/TURN (host candidates only), which is the right default for a
// local-first hub; remote access adds servers explicitly.
type WebRTCConfig struct {
	ICEServers []ICEServerConfig
	NAT1To1IPs []string // public IPs to advertise as host candidates
	UDPPortMin uint16
	UDPPortMax uint16
	// TCPPort, when >0, also offers ICE-TCP candidates on this port
	// (shared mux listener) for networks that block UDP. Browsers
	// support ICE-TCP as passive candidates.
	TCPPort       int
	MaxSessions   int // per camera; default 8
	GatherTimeout time.Duration
}

// webRTCConfigFromEnv reads:
//
//	DOMUS_WEBRTC_ICE_SERVERS  comma list of url[|username|credential]
//	                          e.g. stun:stun.example.org:3478,turn:turn.example.org:3478|user|pass
//	DOMUS_WEBRTC_NAT_IPS      comma list of public IPs (NAT 1:1)
//	DOMUS_WEBRTC_UDP_PORTS    "min-max" ephemeral UDP range for ICE
func webRTCConfigFromEnv() WebRTCConfig {
	cfg := WebRTCConfig{MaxSessions: 8, GatherTimeout: 10 * time.Second}
	for _, entry := range strings.Split(os.Getenv("DOMUS_WEBRTC_ICE_SERVERS"), ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.Split(entry, "|")
		srv := ICEServerConfig{URLs: []string{strings.TrimSpace(parts[0])}}
		if len(parts) > 1 {
			srv.Username = parts[1]
		}
		if len(parts) > 2 {
			srv.Credential = parts[2]
		}
		cfg.ICEServers = append(cfg.ICEServers, srv)
	}
	for _, ip := range strings.Split(os.Getenv("DOMUS_WEBRTC_NAT_IPS"), ",") {
		if ip = strings.TrimSpace(ip); ip != "" {
			cfg.NAT1To1IPs = append(cfg.NAT1To1IPs, ip)
		}
	}
	if ports := os.Getenv("DOMUS_WEBRTC_UDP_PORTS"); ports != "" {
		if lo, hi, ok := strings.Cut(ports, "-"); ok {
			loN, errLo := strconv.ParseUint(strings.TrimSpace(lo), 10, 16)
			hiN, errHi := strconv.ParseUint(strings.TrimSpace(hi), 10, 16)
			if errLo == nil && errHi == nil && loN > 0 && hiN > loN {
				cfg.UDPPortMin, cfg.UDPPortMax = uint16(loN), uint16(hiN)
			}
		}
	}
	if port, err := strconv.Atoi(os.Getenv("DOMUS_WEBRTC_TCP_PORT")); err == nil && port > 0 && port < 65536 {
		cfg.TCPPort = port
	}
	return cfg
}

func (c WebRTCConfig) pionConfig() webrtc.Configuration {
	cfg := webrtc.Configuration{}
	for _, srv := range c.ICEServers {
		cfg.ICEServers = append(cfg.ICEServers, webrtc.ICEServer{
			URLs: srv.URLs, Username: srv.Username, Credential: srv.Credential,
		})
	}
	return cfg
}

// WebRTCSessionResult is the signaling answer returned to the browser.
type WebRTCSessionResult struct {
	CameraID   string            `json:"camera_id"`
	SessionID  string            `json:"session_id"`
	AnswerSDP  string            `json:"answer_sdp"`
	ICEServers []ICEServerConfig `json:"ice_servers,omitempty"`
}

type webRTCSession struct {
	id       string
	cameraID string
	pc       *webrtc.PeerConnection
	cancel   context.CancelFunc
	sent     atomic.Uint64
	pli      atomic.Uint64
}

// webRTCSessions tracks live sessions per camera.
type webRTCSessions struct {
	mu    sync.Mutex
	byID  map[string]*webRTCSession
	byCam map[string]int
	total uint64

	tcpMux     ice.TCPMux
	tcpMuxPort int
}

// iceTCPMux returns the shared ICE-TCP mux listener for the configured
// port, creating it on first use. It lives for the process lifetime
// (one listener shared by all sessions/cameras).
func (s *webRTCSessions) iceTCPMux(port int) (ice.TCPMux, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tcpMux != nil && s.tcpMuxPort == port {
		return s.tcpMux, nil
	}
	if s.tcpMux != nil {
		return nil, fmt.Errorf("camera: webrtc ICE-TCP already listening on port %d", s.tcpMuxPort)
	}
	listener, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
	if err != nil {
		return nil, fmt.Errorf("camera: webrtc ICE-TCP listen :%d: %w", port, err)
	}
	s.tcpMux = webrtc.NewICETCPMux(nil, listener, 8)
	s.tcpMuxPort = port
	return s.tcpMux, nil
}

func newWebRTCSessions() *webRTCSessions {
	return &webRTCSessions{byID: make(map[string]*webRTCSession), byCam: make(map[string]int)}
}

func (s *webRTCSessions) add(sess *webRTCSession, max int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if max > 0 && s.byCam[sess.cameraID] >= max {
		return false
	}
	s.byID[sess.id] = sess
	s.byCam[sess.cameraID]++
	s.total++
	return true
}

func (s *webRTCSessions) remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if sess, ok := s.byID[id]; ok {
		delete(s.byID, id)
		s.byCam[sess.cameraID]--
	}
}

func (s *webRTCSessions) count(cameraID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.byCam[cameraID]
}

// negotiateWebRTC runs one offer/answer exchange against a camera pipeline
// and starts forwarding samples. The caller (LocalNVR) owns authn/z: the
// HTTP route requires an authenticated admin with camera-view permission.
func negotiateWebRTC(ctx context.Context, cfg WebRTCConfig, sessions *webRTCSessions, cameraID string, pipe *mediaPipeline, offerSDP string) (*WebRTCSessionResult, error) {
	if pipe == nil || !pipe.readyForWebRTC() {
		return nil, ErrNoActiveStream
	}
	if strings.TrimSpace(offerSDP) == "" {
		return nil, fmt.Errorf("%w: empty offer", ErrInvalidOffer)
	}

	settingEngine := webrtc.SettingEngine{}
	// Local-first hub: a browser on the hub itself (kiosk) should connect
	// via loopback instead of hairpinning through the LAN interface.
	settingEngine.SetIncludeLoopbackCandidate(true)
	if len(cfg.NAT1To1IPs) > 0 {
		settingEngine.SetNAT1To1IPs(cfg.NAT1To1IPs, webrtc.ICECandidateTypeHost)
	}
	if cfg.TCPPort > 0 {
		mux, err := sessions.iceTCPMux(cfg.TCPPort)
		if err != nil {
			return nil, err
		}
		settingEngine.SetICETCPMux(mux)
		settingEngine.SetNetworkTypes([]webrtc.NetworkType{
			webrtc.NetworkTypeUDP4, webrtc.NetworkTypeUDP6,
			webrtc.NetworkTypeTCP4, webrtc.NetworkTypeTCP6,
		})
	}
	if cfg.UDPPortMin > 0 && cfg.UDPPortMax > cfg.UDPPortMin {
		if err := settingEngine.SetEphemeralUDPPortRange(cfg.UDPPortMin, cfg.UDPPortMax); err != nil {
			return nil, fmt.Errorf("camera: webrtc udp port range: %w", err)
		}
	}
	api := webrtc.NewAPI(webrtc.WithSettingEngine(settingEngine))
	pc, err := api.NewPeerConnection(cfg.pionConfig())
	if err != nil {
		return nil, fmt.Errorf("camera: webrtc peer connection: %w", err)
	}
	track, err := webrtc.NewTrackLocalStaticSample(
		webrtc.RTPCodecCapability{MimeType: webrtc.MimeTypeH264, ClockRate: h264ClockRate},
		"video", "domus-"+cameraID)
	if err != nil {
		_ = pc.Close()
		return nil, err
	}
	sender, err := pc.AddTrack(track)
	if err != nil {
		_ = pc.Close()
		return nil, err
	}

	sessCtx, cancel := context.WithCancel(context.Background())
	sess := &webRTCSession{id: "wrtc_" + uuid.NewString(), cameraID: cameraID, pc: pc, cancel: cancel}
	if !sessions.add(sess, cfg.MaxSessions) {
		cancel()
		_ = pc.Close()
		return nil, ErrTooManyWebRTCSessions
	}
	cleanup := func() {
		cancel()
		sessions.remove(sess.id)
		_ = pc.Close()
	}

	// Count PLI/FIR from the receiver (see package limit note: they cannot
	// be relayed to the RTSP camera).
	go func() {
		for {
			packets, _, err := sender.ReadRTCP()
			if err != nil {
				return
			}
			for _, pkt := range packets {
				switch pkt.(type) {
				case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
					sess.pli.Add(1)
				}
			}
		}
	}()

	pc.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		switch state {
		case webrtc.ICEConnectionStateDisconnected, webrtc.ICEConnectionStateFailed, webrtc.ICEConnectionStateClosed:
			cleanup()
		}
	})

	samples, unsubscribe := pipe.Subscribe()
	go forwardSamples(sessCtx, sess, track, samples, unsubscribe)

	if err := pc.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeOffer, SDP: offerSDP,
	}); err != nil {
		cleanup()
		return nil, fmt.Errorf("%w: %v", ErrInvalidOffer, err)
	}
	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		cleanup()
		return nil, fmt.Errorf("%w: %v", ErrInvalidOffer, err)
	}
	gatherComplete := webrtc.GatheringCompletePromise(pc)
	if err := pc.SetLocalDescription(answer); err != nil {
		cleanup()
		return nil, err
	}
	timeout := cfg.GatherTimeout
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	select {
	case <-gatherComplete:
	case <-time.After(timeout):
		// Return the answer with candidates gathered so far rather than
		// failing the viewer; host candidates arrive first on LAN.
	case <-ctx.Done():
		cleanup()
		return nil, ctx.Err()
	}
	local := pc.LocalDescription()
	if local == nil {
		cleanup()
		return nil, errors.New("camera: webrtc local description missing after gathering")
	}
	return &WebRTCSessionResult{
		CameraID:   cameraID,
		SessionID:  sess.id,
		AnswerSDP:  local.SDP,
		ICEServers: cfg.ICEServers,
	}, nil
}

// forwardSamples writes access units to the WebRTC track, starting at a
// keyframe (with SPS/PPS in-band) so the receiver can decode immediately.
func forwardSamples(ctx context.Context, sess *webRTCSession, track *webrtc.TrackLocalStaticSample, samples <-chan *VideoSample, unsubscribe func()) {
	defer unsubscribe()
	started := false
	var prevTS uint32
	var prevDur time.Duration = 33 * time.Millisecond
	for {
		select {
		case <-ctx.Done():
			return
		case sample := <-samples:
			if !started {
				if !sample.KeyFrame {
					continue
				}
				started = true
			}
			if delta := int32(sample.RTPTimestamp - prevTS); prevTS != 0 && delta > 0 && delta < h264ClockRate*5 {
				prevDur = time.Duration(delta) * time.Second / h264ClockRate
			}
			prevTS = sample.RTPTimestamp
			if err := track.WriteSample(media.Sample{Data: sample.AnnexB(), Duration: prevDur}); err != nil {
				return
			}
			sess.sent.Add(1)
		}
	}
}
