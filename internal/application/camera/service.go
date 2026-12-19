package camera

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/camera"
	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/google/uuid"
)

// ErrNotImplemented is returned by recording/WebRTC/inference operations.
// RTSP ingestion exists (rtsp.go, packet counting only); clip recording,
// WebRTC media and inference do not, so those operations fail closed
// (HTTP 501) instead of returning fabricated SDP, clips or thumbnails.
var ErrNotImplemented = errors.New("camera: not implemented (RTSP ingestion exists, but recording, WebRTC media pipeline and inference runtime are not configured)")

type Repository interface {
	SaveCamera(ctx context.Context, cam *camera.Camera) error
	GetCamera(ctx context.Context, id string) (*camera.Camera, error)
	ListCameras(ctx context.Context) ([]*camera.Camera, error)
	DeleteCamera(ctx context.Context, id string) error
	SaveEvent(ctx context.Context, evt *camera.DetectionEvent) error
	ListEvents(ctx context.Context, cameraID string, limit int) ([]*camera.DetectionEvent, error)
}

type MemoryRepository struct {
	mu      sync.RWMutex
	cameras map[string]*camera.Camera
	events  []*camera.DetectionEvent
}

func NewMemoryRepository() *MemoryRepository {
	return &MemoryRepository{
		cameras: make(map[string]*camera.Camera),
		events:  make([]*camera.DetectionEvent, 0),
	}
}

func (m *MemoryRepository) SaveCamera(ctx context.Context, cam *camera.Camera) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cameras[cam.ID] = cam
	return nil
}

func (m *MemoryRepository) GetCamera(ctx context.Context, id string) (*camera.Camera, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cam, ok := m.cameras[id]
	if !ok {
		return nil, fmt.Errorf("camera not found: %s", id)
	}
	return cam, nil
}

func (m *MemoryRepository) ListCameras(ctx context.Context) ([]*camera.Camera, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := make([]*camera.Camera, 0, len(m.cameras))
	for _, c := range m.cameras {
		list = append(list, c)
	}
	return list, nil
}

func (m *MemoryRepository) DeleteCamera(ctx context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.cameras, id)
	return nil
}

func (m *MemoryRepository) SaveEvent(ctx context.Context, evt *camera.DetectionEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.events = append([]*camera.DetectionEvent{evt}, m.events...)
	if len(m.events) > 100 {
		m.events = m.events[:100]
	}
	return nil
}

func (m *MemoryRepository) ListEvents(ctx context.Context, cameraID string, limit int) ([]*camera.DetectionEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var res []*camera.DetectionEvent
	for _, e := range m.events {
		if cameraID == "" || e.CameraID == cameraID {
			res = append(res, e)
			if limit > 0 && len(res) >= limit {
				break
			}
		}
	}
	return res, nil
}

type Service struct {
	repo Repository
	bus  events.Bus
}

func NewService(repo Repository, bus events.Bus) *Service {
	return &Service{
		repo: repo,
		bus:  bus,
	}
}

func (s *Service) RegisterCamera(ctx context.Context, name, streamURL, snapshotURL string, areaID *string) (*camera.Camera, error) {
	// Record only what was configured: the stream type is derived from the
	// URL scheme and detection stays disabled until an inference runtime
	// exists. Registering a camera does not start ingestion; that is an
	// explicit operator action (POST /cameras/{id}/nvr/start).
	streamType := camera.StreamType("")
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(streamURL)), "rtsp://") {
		streamType = camera.StreamTypeRTSP
	}
	cam := &camera.Camera{
		ID:               "cam_" + uuid.NewString(),
		Name:             name,
		AreaID:           areaID,
		StreamURL:        streamURL,
		SnapshotURL:      snapshotURL,
		StreamType:       streamType,
		DetectionEnabled: false,
		CreatedAt:        time.Now().UTC(),
		UpdatedAt:        time.Now().UTC(),
	}
	if err := s.repo.SaveCamera(ctx, cam); err != nil {
		return nil, err
	}
	return cam, nil
}

func (s *Service) ListCameras(ctx context.Context) ([]*camera.Camera, error) {
	return s.repo.ListCameras(ctx)
}

func (s *Service) GetCamera(ctx context.Context, id string) (*camera.Camera, error) {
	return s.repo.GetCamera(ctx, id)
}

// NegotiateWebRTC fails closed: there is no WebRTC media pipeline (no ICE,
// DTLS or RTP source), so returning an SDP answer would fabricate a stream
// no browser could ever receive.
func (s *Service) NegotiateWebRTC(ctx context.Context, cameraID, offerSDP string) (*camera.WebRTCSession, error) {
	if _, err := s.repo.GetCamera(ctx, cameraID); err != nil {
		return nil, err
	}
	return nil, ErrNotImplemented
}

type FrigatePayload struct {
	Type   string `json:"type"`
	Before struct {
		Camera string  `json:"camera"`
		Label  string  `json:"label"`
		Score  float64 `json:"top_score"`
	} `json:"before"`
	After struct {
		ID       string  `json:"id"`
		Camera   string  `json:"camera"`
		Label    string  `json:"label"`
		TopScore float64 `json:"top_score"`
	} `json:"after"`
}

// HandleFrigateEvent parses Frigate NVR MQTT detection payloads and emits CameraDetected events.
func (s *Service) HandleFrigateEvent(ctx context.Context, raw []byte) (*camera.DetectionEvent, error) {
	var p FrigatePayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, fmt.Errorf("failed to parse frigate payload: %w", err)
	}

	label := p.After.Label
	if label == "" {
		label = p.Before.Label
	}
	camID := p.After.Camera
	if camID == "" {
		camID = p.Before.Camera
	}
	score := p.After.TopScore
	if score == 0 {
		score = p.Before.Score
	}

	if camID == "" || label == "" || math.IsNaN(score) || math.IsInf(score, 0) || score < 0 || score > 1 {
		return nil, fmt.Errorf("camera: invalid frigate detection (camera, label and score in [0,1] are required)")
	}
	// External (Frigate) detection metadata is recorded as-is. Domus does not
	// serve Frigate thumbnails, so no thumbnail URL is invented.
	evt := &camera.DetectionEvent{
		ID:           "det_" + uuid.NewString(),
		CameraID:     camID,
		Label:        label,
		Score:        score,
		ThumbnailURL: "",
		DetectedAt:   time.Now().UTC(),
	}

	if err := s.repo.SaveEvent(ctx, evt); err != nil {
		return nil, err
	}

	if s.bus != nil {
		_ = s.bus.Publish(ctx, events.Event{
			ID:         evt.ID,
			Type:       events.CameraDetected,
			Payload:    evt,
			OccurredAt: time.Now().UTC(),
		})
	}

	return evt, nil
}

func (s *Service) ListEvents(ctx context.Context, cameraID string, limit int) ([]*camera.DetectionEvent, error) {
	return s.repo.ListEvents(ctx, cameraID, limit)
}
