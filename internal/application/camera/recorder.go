package camera

import (
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// segmentRecorder records one camera to segment files under a per-camera
// directory, with age/size retention shared by both formats:
//
//   - .rtpseg: raw RTP payloads, length-prefixed records (magic "DRTP",
//     unixnano int64, channel uint8, length uint32, crc32 uint32, payload)
//     for retention/forensics and integrity checking.
//   - .mp4: playable fragmented MP4 muxed from depacketized H.264 access
//     units (mp4.go). Written to "<name>.mp4.part" and renamed into place
//     on rotation/close, so a crash never leaves a truncated file that
//     looks like a finished segment; stale .part files are pruned.
type segmentRecorder struct {
	mu          sync.Mutex
	dir         string
	cameraID    string
	maxAge      time.Duration
	maxBytes    int64
	segmentSpan time.Duration
	file        *os.File
	openedAt    time.Time
	bytes       int64
	now         func() time.Time

	// MP4 segment state (nil muxer until the first keyframe with SPS/PPS).
	mp4File     *os.File
	mp4PartPath string
	mp4Mux      *fmp4Muxer
	mp4OpenedAt time.Time
	mp4Pending  *VideoSample // held back until its duration is known
	mp4LastDur  uint32
	mp4Segments int
	mp4Bytes    int64 // finalized MP4 bytes
}

func sanitizeCameraID(id string) string {
	var b strings.Builder
	for _, r := range id {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "camera"
	}
	return b.String()
}

func newSegmentRecorder(baseDir, cameraID string, maxAge time.Duration, maxBytes int64, span time.Duration) (*segmentRecorder, error) {
	if maxAge <= 0 {
		maxAge = 7 * 24 * time.Hour
	}
	if maxBytes <= 0 {
		maxBytes = 1 << 30
	}
	if span <= 0 {
		span = 10 * time.Minute
	}
	dir := filepath.Join(baseDir, sanitizeCameraID(cameraID))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("nvr record: create dir: %w", err)
	}
	r := &segmentRecorder{dir: dir, cameraID: cameraID, maxAge: maxAge, maxBytes: maxBytes, segmentSpan: span, now: time.Now}
	if err := r.pruneLocked(); err != nil {
		return nil, err
	}
	return r, nil
}

func (r *segmentRecorder) Write(track RTSPTrack, payload []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now().UTC()
	if r.file == nil || now.Sub(r.openedAt) >= r.segmentSpan {
		if err := r.rotateLocked(now); err != nil {
			return err
		}
	}
	hdr := make([]byte, 4+8+1+4+4)
	copy(hdr, "DRTP")
	binary.BigEndian.PutUint64(hdr[4:], uint64(now.UnixNano()))
	hdr[12] = byte(track.Channel)
	binary.BigEndian.PutUint32(hdr[13:], uint32(len(payload)))
	binary.BigEndian.PutUint32(hdr[17:], crc32.ChecksumIEEE(payload))
	if _, err := r.file.Write(hdr); err != nil {
		return err
	}
	if _, err := r.file.Write(payload); err != nil {
		return err
	}
	r.bytes += int64(len(hdr) + len(payload))
	return r.pruneLocked()
}

func (r *segmentRecorder) rotateLocked(now time.Time) error {
	if r.file != nil {
		_ = r.file.Sync()
		_ = r.file.Close()
		r.file = nil
	}
	name := now.Format("20060102T150405Z") + ".rtpseg"
	f, err := os.OpenFile(filepath.Join(r.dir, name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return fmt.Errorf("nvr record: open segment: %w", err)
	}
	r.file, r.openedAt = f, now
	return nil
}

func (r *segmentRecorder) pruneLocked() error {
	entries, err := os.ReadDir(r.dir)
	if err != nil {
		return err
	}
	type seg struct {
		path string
		size int64
		mod  time.Time
	}
	var segs []seg
	var total int64
	cutoff := r.now().Add(-r.maxAge)
	current := ""
	if r.file != nil {
		current = r.file.Name()
	}
	if r.mp4File != nil {
		current += "\x00" + r.mp4File.Name()
	}
	isCurrent := func(path string) bool {
		return path == current || strings.HasSuffix(current, "\x00"+path) ||
			strings.HasPrefix(current, path+"\x00")
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !(strings.HasSuffix(name, ".rtpseg") ||
			strings.HasSuffix(name, ".mp4") || strings.HasSuffix(name, ".mp4.part")) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		path := filepath.Join(r.dir, e.Name())
		if !isCurrent(path) && info.ModTime().Before(cutoff) {
			_ = os.Remove(path)
			continue
		}
		segs = append(segs, seg{path, info.Size(), info.ModTime()})
		total += info.Size()
	}
	sort.Slice(segs, func(i, j int) bool { return segs[i].mod.Before(segs[j].mod) })
	for _, s := range segs {
		if total <= r.maxBytes {
			break
		}
		if isCurrent(s.path) {
			continue
		}
		if err := os.Remove(s.path); err == nil {
			total -= s.size
		}
	}
	return nil
}

func (r *segmentRecorder) Bytes() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	total := r.bytes + r.mp4Bytes
	if r.mp4Mux != nil {
		total += r.mp4Mux.bytes
	}
	return total
}

// MP4Segments returns how many MP4 segments this recorder has finalized
// plus the one currently open, if any.
func (r *segmentRecorder) MP4Segments() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	n := r.mp4Segments
	if r.mp4Mux != nil {
		n++
	}
	return n
}

// WriteSample muxes one H.264 access unit into the current MP4 segment.
// A segment only starts at a keyframe with known SPS/PPS; samples before
// that are skipped (the raw .rtpseg still has them). Sample duration is
// derived from the next sample's RTP timestamp, so one sample is held
// back; rotation/close flushes it with the last known duration.
func (r *segmentRecorder) WriteSample(sample *VideoSample) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now().UTC()
	if r.mp4Mux != nil && sample.KeyFrame && now.Sub(r.mp4OpenedAt) >= r.segmentSpan {
		if err := r.finalizeMP4Locked(); err != nil {
			return err
		}
	}
	if r.mp4Mux == nil {
		if !sample.KeyFrame || len(sample.SPS) == 0 || len(sample.PPS) == 0 {
			return nil
		}
		if err := r.openMP4Locked(now, sample); err != nil {
			return err
		}
	}
	if r.mp4Pending != nil {
		delta := int32(sample.RTPTimestamp - r.mp4Pending.RTPTimestamp)
		if delta <= 0 || delta > h264ClockRate*5 {
			// Timestamp discontinuity (reconnect/camera clock reset):
			// finalize this segment and start a new one at the next
			// keyframe instead of writing a bogus duration.
			if err := r.finalizeMP4Locked(); err != nil {
				return err
			}
			return nil
		}
		r.mp4LastDur = uint32(delta)
		if err := r.mp4Mux.WriteSample(r.mp4Pending, r.mp4LastDur); err != nil {
			return err
		}
	}
	r.mp4Pending = sample
	return r.pruneLocked()
}

func (r *segmentRecorder) openMP4Locked(now time.Time, sample *VideoSample) error {
	base := now.Format("20060102T150405Z")
	path := filepath.Join(r.dir, base+".mp4.part")
	// Same-second rotation (reconnect) must not overwrite a finalized
	// segment: pick the first free suffix.
	for i := 1; ; i++ {
		if _, err := os.Stat(strings.TrimSuffix(path, ".part")); os.IsNotExist(err) {
			if _, err := os.Stat(path); os.IsNotExist(err) {
				break
			}
		}
		path = filepath.Join(r.dir, fmt.Sprintf("%s-%d.mp4.part", base, i))
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("nvr record: open mp4 segment: %w", err)
	}
	mux, err := newFMP4Muxer(f, sample.SPS, sample.PPS, sample.Width, sample.Height)
	if err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	r.mp4File, r.mp4PartPath, r.mp4Mux, r.mp4OpenedAt = f, path, mux, now
	r.mp4Pending, r.mp4LastDur = nil, h264ClockRate/30
	return nil
}

// finalizeMP4Locked flushes the held-back sample and fragment, fsyncs and
// renames .mp4.part to .mp4.
func (r *segmentRecorder) finalizeMP4Locked() error {
	if r.mp4Mux == nil {
		return nil
	}
	if r.mp4Pending != nil {
		_ = r.mp4Mux.WriteSample(r.mp4Pending, r.mp4LastDur)
		r.mp4Pending = nil
	}
	flushErr := r.mp4Mux.Flush()
	r.mp4Bytes += r.mp4Mux.bytes
	syncErr := r.mp4File.Sync()
	closeErr := r.mp4File.Close()
	finalPath := strings.TrimSuffix(r.mp4PartPath, ".part")
	renameErr := os.Rename(r.mp4PartPath, finalPath)
	r.mp4File, r.mp4PartPath, r.mp4Mux = nil, "", nil
	if flushErr != nil {
		return flushErr
	}
	if syncErr != nil {
		return syncErr
	}
	if closeErr != nil {
		return closeErr
	}
	if renameErr != nil {
		return renameErr
	}
	r.mp4Segments++
	return nil
}

// RotateMP4 finalizes the current MP4 segment (e.g. on RTSP reconnect).
func (r *segmentRecorder) RotateMP4() {
	r.mu.Lock()
	defer r.mu.Unlock()
	_ = r.finalizeMP4Locked()
}

func (r *segmentRecorder) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	mp4Err := r.finalizeMP4Locked()
	if r.file == nil {
		return mp4Err
	}
	err := r.file.Sync()
	cerr := r.file.Close()
	r.file = nil
	if err != nil {
		return err
	}
	if cerr != nil {
		return cerr
	}
	return mp4Err
}
