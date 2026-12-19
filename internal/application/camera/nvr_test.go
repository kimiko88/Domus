package camera

import (
	"context"
	"testing"

	"github.com/domus-hub/domus/internal/domain/events"
)

type mockCameraBus struct {
	published []events.Event
}

func (m *mockCameraBus) Publish(ctx context.Context, evt events.Event) error {
	m.published = append(m.published, evt)
	return nil
}
func (m *mockCameraBus) Subscribe(t events.EventType, h events.Handler) func() { return func() {} }
func (m *mockCameraBus) SubscribeAll(h events.Handler) func()                  { return func() {} }
func (m *mockCameraBus) Close() error                                          { return nil }

func TestLocalNVR_StatusAndDetection(t *testing.T) {
	repo := NewMemoryRepository()
	bus := &mockCameraBus{}
	svc := NewService(repo, bus)
	nvr := NewLocalNVR(svc, bus)

	ctx := context.Background()
	cam, err := svc.RegisterCamera(ctx, "Ingresso Principale", "rtsp://192.168.1.50/live", "", nil)
	if err != nil {
		t.Fatalf("RegisterCamera failed: %v", err)
	}

	// 1. Check NVR Status
	status := nvr.GetStatus(ctx)
	if status.TotalCameras != 1 {
		t.Errorf("expected 1 camera in NVR status, got %d", status.TotalCameras)
	}

	// 2. Add Motion Zone
	zone := MotionZone{
		CameraID:    cam.ID,
		Name:        "Portone",
		Sensitivity: 90,
		Labels:      []string{"person", "package"},
		Enabled:     true,
	}
	nvr.AddZone(zone)

	zones := nvr.GetZones(cam.ID)
	if len(zones) != 1 || zones[0].Name != "Portone" {
		t.Errorf("expected Portone zone, got %+v", zones)
	}

	// 3. Detection/clip operations fail closed: RTSP ingestion exists but
	// recording/inference do not, so nothing may be fabricated.
	det := AIDetection{Label: "person", Confidence: 0.94, Zone: "Portone"}
	evt, err := nvr.ProcessDetection(ctx, cam.ID, det)
	if err == nil || evt != nil {
		t.Fatalf("ProcessDetection must fail closed, got evt=%+v err=%v", evt, err)
	}
	clip, err := nvr.GetEventClip("evt_anything")
	if err == nil || clip != nil {
		t.Fatalf("GetEventClip must fail closed, got clip=%+v err=%v", clip, err)
	}
	if status.Enabled || status.State != "idle" || status.Reason == "" {
		t.Fatalf("NVR status must report idle (no ingestion running) with a reason: %+v", status)
	}
	if len(bus.published) != 0 {
		t.Fatalf("fail-closed detection must not publish events, got %d", len(bus.published))
	}
	// No invented default zone for an unconfigured camera.
	if zones := nvr.GetZones("cam_unconfigured"); len(zones) != 0 {
		t.Fatalf("expected no invented default zone, got %+v", zones)
	}
}

func TestLocalNVR_FaceRecognitionAndALPR(t *testing.T) {
	repo := NewMemoryRepository()
	bus := &mockCameraBus{}
	svc := NewService(repo, bus)
	nvr := NewLocalNVR(svc, bus)
	ctx := context.Background()

	cam, err := svc.RegisterCamera(ctx, "Cancello Carrabile", "rtsp://192.168.1.51/live", "", nil)
	if err != nil {
		t.Fatalf("RegisterCamera failed: %v", err)
	}

	// 1. Enroll Family Member Face
	marcoEmbedding := []float32{0.5, 0.5, 0.5, 0.5}
	nvr.RegisterFamilyFace(FamilyFace{
		ID:        "face_marco",
		Name:      "Marco Rossi",
		Embedding: marcoEmbedding,
	})

	// Match positive: identical or close embedding
	matchedName, score := nvr.MatchFace([]float32{0.51, 0.49, 0.50, 0.50})
	if matchedName != "Marco Rossi" || score < 0.65 {
		t.Errorf("expected Marco Rossi with score >= 0.65, got name=%s, score=%f", matchedName, score)
	}

	// Match negative: orthogonal embedding
	unmatchedName, unmatchScore := nvr.MatchFace([]float32{-0.5, -0.5, 0.5, 0.5})
	if unmatchedName != "" {
		t.Errorf("expected no face match, got %s (score=%f)", unmatchedName, unmatchScore)
	}

	// 2. Enroll Authorized License Plate
	nvr.RegisterAuthorizedPlate(AuthorizedVehicle{
		PlateNumber:  "ab 123 cd", // lower case and spaces
		OwnerName:    "Marco Rossi",
		AutoOpenGate: true,
	})

	// Plate match with whitespace/case tolerance
	veh, ok := nvr.MatchPlate("AB123CD")
	if !ok || veh.OwnerName != "Marco Rossi" {
		t.Errorf("expected authorized plate match for AB123CD, got ok=%v, veh=%+v", ok, veh)
	}

	// Unknown plate
	_, unknownOk := nvr.MatchPlate("ZZ999ZZ")
	if unknownOk {
		t.Errorf("expected unknown plate to return false")
	}

	// Face/plate matching helpers are real, but detection ingestion itself
	// fails closed until a stream/inference pipeline exists.
	if _, err := nvr.ProcessDetection(ctx, cam.ID, AIDetection{Label: "vehicle", Confidence: 0.98, Embedding: marcoEmbedding, LicensePlate: "ab123cd"}); err == nil {
		t.Fatal("ProcessDetection must fail closed")
	}
}

func TestLocalNVR_ManualFaceProfileDoesNotInventBiometricEmbedding(t *testing.T) {
	svc := NewService(NewMemoryRepository(), nil)
	nvr := NewLocalNVR(svc, nil)

	nvr.RegisterFamilyFace(FamilyFace{
		ID:   "manual-profile",
		Name: "Manual Profile",
	})

	faces := nvr.ListFamilyFaces()
	if len(faces) != 1 {
		t.Fatalf("expected one manual profile, got %d", len(faces))
	}
	if len(faces[0].Embedding) != 0 {
		t.Fatalf("manual profile must not receive a fabricated embedding: %v", faces[0].Embedding)
	}

	name, score := nvr.MatchFace([]float32{0.5, 0.5, 0.5, 0.5})
	if name != "" || score != 0 {
		t.Fatalf("manual profile without embedding must not match a face: name=%q score=%v", name, score)
	}
}

func TestLocalNVR_StatusDoesNotInventLiveCameraMetrics(t *testing.T) {
	repo := NewMemoryRepository()
	svc := NewService(repo, nil)
	ctx := context.Background()
	_, err := svc.RegisterCamera(ctx, "Front Door", "rtsp://192.0.2.10/live", "", nil)
	if err != nil {
		t.Fatal(err)
	}

	status := NewLocalNVR(svc, nil).GetStatus(ctx)
	if status.TotalCameras != 1 {
		t.Fatalf("expected one configured camera, got %d", status.TotalCameras)
	}
	if status.ActiveStreams != 0 || status.DetectionFPS != 0 || status.AverageLatencyMs != 0 {
		t.Fatalf("unavailable live metrics must not be fabricated: %+v", status)
	}
	if status.Cameras[0].StreamStatus != "idle" {
		t.Fatalf("expected idle stream status while ingestion is not started, got %q", status.Cameras[0].StreamStatus)
	}
}
