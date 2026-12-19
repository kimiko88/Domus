package camera

import (
	"bufio"
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// RTSP ingestion (audit C05): a real RTSP client session —
// OPTIONS/DESCRIBE/SETUP (TCP-interleaved)/PLAY, Basic and Digest auth,
// SDP track parsing, interleaved RTP delivery to the media pipeline
// (h264.go depacketization, mp4.go segment recording, webrtc.go fan-out,
// decode.go optional pixel decoding). Inference remains unimplemented and
// fails closed; nothing here fabricates detections or clips.

const (
	maxRTSPHeaderBytes = 64 * 1024
	maxRTSPBodyBytes   = 256 * 1024
	maxRTPFrameBytes   = 2 * 1024 * 1024
)

// RTSPTrack is one SDP media section.
type RTSPTrack struct {
	Media       string `json:"media"`   // video, audio, ...
	Codec       string `json:"codec"`   // from a=rtpmap when present
	Control     string `json:"control"` // resolved SETUP URL
	Channel     int    `json:"channel"` // interleaved RTP channel
	PayloadType int    `json:"payload_type,omitempty"`
	ClockRate   int    `json:"clock_rate,omitempty"`
	// SPropParameterSets is the raw a=fmtp sprop-parameter-sets value
	// (base64 SPS,PPS for H.264) when the camera signals it.
	SPropParameterSets string `json:"-"`
}

// ParameterSets decodes sprop-parameter-sets into SPS/PPS NAL units.
func (t RTSPTrack) ParameterSets() (sps, pps []byte) {
	if t.SPropParameterSets == "" {
		return nil, nil
	}
	parts := strings.Split(t.SPropParameterSets, ",")
	decode := func(s string) []byte {
		b, err := base64.StdEncoding.DecodeString(strings.TrimSpace(s))
		if err != nil {
			return nil
		}
		return b
	}
	if len(parts) > 0 {
		sps = decode(parts[0])
	}
	if len(parts) > 1 {
		pps = decode(parts[1])
	}
	return sps, pps
}

// RTSPStats are measured ingestion + media pipeline counters. FPS is
// measured from depacketized frame RTP timestamps, never from packet
// counts.
type RTSPStats struct {
	Tracks          []RTSPTrack `json:"tracks"`
	PacketsReceived uint64      `json:"packets_received"`
	BytesReceived   uint64      `json:"bytes_received"`
	StartedAt       time.Time   `json:"started_at"`
	LastPacketAt    time.Time   `json:"last_packet_at,omitempty"`
	Reconnects      uint64      `json:"reconnects,omitempty"`
	Recording       bool        `json:"recording,omitempty"`
	RecordedBytes   int64       `json:"recorded_bytes,omitempty"`
	Media           MediaStats  `json:"media"`
	WebRTCSessions  int         `json:"webrtc_sessions,omitempty"`
	MP4Segments     int         `json:"mp4_segments,omitempty"`
	PixelDecode     string      `json:"pixel_decode,omitempty"` // enabled|available|unavailable
}

type rtspSession struct {
	conn   net.Conn
	reader *bufio.Reader
	cseq   int

	baseURL  string
	username string
	password string
	authHdr  string // computed after a 401 challenge
	session  string

	tracks  []RTSPTrack
	packets atomic.Uint64
	bytes   atomic.Uint64
	started time.Time
	lastPkt atomic.Int64 // unix nano

	onPacket func(track RTSPTrack, payload []byte)
}

type rtspResponse struct {
	status  int
	headers map[string]string
	body    []byte
}

// dialRTSP connects and performs OPTIONS/DESCRIBE/SETUP/PLAY. The returned
// session is ready for run().
func dialRTSP(ctx context.Context, rawURL string, onPacket func(RTSPTrack, []byte)) (*rtspSession, error) {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "rtsp" || u.Host == "" {
		return nil, fmt.Errorf("rtsp: invalid stream URL (rtsp://host/path required)")
	}
	host := u.Host
	if u.Port() == "" {
		host = net.JoinHostPort(u.Hostname(), "554")
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", host)
	if err != nil {
		return nil, fmt.Errorf("rtsp: dial %s: %w", host, err)
	}
	s := &rtspSession{
		conn: conn, reader: bufio.NewReader(conn),
		onPacket: onPacket, started: time.Now().UTC(),
	}
	if u.User != nil {
		s.username = u.User.Username()
		s.password, _ = u.User.Password()
	}
	u.User = nil
	s.baseURL = u.String()

	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	} else {
		_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	}
	fail := func(err error) (*rtspSession, error) {
		_ = conn.Close()
		return nil, err
	}

	if _, err := s.request(ctx, "OPTIONS", s.baseURL, nil); err != nil {
		return fail(err)
	}
	desc, err := s.request(ctx, "DESCRIBE", s.baseURL, map[string]string{"Accept": "application/sdp"})
	if err != nil {
		return fail(err)
	}
	contentBase := desc.headers["content-base"]
	if contentBase == "" {
		contentBase = s.baseURL
	}
	s.tracks = parseSDP(string(desc.body), contentBase)
	if len(s.tracks) == 0 {
		return fail(fmt.Errorf("rtsp: DESCRIBE returned no media tracks"))
	}
	for i := range s.tracks {
		s.tracks[i].Channel = i * 2
		resp, err := s.request(ctx, "SETUP", s.tracks[i].Control, map[string]string{
			"Transport": fmt.Sprintf("RTP/AVP/TCP;unicast;interleaved=%d-%d", i*2, i*2+1),
		})
		if err != nil {
			return fail(err)
		}
		if sess := resp.headers["session"]; sess != "" {
			s.session = strings.TrimSpace(strings.Split(sess, ";")[0])
		}
	}
	if _, err := s.request(ctx, "PLAY", s.baseURL, map[string]string{"Range": "npt=0.000-"}); err != nil {
		return fail(err)
	}
	_ = conn.SetDeadline(time.Time{})
	return s, nil
}

// request sends one RTSP request, answering a 401 challenge once.
func (s *rtspSession) request(ctx context.Context, method, target string, headers map[string]string) (*rtspResponse, error) {
	resp, err := s.doRequest(method, target, headers)
	if err != nil {
		return nil, err
	}
	if resp.status == 401 && s.username != "" {
		challenge := resp.headers["www-authenticate"]
		s.authHdr = computeAuth(challenge, s.username, s.password, method, target)
		if s.authHdr == "" {
			return nil, fmt.Errorf("rtsp: unsupported auth challenge %q", challenge)
		}
		resp, err = s.doRequest(method, target, headers)
		if err != nil {
			return nil, err
		}
	}
	if resp.status < 200 || resp.status >= 300 {
		return nil, fmt.Errorf("rtsp: %s %s -> %d", method, target, resp.status)
	}
	return resp, nil
}

func (s *rtspSession) doRequest(method, target string, headers map[string]string) (*rtspResponse, error) {
	s.cseq++
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s RTSP/1.0\r\nCSeq: %d\r\nUser-Agent: Domus-NVR\r\n", method, target, s.cseq)
	if s.session != "" {
		fmt.Fprintf(&b, "Session: %s\r\n", s.session)
	}
	if s.authHdr != "" {
		// Digest is bound to method+URI; recompute per request when the
		// stored header is a digest template marker.
		hdr := s.authHdr
		if strings.HasPrefix(hdr, "digest:") {
			hdr = digestHeader(strings.TrimPrefix(hdr, "digest:"), s.username, s.password, method, target)
		}
		fmt.Fprintf(&b, "Authorization: %s\r\n", hdr)
	}
	for k, v := range headers {
		fmt.Fprintf(&b, "%s: %s\r\n", k, v)
	}
	b.WriteString("\r\n")
	if _, err := io.WriteString(s.conn, b.String()); err != nil {
		return nil, fmt.Errorf("rtsp: write %s: %w", method, err)
	}
	return s.readResponse()
}

func (s *rtspSession) readResponse() (*rtspResponse, error) {
	// Skip any interleaved frames arriving before the response.
	for {
		peek, err := s.reader.Peek(1)
		if err != nil {
			return nil, fmt.Errorf("rtsp: read response: %w", err)
		}
		if peek[0] != '$' {
			break
		}
		if err := s.readInterleaved(); err != nil {
			return nil, err
		}
	}
	statusLine, err := readLine(s.reader)
	if err != nil {
		return nil, err
	}
	parts := strings.SplitN(statusLine, " ", 3)
	if len(parts) < 2 || !strings.HasPrefix(parts[0], "RTSP/") {
		return nil, fmt.Errorf("rtsp: malformed status line %q", statusLine)
	}
	status, _ := strconv.Atoi(parts[1])
	headers := map[string]string{}
	total := 0
	for {
		line, err := readLine(s.reader)
		if err != nil {
			return nil, err
		}
		if line == "" {
			break
		}
		total += len(line)
		if total > maxRTSPHeaderBytes {
			return nil, fmt.Errorf("rtsp: response headers too large")
		}
		if k, v, ok := strings.Cut(line, ":"); ok {
			headers[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	var body []byte
	if cl := headers["content-length"]; cl != "" {
		n, err := strconv.Atoi(cl)
		if err != nil || n < 0 || n > maxRTSPBodyBytes {
			return nil, fmt.Errorf("rtsp: invalid content-length %q", cl)
		}
		body = make([]byte, n)
		if _, err := io.ReadFull(s.reader, body); err != nil {
			return nil, fmt.Errorf("rtsp: read body: %w", err)
		}
	}
	return &rtspResponse{status: status, headers: headers, body: body}, nil
}

func readLine(r *bufio.Reader) (string, error) {
	line, err := r.ReadString('\n')
	if err != nil {
		return "", fmt.Errorf("rtsp: read line: %w", err)
	}
	if len(line) > maxRTSPHeaderBytes {
		return "", fmt.Errorf("rtsp: line too long")
	}
	return strings.TrimRight(line, "\r\n"), nil
}

// readInterleaved consumes one $-framed RTP/RTCP packet and counts it.
func (s *rtspSession) readInterleaved() error {
	header := make([]byte, 4)
	if _, err := io.ReadFull(s.reader, header); err != nil {
		return fmt.Errorf("rtsp: read interleaved header: %w", err)
	}
	if header[0] != '$' {
		return fmt.Errorf("rtsp: expected interleaved frame marker")
	}
	channel := int(header[1])
	length := int(header[2])<<8 | int(header[3])
	if length > maxRTPFrameBytes {
		return fmt.Errorf("rtsp: interleaved frame too large (%d bytes)", length)
	}
	payload := make([]byte, length)
	if _, err := io.ReadFull(s.reader, payload); err != nil {
		return fmt.Errorf("rtsp: read interleaved payload: %w", err)
	}
	// Even channels are RTP, odd are RTCP; count RTP only.
	if channel%2 == 0 {
		s.packets.Add(1)
		s.bytes.Add(uint64(length))
		s.lastPkt.Store(time.Now().UnixNano())
		if s.onPacket != nil {
			for _, tr := range s.tracks {
				if tr.Channel == channel {
					s.onPacket(tr, payload)
					break
				}
			}
		}
	}
	return nil
}

// run reads interleaved packets until ctx ends or the stream breaks.
// It sends periodic OPTIONS keepalives so cameras do not reap the session.
func (s *rtspSession) run(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = s.conn.Close()
		case <-done:
		}
	}()
	defer close(done)

	var writeMu sync.Mutex
	keepaliveDone := make(chan struct{})
	go func() {
		defer close(keepaliveDone)
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-done:
				return
			case <-ticker.C:
				writeMu.Lock()
				s.cseq++
				_, err := fmt.Fprintf(s.conn, "OPTIONS %s RTSP/1.0\r\nCSeq: %d\r\nSession: %s\r\n\r\n", s.baseURL, s.cseq, s.session)
				writeMu.Unlock()
				if err != nil {
					return
				}
			}
		}
	}()

	for {
		peek, err := s.reader.Peek(1)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("rtsp: stream read: %w", err)
		}
		if peek[0] == '$' {
			if err := s.readInterleaved(); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
		} else {
			// RTSP response to keepalive (or server request): consume it.
			if _, err := s.readResponse(); err != nil {
				if ctx.Err() != nil {
					return nil
				}
				return err
			}
		}
	}
}

func (s *rtspSession) stats() RTSPStats {
	st := RTSPStats{
		Tracks:          append([]RTSPTrack(nil), s.tracks...),
		PacketsReceived: s.packets.Load(),
		BytesReceived:   s.bytes.Load(),
		StartedAt:       s.started,
	}
	if ns := s.lastPkt.Load(); ns > 0 {
		st.LastPacketAt = time.Unix(0, ns).UTC()
	}
	return st
}

func (s *rtspSession) close() {
	// Best-effort TEARDOWN, bounded so Stop never hangs on a dead camera.
	_ = s.conn.SetWriteDeadline(time.Now().Add(time.Second))
	s.cseq++
	_, _ = fmt.Fprintf(s.conn, "TEARDOWN %s RTSP/1.0\r\nCSeq: %d\r\nSession: %s\r\n\r\n", s.baseURL, s.cseq, s.session)
	_ = s.conn.Close()
}

// parseSDP extracts media tracks and resolves a=control URLs.
func parseSDP(sdp, contentBase string) []RTSPTrack {
	var tracks []RTSPTrack
	var current *RTSPTrack
	for _, line := range strings.Split(sdp, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "m="):
			fields := strings.Fields(line[2:])
			media := ""
			if len(fields) > 0 {
				media = fields[0]
			}
			tracks = append(tracks, RTSPTrack{Media: media})
			current = &tracks[len(tracks)-1]
			if len(fields) > 3 {
				current.PayloadType, _ = strconv.Atoi(fields[3])
			}
		case current != nil && strings.HasPrefix(line, "a=control:"):
			control := strings.TrimSpace(line[len("a=control:"):])
			current.Control = resolveControl(contentBase, control)
		case current != nil && strings.HasPrefix(line, "a=rtpmap:"):
			// a=rtpmap:96 H264/90000
			rest := line[len("a=rtpmap:"):]
			if pt, codec, ok := strings.Cut(rest, " "); ok {
				if n, err := strconv.Atoi(pt); err == nil && n == current.PayloadType {
					parts := strings.Split(codec, "/")
					current.Codec = parts[0]
					if len(parts) > 1 {
						current.ClockRate, _ = strconv.Atoi(parts[1])
					}
				}
			}
		case current != nil && strings.HasPrefix(line, "a=fmtp:"):
			// a=fmtp:96 packetization-mode=1;sprop-parameter-sets=Z...,a...
			rest := line[len("a=fmtp:"):]
			if _, params, ok := strings.Cut(rest, " "); ok {
				for _, param := range strings.Split(params, ";") {
					if k, v, ok := strings.Cut(strings.TrimSpace(param), "="); ok &&
						strings.EqualFold(k, "sprop-parameter-sets") {
						current.SPropParameterSets = v
					}
				}
			}
		}
	}
	out := tracks[:0]
	for _, tr := range tracks {
		if tr.Control == "" {
			tr.Control = contentBase
		}
		out = append(out, tr)
	}
	return out
}

func resolveControl(base, control string) string {
	if control == "*" || control == "" {
		return base
	}
	if strings.HasPrefix(control, "rtsp://") || strings.HasPrefix(control, "rtsps://") {
		return control
	}
	if strings.HasSuffix(base, "/") {
		return base + control
	}
	return base + "/" + control
}

// computeAuth builds the Authorization header for a challenge. Digest
// challenges are stored as a template ("digest:<challenge>") and rendered
// per request because the digest binds method+URI.
func computeAuth(challenge, username, password, method, uri string) string {
	lower := strings.ToLower(challenge)
	switch {
	case strings.HasPrefix(lower, "basic"):
		return "Basic " + base64.StdEncoding.EncodeToString([]byte(username+":"+password))
	case strings.HasPrefix(lower, "digest"):
		return "digest:" + challenge
	}
	return ""
}

func digestHeader(challenge, username, password, method, uri string) string {
	params := map[string]string{}
	rest := strings.TrimSpace(challenge[len("Digest"):])
	for _, part := range strings.Split(rest, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok {
			params[strings.ToLower(k)] = strings.Trim(v, `"`)
		}
	}
	realm, nonce := params["realm"], params["nonce"]
	ha1 := md5Hex(username + ":" + realm + ":" + password)
	ha2 := md5Hex(method + ":" + uri)
	var response string
	if qop := params["qop"]; qop != "" {
		// qop may be a list; auth is the one we support.
		qop = strings.Split(qop, ",")[0]
		nc := "00000001"
		cnonce := "domusnvr"
		response = md5Hex(strings.Join([]string{ha1, nonce, nc, cnonce, qop, ha2}, ":"))
		return fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", qop=%s, nc=%s, cnonce="%s", response="%s"`,
			username, realm, nonce, uri, qop, nc, cnonce, response)
	}
	response = md5Hex(ha1 + ":" + nonce + ":" + ha2)
	return fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s", response="%s"`,
		username, realm, nonce, uri, response)
}

func md5Hex(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}
