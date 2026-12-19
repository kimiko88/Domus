package camera

import (
	"encoding/base64"
	"encoding/binary"
	"testing"
)

// Test helpers: turn the real ffmpeg-generated Annex B fixture into RTP
// packets the way an IP camera would (STAP-A for SPS+PPS, FU-A
// fragmentation for large slices, marker bit at access-unit end).

func fixtureNALs(t *testing.T) [][]byte {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString(fixtureH264Base64)
	if err != nil {
		t.Fatalf("fixture base64: %v", err)
	}
	var nals [][]byte
	start := -1
	for i := 0; i+2 < len(raw); i++ {
		if raw[i] == 0 && raw[i+1] == 0 && (raw[i+2] == 1 || (raw[i+2] == 0 && i+3 < len(raw) && raw[i+3] == 1)) {
			codeLen := 3
			if raw[i+2] == 0 {
				codeLen = 4
			}
			if start >= 0 && i > start {
				nals = append(nals, raw[start:i])
			}
			start = i + codeLen
			i += codeLen - 1
		}
	}
	if start >= 0 && start < len(raw) {
		nals = append(nals, raw[start:])
	}
	if len(nals) == 0 {
		t.Fatal("fixture has no NAL units")
	}
	return nals
}

// fixtureAccessUnits groups fixture NALs into frames (each ending with a
// VCL NAL).
func fixtureAccessUnits(t *testing.T) [][][]byte {
	t.Helper()
	var aus [][][]byte
	var cur [][]byte
	for _, nal := range fixtureNALs(t) {
		cur = append(cur, nal)
		if typ := nal[0] & 0x1F; typ == nalTypeSlice || typ == nalTypeIDR {
			aus = append(aus, cur)
			cur = nil
		}
	}
	return aus
}

func makeRTPPacket(seq uint16, ts uint32, marker bool, payload []byte) []byte {
	pkt := make([]byte, 12+len(payload))
	pkt[0] = 0x80
	pkt[1] = 96
	if marker {
		pkt[1] |= 0x80
	}
	binary.BigEndian.PutUint16(pkt[2:], seq)
	binary.BigEndian.PutUint32(pkt[4:], ts)
	binary.BigEndian.PutUint32(pkt[8:], 0x11223344) // SSRC
	copy(pkt[12:], payload)
	return pkt
}

// packetizeAU converts one access unit to RTP packets. SPS+PPS are sent as
// one STAP-A, slices larger than mtu as FU-A fragments.
func packetizeAU(seq *uint16, ts uint32, au [][]byte, mtu int) [][]byte {
	var payloads [][]byte
	var stap [][]byte
	flushStap := func() {
		if len(stap) == 0 {
			return
		}
		if len(stap) == 1 {
			payloads = append(payloads, stap[0])
		} else {
			p := []byte{(stap[0][0] & 0xE0) | nalTypeSTAPA}
			for _, nal := range stap {
				var sz [2]byte
				binary.BigEndian.PutUint16(sz[:], uint16(len(nal)))
				p = append(p, sz[:]...)
				p = append(p, nal...)
			}
			payloads = append(payloads, p)
		}
		stap = nil
	}
	for _, nal := range au {
		typ := nal[0] & 0x1F
		if typ == nalTypeSPS || typ == nalTypePPS {
			stap = append(stap, nal)
			continue
		}
		flushStap()
		if len(nal) <= mtu {
			payloads = append(payloads, nal)
			continue
		}
		// FU-A fragmentation.
		body := nal[1:]
		for len(body) > 0 {
			chunk := mtu - 2
			if chunk > len(body) {
				chunk = len(body)
			}
			fu := []byte{(nal[0] & 0xE0) | nalTypeFUA, typ}
			if len(body) == len(nal)-1 {
				fu[1] |= 0x80 // start
			}
			if chunk == len(body) {
				fu[1] |= 0x40 // end
			}
			fu = append(fu, body[:chunk]...)
			payloads = append(payloads, fu)
			body = body[chunk:]
		}
	}
	flushStap()
	packets := make([][]byte, len(payloads))
	for i, p := range payloads {
		packets[i] = makeRTPPacket(*seq, ts, i == len(payloads)-1, p)
		*seq++
	}
	return packets
}

// feedFixture runs the whole fixture through a depacketizer at 10 fps and
// returns the emitted samples.
func feedFixture(t *testing.T, d *h264Depacketizer) []*VideoSample {
	t.Helper()
	aus := fixtureAccessUnits(t)
	var seq uint16 = 1000
	var samples []*VideoSample
	for i, au := range aus {
		ts := uint32(i * h264ClockRate / 10)
		for _, pkt := range packetizeAU(&seq, ts, au, 1200) {
			if s := d.Feed(pkt, testNow()); s != nil {
				samples = append(samples, s)
			}
		}
	}
	return samples
}
