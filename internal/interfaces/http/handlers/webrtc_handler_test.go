package handlers_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/domain/user"
	domusmw "github.com/domus-hub/domus/internal/interfaces/http/middleware"
	"github.com/pion/webrtc/v4"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Signaling auth test: POST /cameras/{id}/webrtc must return 401 without
// an authenticated user (even though the production route also sits
// behind RequireCameraView+RequireRole) and a real SDP answer with media
// for an authenticated admin when the camera is ingesting.
//
// The fake camera streams synthetic access units built from a real SPS/PPS
// (320x240) and IDR slice headers; pixel validity is proven separately in
// the camera package E2E test with a real ffmpeg-generated stream.

var (
	testSPS, _ = hex.DecodeString("6742c00bd90141fb011000000300100000030140f142a480")
	testPPS, _ = hex.DecodeString("68cb83cb20")
)

func startSignalingFakeCamera(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	done := make(chan struct{})
	t.Cleanup(func() { close(done); _ = ln.Close() })
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go serveSignalingFake(conn, done)
		}
	}()
	return "rtsp://" + ln.Addr().String() + "/live"
}

func serveSignalingFake(conn net.Conn, done chan struct{}) {
	defer conn.Close()
	reader := bufio.NewReader(conn)
	sdp := "v=0\r\nm=video 0 RTP/AVP 96\r\na=rtpmap:96 H264/90000\r\na=control:trackID=0\r\n"
	var mu sync.Mutex
	streaming := false
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			return
		}
		parts := strings.Fields(strings.TrimSpace(line))
		if len(parts) < 2 {
			continue
		}
		method := parts[0]
		cseq := ""
		for {
			h, err := reader.ReadString('\n')
			if err != nil {
				return
			}
			h = strings.TrimSpace(h)
			if h == "" {
				break
			}
			if strings.HasPrefix(strings.ToLower(h), "cseq:") {
				cseq = strings.TrimSpace(h[5:])
			}
		}
		respond := func(body string) {
			mu.Lock()
			defer mu.Unlock()
			fmt.Fprintf(conn, "RTSP/1.0 200 OK\r\nCSeq: %s\r\nContent-Length: %d\r\n\r\n%s", cseq, len(body), body)
		}
		switch method {
		case "DESCRIBE":
			respond(sdp)
		case "PLAY":
			respond("")
			if !streaming {
				streaming = true
				go func() {
					var seq uint16 = 1
					var ts uint32
					for {
						// One AU: STAP-A(SPS,PPS) + IDR slice, marker set.
						stap := []byte{0x78}
						for _, nal := range [][]byte{testSPS, testPPS} {
							stap = append(stap, byte(len(nal)>>8), byte(len(nal)))
							stap = append(stap, nal...)
						}
						idr := append([]byte{0x65, 0x88, 0x84}, make([]byte, 200)...)
						for i, payload := range [][]byte{stap, idr} {
							pkt := make([]byte, 12+len(payload))
							pkt[0] = 0x80
							pkt[1] = 96
							if i == 1 {
								pkt[1] |= 0x80
							}
							pkt[2], pkt[3] = byte(seq>>8), byte(seq)
							seq++
							pkt[4], pkt[5], pkt[6], pkt[7] = byte(ts>>24), byte(ts>>16), byte(ts>>8), byte(ts)
							copy(pkt[12:], payload)
							frame := append([]byte{'$', 0, byte(len(pkt) >> 8), byte(len(pkt))}, pkt...)
							mu.Lock()
							_, err := conn.Write(frame)
							mu.Unlock()
							if err != nil {
								return
							}
						}
						ts += 9000
						select {
						case <-done:
							return
						case <-time.After(30 * time.Millisecond):
						}
					}
				}()
			}
		case "TEARDOWN":
			respond("")
			return
		default:
			respond("")
		}
	}
}

func TestWebRTCSignaling_Auth401AndAuthenticatedAnswerWithMedia(t *testing.T) {
	// ICE-TCP fallback so media flows even where UDP is blocked.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	tcpPort := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	t.Setenv("DOMUS_WEBRTC_TCP_PORT", fmt.Sprint(tcpPort))

	r, h := setupEcosystemRouter()
	r.Post("/cameras/{id}/nvr/start", h.StartNVRIngestion)
	r.Post("/cameras/{id}/nvr/stop", h.StopNVRIngestion)

	adminCtx := domusmw.WithUser(context.Background(), &user.User{
		ID: "admin1", Username: "admin", Role: user.RoleAdmin, Enabled: true,
	})

	// Create camera pointing at the fake RTSP source.
	body, _ := json.Marshal(map[string]any{
		"name": "Fake", "stream_url": startSignalingFakeCamera(t),
	})
	req := httptest.NewRequest(http.MethodPost, "/cameras", bytes.NewReader(body))
	rr := httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	require.Equal(t, http.StatusCreated, rr.Code, rr.Body.String())
	var cam map[string]any
	require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &cam))
	camID := cam["id"].(string)
	defer func() {
		req := httptest.NewRequest(http.MethodPost, "/cameras/"+camID+"/nvr/stop", nil).WithContext(adminCtx)
		r.ServeHTTP(httptest.NewRecorder(), req)
	}()

	// Build a real pion offer (ICE-TCP + loopback).
	se := webrtc.SettingEngine{}
	se.SetIncludeLoopbackCandidate(true)
	se.SetNetworkTypes([]webrtc.NetworkType{webrtc.NetworkTypeTCP4})
	client, err := webrtc.NewAPI(webrtc.WithSettingEngine(se)).NewPeerConnection(webrtc.Configuration{})
	require.NoError(t, err)
	defer client.Close()
	_, err = client.AddTransceiverFromKind(webrtc.RTPCodecTypeVideo,
		webrtc.RTPTransceiverInit{Direction: webrtc.RTPTransceiverDirectionRecvonly})
	require.NoError(t, err)
	var rtpCount int
	var rtpMu sync.Mutex
	client.OnTrack(func(track *webrtc.TrackRemote, _ *webrtc.RTPReceiver) {
		buf := make([]byte, 1500)
		for {
			if _, _, err := track.Read(buf); err != nil {
				return
			}
			rtpMu.Lock()
			rtpCount++
			rtpMu.Unlock()
		}
	})
	offer, err := client.CreateOffer(nil)
	require.NoError(t, err)
	gather := webrtc.GatheringCompletePromise(client)
	require.NoError(t, client.SetLocalDescription(offer))
	<-gather
	offerBody, _ := json.Marshal(map[string]any{"offer_sdp": client.LocalDescription().SDP})

	// 401 without authentication.
	req = httptest.NewRequest(http.MethodPost, "/cameras/"+camID+"/webrtc", bytes.NewReader(offerBody))
	rr = httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusUnauthorized, rr.Code, rr.Body.String())

	// Authenticated but stream not started yet: 409, no fabricated SDP.
	req = httptest.NewRequest(http.MethodPost, "/cameras/"+camID+"/webrtc", bytes.NewReader(offerBody)).WithContext(adminCtx)
	rr = httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	assert.Equal(t, http.StatusConflict, rr.Code, rr.Body.String())

	// Start ingestion, then signaling succeeds with a real answer.
	req = httptest.NewRequest(http.MethodPost, "/cameras/"+camID+"/nvr/start", nil).WithContext(adminCtx)
	rr = httptest.NewRecorder()
	r.ServeHTTP(rr, req)
	require.Equal(t, http.StatusOK, rr.Code, rr.Body.String())

	var answerSDP string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		req = httptest.NewRequest(http.MethodPost, "/cameras/"+camID+"/webrtc", bytes.NewReader(offerBody)).WithContext(adminCtx)
		rr = httptest.NewRecorder()
		r.ServeHTTP(rr, req)
		if rr.Code == http.StatusOK {
			var resp struct {
				AnswerSDP string `json:"answer_sdp"`
				SessionID string `json:"session_id"`
			}
			require.NoError(t, json.Unmarshal(rr.Body.Bytes(), &resp))
			answerSDP = resp.AnswerSDP
			assert.NotEmpty(t, resp.SessionID)
			break
		}
		require.Equal(t, http.StatusConflict, rr.Code, rr.Body.String())
		time.Sleep(50 * time.Millisecond)
	}
	require.NotEmpty(t, answerSDP, "signaling never succeeded")
	assert.Contains(t, answerSDP, "m=video")
	assert.Contains(t, answerSDP, "H264")

	require.NoError(t, client.SetRemoteDescription(webrtc.SessionDescription{
		Type: webrtc.SDPTypeAnswer, SDP: answerSDP,
	}))
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rtpMu.Lock()
		n := rtpCount
		rtpMu.Unlock()
		if n >= 3 {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("no RTP media received over WebRTC")
}
