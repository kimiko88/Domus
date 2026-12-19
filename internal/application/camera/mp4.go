package camera

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// Fragmented MP4 (ISO-BMFF) muxer for H.264 samples depacketized from
// RTSP. Layout: ftyp + moov (avc1/avcC, empty sample tables, mvex/trex)
// followed by moof+mdat fragments, one fragment per GOP or ~2 s of video,
// whichever comes first. Segments are playable by ffprobe/ffmpeg, VLC and
// browser MSE while still being written.
//
// Declared limit: decode time == presentation time (no composition
// offsets). Cameras sending B-frames get correct samples in decode order
// but presentation may judder; IP cameras overwhelmingly send no B-frames
// on their RTSP profiles.

type mp4Sample struct {
	data     []byte // AVCC format: 4-byte length-prefixed NAL units
	keyFrame bool
	duration uint32 // in 90 kHz ticks
}

type fmp4Muxer struct {
	w          io.Writer
	width      int
	height     int
	seq        uint32 // moof sequence number
	decodeTime uint64 // ticks, next fragment base
	pending    []mp4Sample
	pendingDur uint64
	bytes      int64
	samples    uint64
	fragments  uint64
}

const (
	mp4FragmentMaxTicks   = 2 * h264ClockRate
	mp4FragmentMaxSamples = 120
)

func newFMP4Muxer(w io.Writer, sps, pps []byte, width, height int) (*fmp4Muxer, error) {
	if len(sps) < 4 || len(pps) == 0 {
		return nil, errors.New("mp4: SPS/PPS required to write avcC")
	}
	if width <= 0 || height <= 0 {
		if info, err := parseSPS(sps); err == nil {
			width, height = info.Width, info.Height
		} else {
			return nil, fmt.Errorf("mp4: unknown dimensions: %w", err)
		}
	}
	m := &fmp4Muxer{w: w, width: width, height: height, seq: 1}
	if err := m.writeBox("ftyp", func(b *boxWriter) {
		b.fourcc("isom")
		b.u32(0x200) // minor version
		b.fourcc("isom")
		b.fourcc("iso6")
		b.fourcc("avc1")
		b.fourcc("mp41")
	}); err != nil {
		return nil, err
	}
	if err := m.writeBox("moov", func(b *boxWriter) {
		b.box("mvhd", func(b *boxWriter) {
			b.u32(0) // version/flags
			b.u32(0) // creation (unknown; segment filename carries time)
			b.u32(0) // modification
			b.u32(1000)
			b.u32(0)          // duration: unknown for fragmented/streaming
			b.u32(0x00010000) // rate 1.0
			b.u16(0x0100)     // volume 1.0
			b.u16(0)
			b.u32(0)
			b.u32(0)
			for _, v := range []uint32{0x00010000, 0, 0, 0, 0x00010000, 0, 0, 0, 0x40000000} {
				b.u32(v)
			}
			for i := 0; i < 6; i++ {
				b.u32(0)
			}
			b.u32(2) // next track id
		})
		b.box("trak", func(b *boxWriter) {
			b.box("tkhd", func(b *boxWriter) {
				b.u32(0x000007) // version 0, flags enabled|in_movie|in_preview
				b.u32(0)
				b.u32(0)
				b.u32(1) // track id
				b.u32(0)
				b.u32(0) // duration unknown (fragmented)
				b.u32(0)
				b.u32(0)
				b.u16(0) // layer
				b.u16(0) // alternate group
				b.u16(0) // volume (video)
				b.u16(0)
				for _, v := range []uint32{0x00010000, 0, 0, 0, 0x00010000, 0, 0, 0, 0x40000000} {
					b.u32(v)
				}
				b.u32(uint32(width) << 16)
				b.u32(uint32(height) << 16)
			})
			b.box("mdia", func(b *boxWriter) {
				b.box("mdhd", func(b *boxWriter) {
					b.u32(0)
					b.u32(0)
					b.u32(0)
					b.u32(h264ClockRate)
					b.u32(0)      // duration unknown (fragmented)
					b.u16(0x55c4) // language "und"
					b.u16(0)
				})
				b.box("hdlr", func(b *boxWriter) {
					b.u32(0)
					b.u32(0)
					b.fourcc("vide")
					b.u32(0)
					b.u32(0)
					b.u32(0)
					b.bytes([]byte("Domus Video\x00"))
				})
				b.box("minf", func(b *boxWriter) {
					b.box("vmhd", func(b *boxWriter) {
						b.u32(1) // version/flags
						b.u16(0)
						b.u16(0)
						b.u16(0)
						b.u16(0)
					})
					b.box("dinf", func(b *boxWriter) {
						b.box("dref", func(b *boxWriter) {
							b.u32(0)
							b.u32(1)
							b.box("url ", func(b *boxWriter) { b.u32(1) }) // self-contained
						})
					})
					b.box("stbl", func(b *boxWriter) {
						b.box("stsd", func(b *boxWriter) {
							b.u32(0)
							b.u32(1)
							b.box("avc1", func(b *boxWriter) {
								for i := 0; i < 6; i++ {
									b.u8(0)
								}
								b.u16(1) // data reference index
								b.u16(0)
								b.u16(0)
								for i := 0; i < 3; i++ {
									b.u32(0)
								}
								b.u16(uint16(width))
								b.u16(uint16(height))
								b.u32(0x00480000) // 72 dpi horizontal
								b.u32(0x00480000) // 72 dpi vertical
								b.u32(0)
								b.u16(1) // frame count
								for i := 0; i < 32; i++ {
									b.u8(0) // compressor name
								}
								b.u16(0x0018) // depth
								b.u16(0xFFFF) // pre-defined -1
								b.box("avcC", func(b *boxWriter) {
									b.u8(1) // configuration version
									b.u8(sps[1])
									b.u8(sps[2])
									b.u8(sps[3])
									b.u8(0xFF) // reserved + lengthSizeMinusOne=3
									b.u8(0xE1) // reserved + num SPS=1
									b.u16(uint16(len(sps)))
									b.bytes(sps)
									b.u8(1) // num PPS
									b.u16(uint16(len(pps)))
									b.bytes(pps)
								})
							})
						})
						for _, empty := range []string{"stts", "stsc", "stsz", "stco"} {
							b.box(empty, func(b *boxWriter) {
								b.u32(0)
								if empty == "stsz" {
									b.u32(0) // sample size (0 = per-sample)
								}
								b.u32(0) // entry count
							})
						}
					})
				})
			})
		})
		b.box("mvex", func(b *boxWriter) {
			b.box("trex", func(b *boxWriter) {
				b.u32(0)
				b.u32(1) // track id
				b.u32(1) // default sample description index
				b.u32(0) // default sample duration
				b.u32(0) // default sample size
				b.u32(0) // default sample flags
			})
		})
	}); err != nil {
		return nil, err
	}
	return m, nil
}

// WriteSample buffers one access unit; a fragment is flushed at the next
// keyframe or when ~2 s / 120 samples are buffered.
func (m *fmp4Muxer) WriteSample(sample *VideoSample, durationTicks uint32) error {
	if durationTicks == 0 {
		durationTicks = h264ClockRate / 30
	}
	if sample.KeyFrame && len(m.pending) > 0 {
		if err := m.Flush(); err != nil {
			return err
		}
	}
	var data []byte
	for _, nal := range sample.NALs {
		var lenBuf [4]byte
		binary.BigEndian.PutUint32(lenBuf[:], uint32(len(nal)))
		data = append(data, lenBuf[:]...)
		data = append(data, nal...)
	}
	m.pending = append(m.pending, mp4Sample{data: data, keyFrame: sample.KeyFrame, duration: durationTicks})
	m.pendingDur += uint64(durationTicks)
	m.samples++
	if m.pendingDur >= mp4FragmentMaxTicks || len(m.pending) >= mp4FragmentMaxSamples {
		return m.Flush()
	}
	return nil
}

// Flush writes buffered samples as one moof+mdat fragment.
func (m *fmp4Muxer) Flush() error {
	if len(m.pending) == 0 {
		return nil
	}
	pending := m.pending
	m.pending = nil
	baseDecode := m.decodeTime
	var fragDur uint64
	for _, s := range pending {
		fragDur += uint64(s.duration)
	}
	m.decodeTime += fragDur

	// Build moof first with a placeholder data-offset, measure it, then
	// rebuild with the real offset (moof size + mdat header).
	buildMoof := func(dataOffset uint32) []byte {
		var buf []byte
		bw := &boxWriter{buf: &buf}
		bw.box("moof", func(b *boxWriter) {
			b.box("mfhd", func(b *boxWriter) {
				b.u32(0)
				b.u32(m.seq)
			})
			b.box("traf", func(b *boxWriter) {
				b.box("tfhd", func(b *boxWriter) {
					b.u32(0x020000) // default-base-is-moof
					b.u32(1)        // track id
				})
				b.box("tfdt", func(b *boxWriter) {
					b.u32(0x01000000) // version 1: 64-bit decode time
					b.u64(baseDecode)
				})
				b.box("trun", func(b *boxWriter) {
					// version 0; data-offset + duration + size + flags
					b.u32(0x000701)
					b.u32(uint32(len(pending)))
					b.u32(dataOffset)
					for _, s := range pending {
						b.u32(s.duration)
						b.u32(uint32(len(s.data)))
						if s.keyFrame {
							b.u32(0x02000000) // depends_on=2, sync sample
						} else {
							b.u32(0x01010000) // depends_on=1, non-sync
						}
					}
				})
			})
		})
		return buf
	}
	moof := buildMoof(0)
	moof = buildMoof(uint32(len(moof) + 8))
	if _, err := m.w.Write(moof); err != nil {
		return err
	}
	m.bytes += int64(len(moof))

	var mdatSize uint64 = 8
	for _, s := range pending {
		mdatSize += uint64(len(s.data))
	}
	var hdr [8]byte
	binary.BigEndian.PutUint32(hdr[0:], uint32(mdatSize))
	copy(hdr[4:], "mdat")
	if _, err := m.w.Write(hdr[:]); err != nil {
		return err
	}
	m.bytes += 8
	for _, s := range pending {
		if _, err := m.w.Write(s.data); err != nil {
			return err
		}
		m.bytes += int64(len(s.data))
	}
	m.seq++
	m.fragments++
	m.pendingDur = 0
	return nil
}

func (m *fmp4Muxer) writeBox(name string, fill func(*boxWriter)) error {
	var buf []byte
	bw := &boxWriter{buf: &buf}
	bw.box(name, fill)
	if _, err := m.w.Write(buf); err != nil {
		return err
	}
	m.bytes += int64(len(buf))
	return nil
}

// boxWriter builds ISO-BMFF boxes in memory.
type boxWriter struct{ buf *[]byte }

func (b *boxWriter) box(name string, fill func(*boxWriter)) {
	start := len(*b.buf)
	*b.buf = append(*b.buf, 0, 0, 0, 0)
	*b.buf = append(*b.buf, name...)
	fill(b)
	binary.BigEndian.PutUint32((*b.buf)[start:], uint32(len(*b.buf)-start))
}
func (b *boxWriter) u8(v byte)    { *b.buf = append(*b.buf, v) }
func (b *boxWriter) u16(v uint16) { *b.buf = binary.BigEndian.AppendUint16(*b.buf, v) }
func (b *boxWriter) u32(v uint32) { *b.buf = binary.BigEndian.AppendUint32(*b.buf, v) }
func (b *boxWriter) u64(v uint64) { *b.buf = binary.BigEndian.AppendUint64(*b.buf, v) }
func (b *boxWriter) fourcc(s string) {
	*b.buf = append(*b.buf, s...)
}
func (b *boxWriter) bytes(p []byte) { *b.buf = append(*b.buf, p...) }

// mp4Probe is a minimal box walker used by tests (and available for
// segment integrity checks): top-level boxes, fragment count, total
// sample duration from trun entries, avc1 dimensions.
type mp4Probe struct {
	Boxes         []string
	Fragments     int
	Samples       int
	DurationTicks uint64
	Width, Height int
	HasAVCC       bool
}

func probeMP4(data []byte) (*mp4Probe, error) {
	p := &mp4Probe{}
	var walk func(buf []byte, depth int) error
	walk = func(buf []byte, depth int) error {
		for len(buf) >= 8 {
			size := int(binary.BigEndian.Uint32(buf))
			name := string(buf[4:8])
			if size < 8 || size > len(buf) {
				return fmt.Errorf("mp4 probe: invalid box %q size %d", name, size)
			}
			body := buf[8:size]
			if depth == 0 {
				p.Boxes = append(p.Boxes, name)
				if name == "moof" {
					p.Fragments++
				}
			}
			switch name {
			case "moov", "trak", "mdia", "minf", "stbl", "mvex", "moof", "traf", "dinf":
				if err := walk(body, depth+1); err != nil {
					return err
				}
			case "stsd":
				if len(body) > 8 {
					if err := walk(body[8:], depth+1); err != nil {
						return err
					}
				}
			case "avc1":
				if len(body) >= 36 {
					p.Width = int(binary.BigEndian.Uint16(body[24:]))
					p.Height = int(binary.BigEndian.Uint16(body[26:]))
					if err := walk(body[78:], depth+1); err != nil {
						return err
					}
				}
			case "avcC":
				p.HasAVCC = len(body) > 7
			case "trun":
				if len(body) < 8 {
					return errors.New("mp4 probe: short trun")
				}
				flags := binary.BigEndian.Uint32(body) & 0xFFFFFF
				count := int(binary.BigEndian.Uint32(body[4:]))
				off := 8
				if flags&0x1 != 0 {
					off += 4
				}
				if flags&0x4 != 0 {
					off += 4
				}
				p.Samples += count
				for i := 0; i < count; i++ {
					if flags&0x100 != 0 {
						if off+4 > len(body) {
							return errors.New("mp4 probe: truncated trun")
						}
						p.DurationTicks += uint64(binary.BigEndian.Uint32(body[off:]))
						off += 4
					}
					if flags&0x200 != 0 {
						off += 4
					}
					if flags&0x400 != 0 {
						off += 4
					}
					if flags&0x800 != 0 {
						off += 4
					}
				}
			}
			buf = buf[size:]
		}
		if len(buf) != 0 {
			return fmt.Errorf("mp4 probe: %d trailing bytes", len(buf))
		}
		return nil
	}
	if err := walk(data, 0); err != nil {
		return nil, err
	}
	return p, nil
}
