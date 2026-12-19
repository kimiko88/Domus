package camera

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// mediaPipeline is the per-camera fan-out between RTSP ingestion and its
// consumers: H.264 depacketization, MP4/raw segment recording, optional
// pixel decoding and WebRTC subscribers. It survives RTSP reconnects so
// subscribers and the recorder keep their state; Reset() is called when a
// new RTSP session starts (new RTP sequence/timestamp base).
type mediaPipeline struct {
	dep      *h264Depacketizer
	recorder *segmentRecorder
	decoder  *pixelDecoder // nil unless pixel decoding is enabled

	mu   sync.Mutex
	subs map[chan *VideoSample]struct{}

	nonH264Packets  atomic.Uint64
	slowSubDrops    atomic.Uint64
	recorderErrors  atomic.Uint64
	lastSampleAt    atomic.Int64 // unix nano
	videoCodec      atomic.Value // string, from SDP
	hasKeyframeSeen atomic.Bool
}

func newMediaPipeline(recorder *segmentRecorder, decoder *pixelDecoder) *mediaPipeline {
	return &mediaPipeline{
		dep:      newH264Depacketizer(),
		recorder: recorder,
		decoder:  decoder,
		subs:     make(map[chan *VideoSample]struct{}),
	}
}

// onSessionStart seeds parameter sets from SDP and resets RTP assembly
// state for a (re)connected RTSP session.
func (p *mediaPipeline) onSessionStart(tracks []RTSPTrack) {
	p.dep.Reset()
	for _, tr := range tracks {
		if tr.Media == "video" {
			p.videoCodec.Store(tr.Codec)
			if sps, pps := tr.ParameterSets(); len(sps) > 0 {
				p.dep.SeedParameterSets(sps, pps)
			}
		}
	}
	if p.recorder != nil {
		// Timestamp base changed: close the current MP4 segment so the
		// next one starts cleanly at a keyframe.
		p.recorder.RotateMP4()
	}
}

// onPacket is the RTSP ingestion callback. Raw recording keeps every RTP
// packet (forensics/retention); only H.264 video is depacketized into
// samples. Other codecs (e.g. H.265) are counted and declared in stats,
// never silently treated as H.264.
func (p *mediaPipeline) onPacket(track RTSPTrack, payload []byte) {
	if p.recorder != nil {
		if err := p.recorder.Write(track, payload); err != nil {
			p.recorderErrors.Add(1)
		}
	}
	if track.Media != "video" {
		return
	}
	if !strings.EqualFold(track.Codec, "H264") {
		p.nonH264Packets.Add(1)
		return
	}
	sample := p.dep.Feed(payload, time.Now().UTC())
	if sample == nil {
		return
	}
	p.lastSampleAt.Store(sample.ReceivedAt.UnixNano())
	if sample.KeyFrame {
		p.hasKeyframeSeen.Store(true)
	}
	if p.recorder != nil {
		if err := p.recorder.WriteSample(sample); err != nil {
			p.recorderErrors.Add(1)
		}
	}
	if p.decoder != nil {
		p.decoder.Write(sample)
	}
	p.mu.Lock()
	for ch := range p.subs {
		select {
		case ch <- sample:
		default:
			// Slow WebRTC subscriber: drop rather than stall ingestion.
			// The receiver resyncs at the next keyframe.
			p.slowSubDrops.Add(1)
		}
	}
	p.mu.Unlock()
}

// Subscribe registers a sample consumer (WebRTC session). The channel is
// buffered; consumers that fall behind drop samples (counted).
func (p *mediaPipeline) Subscribe() (<-chan *VideoSample, func()) {
	ch := make(chan *VideoSample, 64)
	p.mu.Lock()
	p.subs[ch] = struct{}{}
	p.mu.Unlock()
	return ch, func() {
		p.mu.Lock()
		delete(p.subs, ch)
		p.mu.Unlock()
	}
}

func (p *mediaPipeline) subscriberCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.subs)
}

// readyForWebRTC reports whether a browser could actually receive media:
// H.264 track, parameter sets known, at least one keyframe seen and a
// sample received recently (stream not stalled).
func (p *mediaPipeline) readyForWebRTC() bool {
	codec, _ := p.videoCodec.Load().(string)
	if !strings.EqualFold(codec, "H264") || !p.hasKeyframeSeen.Load() {
		return false
	}
	sps, pps, _, _ := p.dep.ParameterSets()
	if len(sps) == 0 || len(pps) == 0 {
		return false
	}
	last := p.lastSampleAt.Load()
	return last > 0 && time.Since(time.Unix(0, last)) < 10*time.Second
}

func (p *mediaPipeline) stats() MediaStats {
	st := p.dep.Stats()
	if st.Codec == "" {
		if codec, _ := p.videoCodec.Load().(string); codec != "" {
			st.Codec = codec
		}
	}
	return st
}

func (p *mediaPipeline) close() {
	if p.decoder != nil {
		p.decoder.Close()
	}
}
