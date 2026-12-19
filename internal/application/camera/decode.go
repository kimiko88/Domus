package camera

import (
	"bytes"
	"fmt"
	"image"
	"io"
	"os"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

// Pixel decoding. Go's standard library has no H.264 decoder and a pure-Go
// one is not production-viable, so Domus decodes through an external
// ffmpeg binary when one is installed (DOMUS_FFMPEG_PATH or PATH). This is
// declared, never simulated: when ffmpeg is absent, Available() is false
// and LatestFrame reports no frame. Decoding is opt-in
// (DOMUS_NVR_PIXEL_DECODE=1 or LocalNVR.WithPixelDecode) because it costs
// real CPU per camera; its consumer is snapshot/inference, and inference
// itself remains unimplemented.
//
// The decoder keeps only the most recent RGB frame. Input is Annex B on
// ffmpeg's stdin; output is rawvideo rgb24 on stdout, framed by the SPS
// dimensions. A dimension change or ffmpeg exit restarts the process
// (rate-limited); samples dropped while restarting resync at the next
// keyframe, which always carries SPS/PPS.

type DecodedFrame struct {
	Image *image.RGBA
	At    time.Time
}

type pixelDecoder struct {
	path string

	mu        sync.Mutex
	cmd       *exec.Cmd
	stdin     io.WriteCloser
	width     int
	height    int
	lastStart time.Time
	closed    bool

	inbox   chan []byte
	done    chan struct{}
	frameMu sync.RWMutex
	latest  *DecodedFrame

	framesDecoded atomic.Uint64
	droppedWrites atomic.Uint64
	restarts      atomic.Uint64
}

// ffmpegPath resolves the decoder binary: DOMUS_FFMPEG_PATH wins, then PATH.
func ffmpegPath() (string, bool) {
	if p := os.Getenv("DOMUS_FFMPEG_PATH"); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p, true
		}
		return "", false
	}
	p, err := exec.LookPath("ffmpeg")
	return p, err == nil
}

// pixelDecodeStatus reports "enabled", "available" (ffmpeg present but
// decoding not turned on) or "unavailable" (no ffmpeg) for status APIs.
func pixelDecodeStatus(enabled bool) string {
	if _, ok := ffmpegPath(); !ok {
		return "unavailable"
	}
	if enabled {
		return "enabled"
	}
	return "available"
}

func newPixelDecoder() (*pixelDecoder, error) {
	path, ok := ffmpegPath()
	if !ok {
		return nil, fmt.Errorf("camera: pixel decoding unavailable: no ffmpeg binary (set DOMUS_FFMPEG_PATH)")
	}
	d := &pixelDecoder{
		path:  path,
		inbox: make(chan []byte, 16),
		done:  make(chan struct{}),
	}
	go d.writeLoop()
	return d, nil
}

// Write queues one access unit for decoding. It never blocks ingestion:
// a full queue drops the sample (counted) and the decoder resyncs at the
// next keyframe.
func (d *pixelDecoder) Write(sample *VideoSample) {
	if sample.Width <= 0 || sample.Height <= 0 {
		return
	}
	d.mu.Lock()
	needStart := !d.closed && (d.cmd == nil || d.width != sample.Width || d.height != sample.Height)
	d.mu.Unlock()
	if needStart {
		d.start(sample.Width, sample.Height)
	}
	select {
	case d.inbox <- sample.AnnexB():
	default:
		d.droppedWrites.Add(1)
	}
}

func (d *pixelDecoder) start(width, height int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.closed {
		return
	}
	if d.cmd != nil && d.width == width && d.height == height {
		return
	}
	// Rate-limit restarts so a crashing ffmpeg cannot spin.
	if time.Since(d.lastStart) < time.Second && d.cmd != nil {
		return
	}
	d.stopLocked()
	cmd := exec.Command(d.path,
		"-hide_banner", "-loglevel", "error",
		"-f", "h264", "-i", "pipe:0",
		"-an", "-f", "rawvideo", "-pix_fmt", "rgb24", "pipe:1")
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return
	}
	d.cmd, d.stdin = cmd, stdin
	d.width, d.height = width, height
	d.lastStart = time.Now()
	d.restarts.Add(1)
	go d.readLoop(cmd, stdout, width, height)
	go func() { _ = cmd.Wait() }()
}

func (d *pixelDecoder) stopLocked() {
	if d.stdin != nil {
		_ = d.stdin.Close()
		d.stdin = nil
	}
	if d.cmd != nil && d.cmd.Process != nil {
		_ = d.cmd.Process.Kill()
	}
	d.cmd = nil
}

func (d *pixelDecoder) writeLoop() {
	for {
		select {
		case <-d.done:
			return
		case data := <-d.inbox:
			d.mu.Lock()
			stdin := d.stdin
			d.mu.Unlock()
			if stdin == nil {
				d.droppedWrites.Add(1)
				continue
			}
			if _, err := stdin.Write(data); err != nil {
				d.droppedWrites.Add(1)
				d.mu.Lock()
				d.stopLocked() // next Write restarts ffmpeg
				d.mu.Unlock()
			}
		}
	}
}

func (d *pixelDecoder) readLoop(cmd *exec.Cmd, stdout io.Reader, width, height int) {
	frameSize := width * height * 3
	buf := make([]byte, frameSize)
	for {
		if _, err := io.ReadFull(stdout, buf); err != nil {
			return
		}
		img := image.NewRGBA(image.Rect(0, 0, width, height))
		for i := 0; i < width*height; i++ {
			img.Pix[i*4+0] = buf[i*3+0]
			img.Pix[i*4+1] = buf[i*3+1]
			img.Pix[i*4+2] = buf[i*3+2]
			img.Pix[i*4+3] = 0xFF
		}
		d.frameMu.Lock()
		d.latest = &DecodedFrame{Image: img, At: time.Now().UTC()}
		d.frameMu.Unlock()
		d.framesDecoded.Add(1)
	}
}

// LatestFrame returns a copy of the most recent decoded frame.
func (d *pixelDecoder) LatestFrame() (*DecodedFrame, bool) {
	d.frameMu.RLock()
	defer d.frameMu.RUnlock()
	if d.latest == nil {
		return nil, false
	}
	src := d.latest.Image
	img := image.NewRGBA(src.Rect)
	copy(img.Pix, src.Pix)
	return &DecodedFrame{Image: img, At: d.latest.At}, true
}

func (d *pixelDecoder) Close() {
	d.mu.Lock()
	if d.closed {
		d.mu.Unlock()
		return
	}
	d.closed = true
	d.stopLocked()
	d.mu.Unlock()
	close(d.done)
}
