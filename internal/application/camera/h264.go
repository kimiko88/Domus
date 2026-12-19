package camera

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Real H.264 media handling for RTSP ingestion: RTP depacketization
// (RFC 6184 single NAL, STAP-A, FU-A), access-unit assembly, SPS parsing
// (dimensions, VUI frame rate) and measured frame statistics. Pixel
// decoding is separate (decode.go, external ffmpeg when available); this
// file never invents frames: a sample is emitted only for a complete,
// uncorrupted access unit received from the camera.

const (
	nalTypeSlice    = 1
	nalTypeIDR      = 5
	nalTypeSEI      = 6
	nalTypeSPS      = 7
	nalTypePPS      = 8
	nalTypeAUD      = 9
	nalTypeSTAPA    = 24
	nalTypeFUA      = 28
	h264ClockRate   = 90000
	maxAccessUnit   = 16 << 20 // sanity bound for one assembled frame
	maxNALsPerFrame = 512
)

// VideoSample is one complete H.264 access unit (one frame).
type VideoSample struct {
	// NALs holds VCL NAL units (types 1 and 5) without start codes.
	// SPS/PPS travel separately so muxers/forwarders can place them
	// where their container requires.
	NALs         [][]byte
	SPS          []byte
	PPS          []byte
	KeyFrame     bool
	RTPTimestamp uint32 // 90 kHz clock
	ReceivedAt   time.Time
	Width        int
	Height       int
}

// AnnexB renders the sample as an Annex B byte stream. Parameter sets are
// included before keyframes (required by decoders and WebRTC receivers
// joining mid-stream).
func (s *VideoSample) AnnexB() []byte {
	var out []byte
	appendNAL := func(nal []byte) {
		out = append(out, 0, 0, 0, 1)
		out = append(out, nal...)
	}
	if s.KeyFrame {
		if len(s.SPS) > 0 {
			appendNAL(s.SPS)
		}
		if len(s.PPS) > 0 {
			appendNAL(s.PPS)
		}
	}
	for _, nal := range s.NALs {
		appendNAL(nal)
	}
	return out
}

// MediaStats are measured video pipeline counters for one camera.
type MediaStats struct {
	Codec           string    `json:"codec,omitempty"`
	Width           int       `json:"width,omitempty"`
	Height          int       `json:"height,omitempty"`
	FPS             float64   `json:"fps,omitempty"` // measured from RTP timestamps
	SPSFPS          float64   `json:"sps_fps,omitempty"`
	Frames          uint64    `json:"frames"`
	KeyFrames       uint64    `json:"key_frames"`
	DroppedPackets  uint64    `json:"dropped_packets"`
	DroppedFrames   uint64    `json:"dropped_frames"`
	UnsupportedNALs uint64    `json:"unsupported_nals"`
	LastFrameAt     time.Time `json:"last_frame_at,omitempty"`
	LastKeyFrameAt  time.Time `json:"last_key_frame_at,omitempty"`
}

// spsInfo is the subset of SPS fields Domus needs.
type spsInfo struct {
	ProfileIDC int
	LevelIDC   int
	Width      int
	Height     int
	FPS        float64 // from VUI timing_info; 0 when absent
}

type bitReader struct {
	data []byte
	pos  int // bit position
	err  bool
}

func (b *bitReader) u(n int) uint32 {
	var v uint32
	for i := 0; i < n; i++ {
		if b.pos/8 >= len(b.data) {
			b.err = true
			return 0
		}
		bit := (b.data[b.pos/8] >> (7 - uint(b.pos%8))) & 1
		v = v<<1 | uint32(bit)
		b.pos++
	}
	return v
}

func (b *bitReader) ue() uint32 {
	zeros := 0
	for {
		if zeros > 31 {
			b.err = true
			return 0
		}
		if b.u(1) == 1 {
			break
		}
		zeros++
	}
	if zeros == 0 {
		return 0
	}
	return (1<<uint(zeros) - 1) + b.u(zeros)
}

func (b *bitReader) se() int32 {
	v := b.ue()
	if v%2 == 0 {
		return -int32(v / 2)
	}
	return int32((v + 1) / 2)
}

// rbspUnescape removes emulation-prevention bytes (00 00 03 -> 00 00).
func rbspUnescape(nal []byte) []byte {
	out := make([]byte, 0, len(nal))
	zeros := 0
	for _, c := range nal {
		if zeros >= 2 && c == 0x03 {
			zeros = 0
			continue
		}
		out = append(out, c)
		if c == 0 {
			zeros++
		} else {
			zeros = 0
		}
	}
	return out
}

// parseSPS parses a Sequence Parameter Set NAL unit (including its header
// byte). Scaling matrices are rejected explicitly rather than misparsed;
// cameras in the field virtually never send them.
func parseSPS(nal []byte) (*spsInfo, error) {
	if len(nal) < 4 || nal[0]&0x1F != nalTypeSPS {
		return nil, errors.New("h264: not an SPS NAL unit")
	}
	rbsp := rbspUnescape(nal[1:])
	b := &bitReader{data: rbsp}
	info := &spsInfo{}
	info.ProfileIDC = int(b.u(8))
	b.u(8) // constraint flags + reserved
	info.LevelIDC = int(b.u(8))
	b.ue() // sps id

	chromaFormat := 1 // 4:2:0 default for profiles without the field
	switch info.ProfileIDC {
	case 100, 110, 122, 244, 44, 83, 86, 118, 128, 138, 139, 134, 135:
		chromaFormat = int(b.ue())
		if chromaFormat == 3 {
			b.u(1) // separate_colour_plane_flag
		}
		b.ue() // bit_depth_luma_minus8
		b.ue() // bit_depth_chroma_minus8
		b.u(1) // qpprime_y_zero_transform_bypass_flag
		if b.u(1) == 1 {
			return nil, errors.New("h264: SPS scaling matrices not supported")
		}
	}
	b.ue() // log2_max_frame_num_minus4
	switch pocType := b.ue(); pocType {
	case 0:
		b.ue() // log2_max_pic_order_cnt_lsb_minus4
	case 1:
		b.u(1) // delta_pic_order_always_zero_flag
		b.se() // offset_for_non_ref_pic
		b.se() // offset_for_top_to_bottom_field
		n := b.ue()
		for i := uint32(0); i < n && !b.err; i++ {
			b.se()
		}
	}
	b.ue() // max_num_ref_frames
	b.u(1) // gaps_in_frame_num_value_allowed_flag
	widthMBs := int(b.ue()) + 1
	heightMapUnits := int(b.ue()) + 1
	frameMBSOnly := b.u(1) == 1
	if !frameMBSOnly {
		b.u(1) // mb_adaptive_frame_field_flag
	}
	b.u(1) // direct_8x8_inference_flag
	var cropL, cropR, cropT, cropB int
	if b.u(1) == 1 { // frame_cropping_flag
		cropL, cropR, cropT, cropB = int(b.ue()), int(b.ue()), int(b.ue()), int(b.ue())
	}
	if b.err {
		return nil, errors.New("h264: truncated SPS")
	}

	subWidthC, subHeightC := 1, 1
	switch chromaFormat {
	case 1: // 4:2:0
		subWidthC, subHeightC = 2, 2
	case 2: // 4:2:2
		subWidthC, subHeightC = 2, 1
	case 3: // 4:4:4
		subWidthC, subHeightC = 1, 1
	}
	frameHeightFactor := 1
	if !frameMBSOnly {
		frameHeightFactor = 2
	}
	cropUnitX, cropUnitY := subWidthC, subHeightC*frameHeightFactor
	if chromaFormat == 0 { // monochrome
		cropUnitX, cropUnitY = 1, frameHeightFactor
	}
	info.Width = widthMBs*16 - (cropL+cropR)*cropUnitX
	info.Height = heightMapUnits*16*frameHeightFactor - (cropT+cropB)*cropUnitY
	if info.Width <= 0 || info.Height <= 0 || info.Width > 16384 || info.Height > 16384 {
		return nil, fmt.Errorf("h264: implausible SPS dimensions %dx%d", info.Width, info.Height)
	}

	// VUI parameters: walk to timing_info for the signalled frame rate.
	if b.u(1) == 1 { // vui_parameters_present_flag
		if b.u(1) == 1 { // aspect_ratio_info_present_flag
			if idc := b.u(8); idc == 255 {
				b.u(16)
				b.u(16)
			}
		}
		if b.u(1) == 1 { // overscan_info_present_flag
			b.u(1)
		}
		if b.u(1) == 1 { // video_signal_type_present_flag
			b.u(3)
			b.u(1)
			if b.u(1) == 1 { // colour_description_present_flag
				b.u(8)
				b.u(8)
				b.u(8)
			}
		}
		if b.u(1) == 1 { // chroma_loc_info_present_flag
			b.ue()
			b.ue()
		}
		if b.u(1) == 1 { // timing_info_present_flag
			numUnitsInTick := b.u(32)
			timeScale := b.u(32)
			if numUnitsInTick > 0 && timeScale > 0 && !b.err {
				info.FPS = float64(timeScale) / (2 * float64(numUnitsInTick))
			}
		}
	}
	return info, nil
}

// h264Depacketizer reassembles RTP payloads (RFC 6184) into access units.
// It is safe for concurrent use; Feed is called from the ingestion loop.
type h264Depacketizer struct {
	mu sync.Mutex

	sps, pps  []byte
	width     int
	height    int
	spsFPS    float64
	codecSeen bool

	// Current access unit under assembly.
	auActive  bool
	auTS      uint32
	auNALs    [][]byte
	auBytes   int
	auIDR     bool
	auCorrupt bool

	// FU-A reassembly.
	fuActive bool
	fuBuf    []byte

	seqInit bool
	lastSeq uint16

	lastEmittedTS uint32
	tsInit        bool
	fpsEMA        float64

	frames, keyFrames      uint64
	droppedPackets         uint64
	droppedFrames          uint64
	unsupportedNALs        uint64
	lastFrameAt, lastKeyAt time.Time
}

func newH264Depacketizer() *h264Depacketizer { return &h264Depacketizer{} }

// SeedParameterSets installs SPS/PPS learned from SDP sprop-parameter-sets
// so recording/WebRTC can start before the first in-band parameter sets.
func (d *h264Depacketizer) SeedParameterSets(sps, pps []byte) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.setSPSLocked(sps)
	if len(pps) > 0 {
		d.pps = append([]byte(nil), pps...)
	}
}

func (d *h264Depacketizer) setSPSLocked(sps []byte) {
	if len(sps) == 0 {
		return
	}
	d.sps = append([]byte(nil), sps...)
	if info, err := parseSPS(sps); err == nil {
		d.width, d.height, d.spsFPS = info.Width, info.Height, info.FPS
	}
}

// Reset clears assembly/sequence state after a reconnect (new RTP session,
// new sequence/timestamp base) while keeping parameter sets and counters.
func (d *h264Depacketizer) Reset() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.auActive, d.auNALs, d.auBytes, d.auIDR, d.auCorrupt = false, nil, 0, false, false
	d.fuActive, d.fuBuf = false, nil
	d.seqInit, d.tsInit = false, false
	d.fpsEMA = 0
}

// Feed consumes one RTP packet and returns a completed access unit, or nil
// when the frame is still incomplete. Malformed packets are counted as
// dropped, never surfaced as samples.
func (d *h264Depacketizer) Feed(packet []byte, now time.Time) *VideoSample {
	payload, ts, seq, marker, ok := parseRTPPacket(packet)
	if !ok || len(payload) == 0 {
		d.mu.Lock()
		d.droppedPackets++
		d.mu.Unlock()
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.codecSeen = true

	if d.seqInit {
		gap := int16(seq - d.lastSeq)
		switch {
		case gap == 1:
		case gap > 1:
			d.droppedPackets += uint64(gap - 1)
			d.auCorrupt = true
			d.fuActive, d.fuBuf = false, nil
		default: // duplicate or reordered: ignore the packet
			return nil
		}
	}
	d.seqInit, d.lastSeq = true, seq

	var emitted *VideoSample
	if d.auActive && ts != d.auTS {
		// Timestamp moved on without a marker: flush the previous AU.
		emitted = d.flushLocked(now)
	}
	if !d.auActive {
		d.auActive, d.auTS, d.auCorrupt = true, ts, false
	}

	d.handlePayloadLocked(payload)

	if marker {
		if s := d.flushLocked(now); s != nil {
			emitted = s
		}
	}
	return emitted
}

func (d *h264Depacketizer) handlePayloadLocked(payload []byte) {
	nalType := payload[0] & 0x1F
	switch {
	case nalType >= 1 && nalType <= 23:
		d.addNALocked(payload)
	case nalType == nalTypeSTAPA:
		rest := payload[1:]
		for len(rest) >= 2 {
			size := int(binary.BigEndian.Uint16(rest))
			rest = rest[2:]
			if size == 0 || size > len(rest) {
				d.auCorrupt = true
				return
			}
			d.addNALocked(rest[:size])
			rest = rest[size:]
		}
	case nalType == nalTypeFUA:
		if len(payload) < 2 {
			d.auCorrupt = true
			return
		}
		fuHeader := payload[1]
		start, end := fuHeader&0x80 != 0, fuHeader&0x40 != 0
		origType := fuHeader & 0x1F
		if start {
			d.fuActive = true
			d.fuBuf = []byte{(payload[0] & 0xE0) | origType}
			d.fuBuf = append(d.fuBuf, payload[2:]...)
		} else if d.fuActive {
			d.fuBuf = append(d.fuBuf, payload[2:]...)
			if len(d.fuBuf) > maxAccessUnit {
				d.auCorrupt = true
				d.fuActive, d.fuBuf = false, nil
				return
			}
		} else {
			// Fragment without a start (packet loss): frame is corrupt.
			d.auCorrupt = true
			return
		}
		if end && d.fuActive {
			d.addNALocked(d.fuBuf)
			d.fuActive, d.fuBuf = false, nil
		}
	default: // STAP-B, MTAP, FU-B: not produced by IP cameras; counted.
		d.unsupportedNALs++
		d.auCorrupt = true
	}
}

func (d *h264Depacketizer) addNALocked(nal []byte) {
	if len(nal) == 0 {
		return
	}
	switch nal[0] & 0x1F {
	case nalTypeSPS:
		d.setSPSLocked(nal)
	case nalTypePPS:
		d.pps = append([]byte(nil), nal...)
	case nalTypeSlice, nalTypeIDR:
		if len(d.auNALs) >= maxNALsPerFrame || d.auBytes+len(nal) > maxAccessUnit {
			d.auCorrupt = true
			return
		}
		d.auNALs = append(d.auNALs, append([]byte(nil), nal...))
		d.auBytes += len(nal)
		if nal[0]&0x1F == nalTypeIDR {
			d.auIDR = true
		}
	default:
		// SEI/AUD/filler: parsed and intentionally not forwarded.
	}
}

func (d *h264Depacketizer) flushLocked(now time.Time) *VideoSample {
	if !d.auActive {
		return nil
	}
	nals, idr, corrupt, ts := d.auNALs, d.auIDR, d.auCorrupt, d.auTS
	d.auActive, d.auNALs, d.auBytes, d.auIDR, d.auCorrupt = false, nil, 0, false, false
	d.fuActive, d.fuBuf = false, nil
	if corrupt || len(nals) == 0 {
		if corrupt {
			d.droppedFrames++
		}
		return nil
	}
	d.frames++
	d.lastFrameAt = now
	if idr {
		d.keyFrames++
		d.lastKeyAt = now
	}
	if d.tsInit {
		if delta := int32(ts - d.lastEmittedTS); delta > 0 && delta < h264ClockRate*5 {
			fps := float64(h264ClockRate) / float64(delta)
			if d.fpsEMA == 0 {
				d.fpsEMA = fps
			} else {
				d.fpsEMA = d.fpsEMA*0.8 + fps*0.2
			}
		}
	}
	d.tsInit, d.lastEmittedTS = true, ts
	return &VideoSample{
		NALs:         nals,
		SPS:          append([]byte(nil), d.sps...),
		PPS:          append([]byte(nil), d.pps...),
		KeyFrame:     idr,
		RTPTimestamp: ts,
		ReceivedAt:   now,
		Width:        d.width,
		Height:       d.height,
	}
}

// Stats returns measured counters. FPS comes from RTP timestamp deltas of
// emitted frames (source clock), not from packet counts.
func (d *h264Depacketizer) Stats() MediaStats {
	d.mu.Lock()
	defer d.mu.Unlock()
	st := MediaStats{
		Width: d.width, Height: d.height, FPS: d.fpsEMA, SPSFPS: d.spsFPS,
		Frames: d.frames, KeyFrames: d.keyFrames,
		DroppedPackets: d.droppedPackets, DroppedFrames: d.droppedFrames,
		UnsupportedNALs: d.unsupportedNALs,
		LastFrameAt:     d.lastFrameAt, LastKeyFrameAt: d.lastKeyAt,
	}
	if d.codecSeen {
		st.Codec = "H264"
	}
	return st
}

// ParameterSets returns the latest SPS/PPS, if known.
func (d *h264Depacketizer) ParameterSets() (sps, pps []byte, width, height int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]byte(nil), d.sps...), append([]byte(nil), d.pps...), d.width, d.height
}

// parseRTPPacket extracts payload/timestamp/sequence/marker from an RTP
// packet, handling CSRC lists, header extensions and padding.
func parseRTPPacket(packet []byte) (payload []byte, ts uint32, seq uint16, marker bool, ok bool) {
	if len(packet) < 12 || packet[0]>>6 != 2 {
		return nil, 0, 0, false, false
	}
	padding := packet[0]&0x20 != 0
	extension := packet[0]&0x10 != 0
	csrcCount := int(packet[0] & 0x0F)
	marker = packet[1]&0x80 != 0
	seq = binary.BigEndian.Uint16(packet[2:])
	ts = binary.BigEndian.Uint32(packet[4:])
	offset := 12 + 4*csrcCount
	if offset > len(packet) {
		return nil, 0, 0, false, false
	}
	if extension {
		if offset+4 > len(packet) {
			return nil, 0, 0, false, false
		}
		extWords := int(binary.BigEndian.Uint16(packet[offset+2:]))
		offset += 4 + 4*extWords
		if offset > len(packet) {
			return nil, 0, 0, false, false
		}
	}
	payload = packet[offset:]
	if padding && len(payload) > 0 {
		pad := int(payload[len(payload)-1])
		if pad == 0 || pad > len(payload) {
			return nil, 0, 0, false, false
		}
		payload = payload[:len(payload)-pad]
	}
	return payload, ts, seq, marker, true
}
