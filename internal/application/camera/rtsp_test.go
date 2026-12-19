package camera

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

// Regression tests for audit C05: RTSP ingestion is a real protocol
// session against a fake camera, with digest auth and measured counters.

type fakeRTSPCamera struct {
	ln       net.Listener
	mu       sync.Mutex
	methods  []string
	authSeen bool
	done     chan struct{}
}

func startFakeRTSPCamera(t *testing.T) *fakeRTSPCamera {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeRTSPCamera{ln: ln, done: make(chan struct{})}
	go f.serve()
	t.Cleanup(func() { close(f.done); _ = ln.Close() })
	return f
}

func (f *fakeRTSPCamera) url() string {
	return "rtsp://admin:secret@" + f.ln.Addr().String() + "/stream1"
}

func (f *fakeRTSPCamera) serve() {
	conn, err := f.ln.Accept()
	if err != nil {
		return
	}
	defer conn.Close()
	reader := bufio.NewReader(conn)
	sdp := "v=0\r\n" +
		"o=- 0 0 IN IP4 127.0.0.1\r\n" +
		"s=FakeCam\r\n" +
		"m=video 0 RTP/AVP 96\r\n" +
		"a=rtpmap:96 H264/90000\r\n" +
		"a=control:trackID=0\r\n" +
		"m=audio 0 RTP/AVP 97\r\n" +
		"a=rtpmap:97 MPEG4-GENERIC/8000\r\n" +
		"a=control:trackID=1\r\n"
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
		f.mu.Lock()
		f.methods = append(f.methods, method)
		if strings.HasPrefix(headers["authorization"], "Digest ") {
			f.authSeen = true
		}
		f.mu.Unlock()

		cseq := headers["cseq"]
		respond := func(status int, extra string, body string) {
			fmt.Fprintf(conn, "RTSP/1.0 %d X\r\nCSeq: %s\r\n%sContent-Length: %d\r\n\r\n%s",
				status, cseq, extra, len(body), body)
		}
		// Require digest auth for everything except the first OPTIONS.
		if method != "OPTIONS" && !strings.HasPrefix(headers["authorization"], "Digest ") {
			respond(401, "WWW-Authenticate: Digest realm=\"cam\", nonce=\"abc123\", qop=\"auth\"\r\n", "")
			continue
		}
		switch method {
		case "OPTIONS":
			respond(200, "Public: OPTIONS, DESCRIBE, SETUP, PLAY, TEARDOWN\r\n", "")
		case "DESCRIBE":
			respond(200, "Content-Type: application/sdp\r\n", sdp)
		case "SETUP":
			respond(200, "Session: 12345678;timeout=60\r\nTransport: RTP/AVP/TCP;unicast;interleaved=0-1\r\n", "")
		case "PLAY":
			respond(200, "Session: 12345678\r\n", "")
			// Push 5 interleaved RTP packets on channel 0, 1 RTCP on 1.
			for i := 0; i < 5; i++ {
				payload := []byte{0x80, 0x60, byte(i), 0, 0, 0, 0, 0, 0, 0, 0, 1, 0x65, 0x88}
				fmt.Fprintf(conn, "$%c%c%c%s", 0, byte(len(payload)>>8), byte(len(payload)), payload)
			}
			rtcp := []byte{0x80, 0xC8, 0, 1}
			fmt.Fprintf(conn, "$%c%c%c%s", 1, 0, byte(len(rtcp)), rtcp)
		case "TEARDOWN":
			respond(200, "", "")
			return
		default:
			respond(200, "", "")
		}
	}
}

func TestRTSP_IngestionSessionDigestAndPacketCounting(t *testing.T) {
	cam := startFakeRTSPCamera(t)
	svc := NewService(NewMemoryRepository(), nil)
	registered, err := svc.RegisterCamera(context.Background(), "Fake", cam.url(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	nvr := NewLocalNVR(svc, nil)

	stats, err := nvr.StartIngestion(context.Background(), registered.ID)
	if err != nil {
		t.Fatalf("StartIngestion: %v", err)
	}
	if len(stats.Tracks) != 2 || stats.Tracks[0].Codec != "H264" || stats.Tracks[1].Media != "audio" {
		t.Fatalf("tracks=%+v", stats.Tracks)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if s, ok := nvr.IngestionStats(registered.ID); ok && s.PacketsReceived >= 5 {
			stats = s
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if stats.PacketsReceived != 5 {
		t.Fatalf("packets=%d, want exactly 5 RTP (RTCP not counted)", stats.PacketsReceived)
	}
	if stats.BytesReceived == 0 || stats.LastPacketAt.IsZero() {
		t.Fatalf("measured counters missing: %+v", stats)
	}

	cam.mu.Lock()
	methods := append([]string(nil), cam.methods...)
	auth := cam.authSeen
	cam.mu.Unlock()
	if !auth {
		t.Fatal("digest auth never presented")
	}
	joined := strings.Join(methods, ",")
	for _, want := range []string{"OPTIONS", "DESCRIBE", "SETUP", "PLAY"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("method %s missing in %s", want, joined)
		}
	}

	status := nvr.GetStatus(context.Background())
	if !status.Enabled || status.State != "ingesting" || status.ActiveStreams != 1 {
		t.Fatalf("status=%+v", status)
	}
	if !strings.Contains(status.Reason, "not implemented") {
		t.Fatalf("status must declare recording/inference missing: %q", status.Reason)
	}

	if !nvr.StopIngestion(registered.ID) {
		t.Fatal("StopIngestion returned false")
	}
	if _, ok := nvr.IngestionStats(registered.ID); ok {
		t.Fatal("session still present after stop")
	}
	// Detection/clips still fail closed: ingestion is not inference.
	if _, err := nvr.ProcessDetection(context.Background(), registered.ID, AIDetection{Label: "person", Confidence: 0.9}); err == nil {
		t.Fatal("ProcessDetection must still fail closed")
	}
}

func TestRTSP_InvalidURLFailsClosed(t *testing.T) {
	svc := NewService(NewMemoryRepository(), nil)
	registered, _ := svc.RegisterCamera(context.Background(), "Bad", "http://192.168.1.9/video", "", nil)
	nvr := NewLocalNVR(svc, nil)
	if _, err := nvr.StartIngestion(context.Background(), registered.ID); err == nil {
		t.Fatal("non-RTSP URL must fail")
	}
}
