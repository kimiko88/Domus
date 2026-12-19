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

// segmentRecorder writes RTP payloads to length-prefixed segment files.
// Format per record: magic "DRTP", unixnano int64, channel uint8,
// length uint32, crc32 uint32, payload. It is a recording container for
// retention/forensics, not a playable MP4; decode/transcode is not claimed.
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
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".rtpseg") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		path := filepath.Join(r.dir, e.Name())
		if path != current && info.ModTime().Before(cutoff) {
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
		if s.path == current {
			continue
		}
		if err := os.Remove(s.path); err == nil {
			total -= s.size
		}
	}
	return nil
}

func (r *segmentRecorder) Bytes() int64 { r.mu.Lock(); defer r.mu.Unlock(); return r.bytes }
func (r *segmentRecorder) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.file == nil {
		return nil
	}
	err := r.file.Sync()
	cerr := r.file.Close()
	r.file = nil
	if err != nil {
		return err
	}
	return cerr
}
