package camera

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestSegmentRecorderRetentionAndSanitize(t *testing.T) {
	dir := t.TempDir()
	r, err := newSegmentRecorder(dir, "../cam/1", time.Hour, 200, time.Minute)
	require.NoError(t, err)
	require.Equal(t, "___cam_1", filepath.Base(r.dir))
	for i := 0; i < 20; i++ {
		require.NoError(t, r.Write(RTSPTrack{Channel: 0}, make([]byte, 50)))
	}
	require.NoError(t, r.Close())
	entries, _ := os.ReadDir(r.dir)
	var total int64
	for _, e := range entries {
		info, _ := e.Info()
		total += info.Size()
		require.Equal(t, os.FileMode(0o600), info.Mode().Perm())
	}
	// Current segment is never pruned mid-write; after close a new
	// recorder prunes by size/age.
	r2, err := newSegmentRecorder(dir, "../cam/1", time.Hour, 200, time.Minute)
	require.NoError(t, err)
	defer r2.Close()
	entries, _ = os.ReadDir(r2.dir)
	total = 0
	for _, e := range entries {
		info, _ := e.Info()
		total += info.Size()
	}
	require.LessOrEqual(t, total, int64(200+71))
}
