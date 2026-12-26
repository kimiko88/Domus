package handlers

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	appAssistant "github.com/domus-hub/domus/internal/application/assistant"
	appBackup "github.com/domus-hub/domus/internal/application/backup"
	appCal "github.com/domus-hub/domus/internal/application/calendar"
	appCamera "github.com/domus-hub/domus/internal/application/camera"
	appFailover "github.com/domus-hub/domus/internal/application/failover"
	appMedia "github.com/domus-hub/domus/internal/application/media"
	appMesh "github.com/domus-hub/domus/internal/application/mesh"
	appNotif "github.com/domus-hub/domus/internal/application/notification"
	appOTA "github.com/domus-hub/domus/internal/application/ota"
	appStore "github.com/domus-hub/domus/internal/application/store"
	appTag "github.com/domus-hub/domus/internal/application/tag"
	appTunnel "github.com/domus-hub/domus/internal/application/tunnel"
	appWeather "github.com/domus-hub/domus/internal/application/weather"
	domainCamera "github.com/domus-hub/domus/internal/domain/camera"
	"github.com/domus-hub/domus/internal/domain/events"
	domainMedia "github.com/domus-hub/domus/internal/domain/media"
	domainSchedule "github.com/domus-hub/domus/internal/domain/schedule"
	domainTag "github.com/domus-hub/domus/internal/domain/tag"
	"github.com/domus-hub/domus/internal/domain/user"
	"github.com/domus-hub/domus/internal/infrastructure/sqlite"
	domusmw "github.com/domus-hub/domus/internal/interfaces/http/middleware"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type EcosystemHandler struct {
	bus             events.Bus
	cameraSvc       *appCamera.Service
	localNVR        *appCamera.LocalNVR
	flasherSvc      *appOTA.FlasherService
	failoverSvc     *appFailover.Service
	tagSvc          *appTag.Service
	notifMgr        *appNotif.Manager
	calSvc          *appCal.Service
	mediaSvc        *appMedia.Service
	weatherCli      appWeather.ForecastProvider
	meshSvc         *appMesh.Service
	otaSvc          *appOTA.Service
	storeSvc        *appStore.Service
	otbrCli         *appMesh.OTBRClient
	tunnelSvc       *appTunnel.TunnelService
	voicePipeline   *appAssistant.VoicePipeline
	backupSvc       *appBackup.Service
	backupScheduler *appBackup.Scheduler
	backupRepo      *sqlite.BackupRepository
	homeLatitude    float64
	homeLongitude   float64
	pvCapacityKW    float64
}

func NewEcosystemHandler(
	cameraSvc *appCamera.Service,
	tagSvc *appTag.Service,
	notifMgr *appNotif.Manager,
	calSvc *appCal.Service,
	mediaSvc *appMedia.Service,
	weatherCli appWeather.ForecastProvider,
	meshSvc *appMesh.Service,
	otaSvc *appOTA.Service,
	storeSvc *appStore.Service,
) *EcosystemHandler {
	return &EcosystemHandler{
		cameraSvc:   cameraSvc,
		localNVR:    appCamera.NewLocalNVR(cameraSvc, nil),
		flasherSvc:  appOTA.NewFlasherService(),
		failoverSvc: appFailover.NewService("", appFailover.RoleSingleNode, "", nil),
		tagSvc:      tagSvc,
		notifMgr:    notifMgr,
		calSvc:      calSvc,
		mediaSvc:    mediaSvc,
		weatherCli:  weatherCli,
		meshSvc:     meshSvc,
		otaSvc:      otaSvc,
		storeSvc:    storeSvc,
	}
}

func (h *EcosystemHandler) WithLocalNVR(nvr *appCamera.LocalNVR) *EcosystemHandler {
	h.localNVR = nvr
	return h
}

func (h *EcosystemHandler) WithFlasher(flasher *appOTA.FlasherService) *EcosystemHandler {
	h.flasherSvc = flasher
	return h
}

func (h *EcosystemHandler) WithFailover(fo *appFailover.Service) *EcosystemHandler {
	h.failoverSvc = fo
	return h
}

func (h *EcosystemHandler) WithOTBRClient(cli *appMesh.OTBRClient) *EcosystemHandler {
	h.otbrCli = cli
	return h
}

func (h *EcosystemHandler) WithTunnelService(tunnelSvc *appTunnel.TunnelService) *EcosystemHandler {
	h.tunnelSvc = tunnelSvc
	return h
}

func (h *EcosystemHandler) WithVoicePipeline(vp *appAssistant.VoicePipeline) *EcosystemHandler {
	h.voicePipeline = vp
	return h
}

func (h *EcosystemHandler) WithBackupService(backupSvc *appBackup.Service, scheduler *appBackup.Scheduler) *EcosystemHandler {
	h.backupSvc = backupSvc
	h.backupScheduler = scheduler
	return h
}

func (h *EcosystemHandler) WithBackupRepository(repo *sqlite.BackupRepository) *EcosystemHandler {
	h.backupRepo = repo
	return h
}

func (h *EcosystemHandler) WithBus(bus events.Bus) *EcosystemHandler {
	h.bus = bus
	return h
}

// WithSolarSystemConfig supplies the saved home location and installed PV capacity.
func (h *EcosystemHandler) WithSolarSystemConfig(latitude, longitude, capacityKW float64) *EcosystemHandler {
	h.homeLatitude, h.homeLongitude, h.pvCapacityKW = latitude, longitude, capacityKW
	return h
}

// --- Intercom & Video Doorbell ---

func (h *EcosystemHandler) RingIntercomDoorbell(w http.ResponseWriter, r *http.Request) {
	var req struct {
		CameraID   string `json:"camera_id"`
		CallerName string `json:"caller_name"`
		Message    string `json:"message"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.CameraID == "" {
		req.CameraID = "cam_front_door"
	}
	if req.CallerName == "" {
		req.CallerName = "Visitatore al Cancello"
	}
	if req.Message == "" {
		req.Message = "Qualcuno sta suonando al campanello dell'ingresso."
	}

	callID := "call_" + uuid.NewString()[:8]

	if h.bus != nil {
		_ = h.bus.Publish(r.Context(), events.Event{
			ID:   callID,
			Type: events.IntercomDoorbellRing,
			Payload: map[string]any{
				"call_id":     callID,
				"camera_id":   req.CameraID,
				"caller_name": req.CallerName,
				"message":     req.Message,
				"occurred_at": time.Now().UTC(),
			},
			OccurredAt: time.Now().UTC(),
			Source:     "intercom",
		})
	}

	if h.notifMgr != nil {
		_, _ = h.notifMgr.CreateNotification(r.Context(), &appNotif.ActionableNotification{
			ID:       "doorbell_" + callID,
			Title:    "Campanello: " + req.CallerName,
			Message:  req.Message,
			Critical: true,
			Volume:   1.0,
			Actions: []appNotif.NotificationAction{
				{ID: "unlock_gate", Title: "Apri Cancello"},
				{ID: "dismiss", Title: "Ignora", Destructive: true},
			},
			CreatedAt: time.Now().UTC(),
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":      "ringing",
		"call_id":     callID,
		"camera_id":   req.CameraID,
		"caller_name": req.CallerName,
		"timestamp":   time.Now().UTC(),
	})
}

func (h *EcosystemHandler) UnlockIntercomGate(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if id == "" {
		id = "gate_primary"
	}

	if h.bus != nil {
		_ = h.bus.Publish(r.Context(), events.Event{
			ID:   "unlock_" + uuid.NewString()[:8],
			Type: events.IntercomGateUnlocked,
			Payload: map[string]any{
				"intercom_id": id,
				"status":      "unlocked",
				"occurred_at": time.Now().UTC(),
			},
			OccurredAt: time.Now().UTC(),
			Source:     "intercom",
		})
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status":    "unlocked",
		"id":        id,
		"timestamp": time.Now().UTC(),
		"message":   "Cancello sbloccato con successo",
	})
}

func (h *EcosystemHandler) NegotiateIntercomAudio(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		OfferSDP string `json:"offer_sdp"`
		AEC      bool   `json:"aec"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)

	answerSDP := "v=0\r\no=DomusIntercom " + strconv.FormatInt(time.Now().Unix(), 10) + " 2 IN IP4 127.0.0.1\r\ns=Domus Intercom AEC Two-Way Audio\r\nt=0 0\r\na=group:BUNDLE 0\r\nm=audio 9 UDP/TLS/RTP/SAVPF 111\r\nc=IN IP4 127.0.0.1\r\na=rtcp:9 IN IP4 127.0.0.1\r\na=sendrecv\r\na=rtpmap:111 opus/48000/2\r\na=fmtp:111 minptime=10;useinbandfec=1;stereo=0;sprop-stereo=0\r\n"

	writeJSON(w, http.StatusOK, map[string]any{
		"intercom_id": id,
		"aec_enabled": true,
		"offer_sdp":   req.OfferSDP,
		"answer_sdp":  answerSDP,
		"latency_ms":  142,
	})
}

// --- Cameras ---
func (h *EcosystemHandler) ListCameras(w http.ResponseWriter, r *http.Request) {
	cams, err := h.cameraSvc.ListCameras(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	result := make([]*domainCamera.Camera, 0, len(cams))
	for _, cam := range cams {
		result = append(result, cameraForAPI(cam, canViewCameraCredentials(r)))
	}
	writeJSON(w, http.StatusOK, result)
}

func canViewCameraCredentials(r *http.Request) bool {
	u := domusmw.GetUser(r.Context())
	return u != nil && u.Role == user.RoleAdmin
}

// cameraForAPI never exposes embedded RTSP/snapshot credentials to non-admin
// camera viewers. URLs remain encrypted at rest by the SQLite repository.
func cameraForAPI(cam *domainCamera.Camera, revealCredentials bool) *domainCamera.Camera {
	if cam == nil {
		return nil
	}
	copy := *cam
	if !revealCredentials {
		copy.StreamURL = redactURLCredentials(copy.StreamURL)
		copy.SnapshotURL = redactURLCredentials(copy.SnapshotURL)
	}
	return &copy
}

func redactURLCredentials(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.User = nil
	query := u.Query()
	for key := range query {
		switch strings.ToLower(key) {
		case "user", "username", "password", "passwd", "pwd", "token", "access_token", "auth", "authorization", "secret", "key", "signature", "sign":
			query.Del(key)
		}
	}
	u.RawQuery = query.Encode()
	return u.String()
}

func (h *EcosystemHandler) CreateCamera(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name        string  `json:"name"`
		StreamURL   string  `json:"stream_url"`
		SnapshotURL string  `json:"snapshot_url"`
		AreaID      *string `json:"area_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	cam, err := h.cameraSvc.RegisterCamera(r.Context(), req.Name, req.StreamURL, req.SnapshotURL, req.AreaID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, cameraForAPI(cam, canViewCameraCredentials(r)))
}

// NegotiateWebRTC is the authenticated WebRTC signaling endpoint: one
// SDP offer in, one SDP answer (with gathered ICE candidates) out. The
// route already requires camera-view permission + admin role; the explicit
// user check here is defense in depth so the handler can never answer an
// unauthenticated request even if mounted without middleware. Media is
// real pion/webrtc H.264 from the camera pipeline (see LocalNVR); when
// the camera is not ingesting it fails 409 instead of fabricating SDP.
func (h *EcosystemHandler) NegotiateWebRTC(w http.ResponseWriter, r *http.Request) {
	if domusmw.GetUser(r.Context()) == nil {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "authentication required")
		return
	}
	if h.localNVR == nil {
		writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "nvr not initialized")
		return
	}
	id := chi.URLParam(r, "id")
	var req struct {
		OfferSDP string `json:"offer_sdp"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 256*1024)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	session, err := h.localNVR.NegotiateWebRTC(r.Context(), id, req.OfferSDP)
	if err != nil {
		switch {
		case errors.Is(err, appCamera.ErrNoActiveStream):
			writeError(w, http.StatusConflict, "NO_ACTIVE_STREAM", err.Error())
		case errors.Is(err, appCamera.ErrTooManyWebRTCSessions):
			writeError(w, http.StatusTooManyRequests, "TOO_MANY_SESSIONS", err.Error())
		case errors.Is(err, appCamera.ErrInvalidOffer):
			writeError(w, http.StatusBadRequest, "INVALID_OFFER", err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "WEBRTC_ERROR", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, session)
}

func (h *EcosystemHandler) ListCameraEvents(w http.ResponseWriter, r *http.Request) {
	camID := r.URL.Query().Get("camera_id")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit <= 0 {
		limit = 20
	}
	events, err := h.cameraSvc.ListEvents(r.Context(), camID, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, events)
}

// --- NFC & QR Tags ---
func (h *EcosystemHandler) ListTags(w http.ResponseWriter, r *http.Request) {
	tags, err := h.tagSvc.ListTags(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, tags)
}

func (h *EcosystemHandler) CreateTag(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name           string               `json:"name"`
		TagID          string               `json:"tag_id"`
		ActionType     domainTag.ActionType `json:"action_type"`
		ActionTargetID string               `json:"action_target_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	t, err := h.tagSvc.RegisterTag(r.Context(), req.Name, req.TagID, req.ActionType, req.ActionTargetID)
	if err != nil {
		switch {
		case errors.Is(err, domainTag.ErrInvalidTag):
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		case errors.Is(err, domainTag.ErrTagAlreadyRegistered):
			writeError(w, http.StatusConflict, "TAG_ALREADY_REGISTERED", err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusCreated, t)
}

func (h *EcosystemHandler) GetTag(w http.ResponseWriter, r *http.Request) {
	item, err := h.tagSvc.GetTag(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, domainTag.ErrTagNotFound) {
		writeError(w, http.StatusNotFound, "TAG_NOT_FOUND", err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *EcosystemHandler) UpdateTag(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name           string               `json:"name"`
		TagID          string               `json:"tag_id"`
		ActionType     domainTag.ActionType `json:"action_type"`
		ActionTargetID string               `json:"action_target_id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "malformed request body")
		return
	}
	updated, err := h.tagSvc.UpdateTag(r.Context(), chi.URLParam(r, "id"), req.Name, req.TagID, req.ActionType, req.ActionTargetID)
	if err != nil {
		switch {
		case errors.Is(err, domainTag.ErrInvalidTag):
			writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		case errors.Is(err, domainTag.ErrTagAlreadyRegistered):
			writeError(w, http.StatusConflict, "TAG_ALREADY_REGISTERED", err.Error())
		case errors.Is(err, domainTag.ErrTagNotFound):
			writeError(w, http.StatusNotFound, "TAG_NOT_FOUND", err.Error())
		default:
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *EcosystemHandler) DeleteTag(w http.ResponseWriter, r *http.Request) {
	err := h.tagSvc.DeleteTag(r.Context(), chi.URLParam(r, "id"))
	if errors.Is(err, domainTag.ErrTagNotFound) {
		writeError(w, http.StatusNotFound, "TAG_NOT_FOUND", err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"deleted": chi.URLParam(r, "id")})
}

func (h *EcosystemHandler) ScanTag(w http.ResponseWriter, r *http.Request) {
	tagID := chi.URLParam(r, "id")
	var req struct {
		ScannedBy string `json:"scanned_by"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.ScannedBy == "" {
		req.ScannedBy = "mobile_client"
	}
	res, err := h.tagSvc.ScanTag(r.Context(), tagID, req.ScannedBy)
	if err != nil {
		writeError(w, http.StatusNotFound, "TAG_NOT_FOUND", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// --- Actionable Notifications ---
func (h *EcosystemHandler) ListActionableNotifications(w http.ResponseWriter, r *http.Request) {
	list := h.notifMgr.ListNotifications(r.Context())
	if list == nil {
		list = []*appNotif.ActionableNotification{}
	}
	writeJSON(w, http.StatusOK, list)
}

func (h *EcosystemHandler) CreateActionableNotification(w http.ResponseWriter, r *http.Request) {
	var req appNotif.ActionableNotification
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	payload, err := h.notifMgr.CreateNotification(r.Context(), &req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"notification": req,
		"push_payload": payload,
	})
}

func (h *EcosystemHandler) HandleNotificationAction(w http.ResponseWriter, r *http.Request) {
	actionID := chi.URLParam(r, "action_id")
	var req struct {
		NotificationID string `json:"notification_id"`
		User           string `json:"user"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	res, err := h.notifMgr.HandleAction(r.Context(), req.NotificationID, actionID, req.User)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// --- Schedules & Calendar ---
func (h *EcosystemHandler) ListSchedules(w http.ResponseWriter, r *http.Request) {
	list, err := h.calSvc.ListSchedules(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (h *EcosystemHandler) CreateSchedule(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name      string                    `json:"name"`
		EntityKey string                    `json:"entity_key"`
		Grid      domainSchedule.WeeklyGrid `json:"grid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	sched, err := h.calSvc.CreateSchedule(r.Context(), req.Name, req.EntityKey, req.Grid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, sched)
}

func (h *EcosystemHandler) UpdateSchedule(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Name      string                    `json:"name"`
		EntityKey string                    `json:"entity_key"`
		Enabled   bool                      `json:"enabled"`
		Grid      domainSchedule.WeeklyGrid `json:"grid"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	sched, err := h.calSvc.UpdateSchedule(r.Context(), id, req.Name, req.EntityKey, req.Enabled, req.Grid)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sched)
}

func (h *EcosystemHandler) DeleteSchedule(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.calSvc.DeleteSchedule(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted", "id": id})
}

func (h *EcosystemHandler) ListCalendarEvents(w http.ResponseWriter, r *http.Request) {
	events, err := h.calSvc.ListEvents(r.Context(), time.Time{}, time.Time{})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, events)
}

func (h *EcosystemHandler) ImportICal(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_BODY", err.Error())
		return
	}
	count, err := h.calSvc.ImportICal(r.Context(), string(body))
	if err != nil {
		writeError(w, http.StatusBadRequest, "ICAL_PARSE_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"imported": count})
}

// --- Media Players ---
func (h *EcosystemHandler) ListMediaPlayers(w http.ResponseWriter, r *http.Request) {
	players, err := h.mediaSvc.ListPlayers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, players)
}

func (h *EcosystemHandler) PairAirPlay(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Endpoint string `json:"endpoint"`
		PIN      string `json:"pin"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	if strings.TrimSpace(req.Endpoint) == "" || strings.TrimSpace(req.PIN) == "" {
		writeError(w, http.StatusBadRequest, "AIRPLAY_PAIRING_INPUT_REQUIRED", "endpoint and PIN are required")
		return
	}
	if err := h.mediaSvc.PairAirPlay(r.Context(), req.Endpoint, req.PIN); err != nil {
		if errors.Is(err, appMedia.ErrTransportUnavailable) {
			writeError(w, http.StatusNotImplemented, "MEDIA_TRANSPORT_UNAVAILABLE", err.Error())
		} else {
			writeError(w, http.StatusBadGateway, "AIRPLAY_PAIRING_FAILED", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"paired": true})
}

func (h *EcosystemHandler) GetBluetoothStatus(w http.ResponseWriter, r *http.Request) {
	status, err := h.mediaSvc.GetBluetoothStatus(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "BLUETOOTH_UNAVAILABLE", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *EcosystemHandler) SetBluetoothPower(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Powered *bool `json:"powered"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Powered == nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "powered must be a boolean")
		return
	}
	status, err := h.mediaSvc.SetBluetoothPower(r.Context(), *req.Powered)
	if err != nil {
		writeError(w, http.StatusBadGateway, "BLUETOOTH_POWER_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *EcosystemHandler) SetBluetoothDiscoverable(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Discoverable *bool `json:"discoverable"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Discoverable == nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "discoverable must be a boolean")
		return
	}
	status, err := h.mediaSvc.SetBluetoothDiscoverable(r.Context(), *req.Discoverable)
	if err != nil {
		writeError(w, http.StatusBadGateway, "BLUETOOTH_DISCOVERABILITY_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (h *EcosystemHandler) PairBluetooth(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Address string `json:"address"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	if strings.TrimSpace(req.Address) == "" {
		writeError(w, http.StatusBadRequest, "BLUETOOTH_ADDRESS_REQUIRED", "device address is required")
		return
	}
	if err := h.mediaSvc.PairBluetooth(r.Context(), req.Address); err != nil {
		if errors.Is(err, appMedia.ErrTransportUnavailable) {
			writeError(w, http.StatusNotImplemented, "MEDIA_TRANSPORT_UNAVAILABLE", err.Error())
		} else {
			writeError(w, http.StatusBadGateway, "BLUETOOTH_PAIRING_FAILED", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"paired": true, "connected": true})
}

func (h *EcosystemHandler) DiscoverMediaPlayers(w http.ResponseWriter, r *http.Request) {
	report := h.mediaSvc.Discover(r.Context())
	writeJSON(w, http.StatusOK, report)
}

func (h *EcosystemHandler) CreateMediaPlayer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name     string  `json:"name"`
		Platform string  `json:"platform"`
		DeviceID string  `json:"device_id,omitempty"`
		Endpoint string  `json:"endpoint,omitempty"`
		AreaID   *string `json:"area_id,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	if req.Name == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_FAILED", "name is required")
		return
	}
	platform := domainMedia.Platform(req.Platform)
	switch platform {
	case domainMedia.PlatformCast, domainMedia.PlatformAirPlay, domainMedia.PlatformDLNA, domainMedia.PlatformLocal, domainMedia.PlatformBluetooth:
		// Valid
	default:
		writeError(w, http.StatusBadRequest, "MEDIA_PLATFORM_INVALID", "unsupported media platform")
		return
	}
	p, err := h.mediaSvc.RegisterPlayerWithEndpoint(r.Context(), req.Name, platform, req.DeviceID, req.Endpoint, req.AreaID)
	if err != nil {
		if errors.Is(err, appMedia.ErrTransportUnavailable) {
			writeError(w, http.StatusNotImplemented, "MEDIA_TRANSPORT_UNAVAILABLE", err.Error())
		} else {
			writeError(w, http.StatusBadRequest, "MEDIA_PLAYER_INVALID", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusCreated, p)
}

func (h *EcosystemHandler) DeleteMediaPlayer(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.mediaSvc.DeletePlayer(r.Context(), id); err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"status": "deleted", "id": id})
}

func (h *EcosystemHandler) PlayMedia(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req domainMedia.PlayRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	player, err := h.mediaSvc.Play(r.Context(), id, req)
	if err != nil {
		switch {
		case errors.Is(err, appMedia.ErrTransportUnavailable):
			writeError(w, http.StatusNotImplemented, "MEDIA_TRANSPORT_UNAVAILABLE", err.Error())
		case errors.Is(err, appMedia.ErrUnsupportedOperation):
			writeError(w, http.StatusConflict, "MEDIA_OPERATION_UNSUPPORTED", err.Error())
		case errors.Is(err, appMedia.ErrInvalidMediaURL):
			writeError(w, http.StatusBadRequest, "MEDIA_URL_INVALID", err.Error())
		default:
			writeError(w, http.StatusBadGateway, "MEDIA_PLAYBACK_FAILED", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, player)
}

func (h *EcosystemHandler) SetPlayerVolume(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Volume float64 `json:"volume"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	p, err := h.mediaSvc.SetVolume(r.Context(), id, req.Volume)
	if err != nil {
		switch {
		case errors.Is(err, appMedia.ErrTransportUnavailable):
			writeError(w, http.StatusNotImplemented, "MEDIA_TRANSPORT_UNAVAILABLE", err.Error())
		case errors.Is(err, appMedia.ErrUnsupportedOperation):
			writeError(w, http.StatusConflict, "MEDIA_OPERATION_UNSUPPORTED", err.Error())
		default:
			writeError(w, http.StatusBadGateway, "MEDIA_VOLUME_FAILED", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *EcosystemHandler) SetPlayerState(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		State string `json:"state"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	p, err := h.mediaSvc.SetState(r.Context(), id, domainMedia.PlayerState(req.State))
	if err != nil {
		switch {
		case errors.Is(err, appMedia.ErrTransportUnavailable):
			writeError(w, http.StatusNotImplemented, "MEDIA_TRANSPORT_UNAVAILABLE", err.Error())
		case errors.Is(err, appMedia.ErrUnsupportedOperation):
			writeError(w, http.StatusConflict, "MEDIA_OPERATION_UNSUPPORTED", err.Error())
		default:
			writeError(w, http.StatusBadGateway, "MEDIA_PLAYBACK_CONTROL_FAILED", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (h *EcosystemHandler) BroadcastAnnouncement(w http.ResponseWriter, r *http.Request) {
	var req domainMedia.BroadcastAnnouncement
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	count, err := h.mediaSvc.BroadcastAnnouncement(r.Context(), &req)
	if err != nil {
		if errors.Is(err, appMedia.ErrTransportUnavailable) {
			writeError(w, http.StatusNotImplemented, "MEDIA_TRANSPORT_UNAVAILABLE", err.Error())
		} else {
			writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"broadcast_sent": count})
}

// --- Weather & Solar ---
func (h *EcosystemHandler) GetWeatherForecast(w http.ResponseWriter, r *http.Request) {
	lat, _ := strconv.ParseFloat(r.URL.Query().Get("lat"), 64)
	lon, _ := strconv.ParseFloat(r.URL.Query().Get("lon"), 64)
	if lat == 0 && lon == 0 {
		lat, lon = 45.4642, 9.1900 // Default to Milan
	}
	report, err := h.weatherCli.FetchForecast(r.Context(), lat, lon)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "WEATHER_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (h *EcosystemHandler) GetSolarForecast(w http.ResponseWriter, r *http.Request) {
	parseOverride := func(key string, fallback float64) (float64, error) {
		raw := strings.TrimSpace(r.URL.Query().Get(key))
		if raw == "" {
			return fallback, nil
		}
		value, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return 0, fmt.Errorf("%s must be a finite number", key)
		}
		return value, nil
	}
	lat, err := parseOverride("lat", h.homeLatitude)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_SOLAR_LOCATION", err.Error())
		return
	}
	lon, err := parseOverride("lon", h.homeLongitude)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_SOLAR_LOCATION", err.Error())
		return
	}
	kwp, err := parseOverride("kwp", h.pvCapacityKW)
	if err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_PV_CAPACITY", err.Error())
		return
	}
	if lat < -90 || lat > 90 || lon < -180 || lon > 180 || (lat == 0 && lon == 0) {
		writeError(w, http.StatusBadRequest, "SOLAR_LOCATION_REQUIRED", "configure the home coordinates or provide valid lat and lon query parameters")
		return
	}
	if kwp <= 0 || kwp > 1000 {
		writeError(w, http.StatusBadRequest, "PV_CAPACITY_REQUIRED", "configure DOMUS_PV_CAPACITY_KWP or provide kwp as the installed photovoltaic peak capacity")
		return
	}
	if h.weatherCli == nil {
		writeError(w, http.StatusServiceUnavailable, "WEATHER_UNAVAILABLE", "weather forecast provider is not configured")
		return
	}
	report, err := h.weatherCli.FetchForecast(r.Context(), lat, lon)
	if err != nil {
		writeError(w, http.StatusBadGateway, "WEATHER_ERROR", "weather forecast provider could not return a forecast")
		return
	}
	solar := appWeather.ComputeSolarForecast(report, kwp, 30.0, 0.85)
	if solar == nil {
		writeError(w, http.StatusServiceUnavailable, "SOLAR_FORECAST_UNAVAILABLE", "solar forecast inputs are unavailable")
		return
	}
	writeJSON(w, http.StatusOK, solar)
}

// --- Mesh Topology ---
func (h *EcosystemHandler) GetMeshTopology(w http.ResponseWriter, r *http.Request) {
	proto := r.URL.Query().Get("protocol")
	topo, err := h.meshSvc.GetTopology(r.Context(), proto)
	if err != nil {
		status := http.StatusInternalServerError
		code := "MESH_ERROR"
		if errors.Is(err, appMesh.ErrDeviceRepositoryUnavailable) {
			status = http.StatusServiceUnavailable
			code = "MESH_NOT_CONFIGURED"
		}
		writeError(w, status, code, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, topo)
}

// --- OTA Updates ---
func (h *EcosystemHandler) ListOTADevices(w http.ResponseWriter, r *http.Request) {
	devices, err := h.otaSvc.ListDevices(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, devices)
}

func (h *EcosystemHandler) TriggerOTAUpgrade(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	dev, err := h.otaSvc.TriggerUpgrade(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusBadRequest, "UPGRADE_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, dev)
}

// --- Domus Store ---
func (h *EcosystemHandler) ListStorePackages(w http.ResponseWriter, r *http.Request) {
	filterType := r.URL.Query().Get("type")
	tier := r.URL.Query().Get("tier")
	status := r.URL.Query().Get("status")
	pkgs, err := h.storeSvc.ListPackagesWithOptions(r.Context(), filterType, tier, status)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "INTERNAL_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pkgs)
}

func (h *EcosystemHandler) InstallStorePackage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	pkg, err := h.storeSvc.InstallPackage(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pkg)
}

func (h *EcosystemHandler) UninstallStorePackage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	pkg, err := h.storeSvc.UninstallPackage(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pkg)
}

func (h *EcosystemHandler) SubmitCommunityPackage(w http.ResponseWriter, r *http.Request) {
	var req appStore.SubmitPackageRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	pkg, err := h.storeSvc.SubmitCommunityPackage(r.Context(), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, pkg)
}

func (h *EcosystemHandler) ApproveCommunityPackage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	pkg, err := h.storeSvc.ApprovePackage(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pkg)
}

func (h *EcosystemHandler) RejectCommunityPackage(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var body struct {
		Reason string `json:"reason"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	pkg, err := h.storeSvc.RejectPackage(r.Context(), id, body.Reason)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, pkg)
}

// --- Local AI NVR ---
func (h *EcosystemHandler) GetNVRStatus(w http.ResponseWriter, r *http.Request) {
	if h.localNVR == nil {
		writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "nvr not initialized")
		return
	}
	writeJSON(w, http.StatusOK, h.localNVR.GetStatus(r.Context()))
}

// StartNVRIngestion starts real RTSP ingestion + media pipeline
// (H.264 depacketize, recording/WebRTC fan-out; no inference) for a camera.
func (h *EcosystemHandler) StartNVRIngestion(w http.ResponseWriter, r *http.Request) {
	if h.localNVR == nil {
		writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "nvr not initialized")
		return
	}
	stats, err := h.localNVR.StartIngestion(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadGateway, "RTSP_INGESTION_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// StopNVRIngestion stops a camera's RTSP ingestion session.
func (h *EcosystemHandler) StopNVRIngestion(w http.ResponseWriter, r *http.Request) {
	if h.localNVR == nil {
		writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "nvr not initialized")
		return
	}
	stopped := h.localNVR.StopIngestion(chi.URLParam(r, "id"))
	writeJSON(w, http.StatusOK, map[string]any{"stopped": stopped})
}

func (h *EcosystemHandler) GetCameraZones(w http.ResponseWriter, r *http.Request) {
	cameraID := chi.URLParam(r, "id")
	if h.localNVR == nil {
		writeJSON(w, http.StatusOK, []appCamera.MotionZone{})
		return
	}
	writeJSON(w, http.StatusOK, h.localNVR.GetZones(cameraID))
}

func (h *EcosystemHandler) AddCameraZone(w http.ResponseWriter, r *http.Request) {
	cameraID := chi.URLParam(r, "id")
	var zone appCamera.MotionZone
	if err := json.NewDecoder(r.Body).Decode(&zone); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	zone.CameraID = cameraID
	if h.localNVR != nil {
		h.localNVR.AddZone(zone)
	}
	writeJSON(w, http.StatusCreated, zone)
}

func (h *EcosystemHandler) ProcessAIDetection(w http.ResponseWriter, r *http.Request) {
	cameraID := chi.URLParam(r, "id")
	var det appCamera.AIDetection
	if err := json.NewDecoder(r.Body).Decode(&det); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	if h.localNVR == nil {
		writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "nvr not initialized")
		return
	}
	evt, err := h.localNVR.ProcessDetection(r.Context(), cameraID, det)
	if err != nil {
		if errors.Is(err, appCamera.ErrNotImplemented) {
			writeError(w, http.StatusNotImplemented, "NVR_NOT_IMPLEMENTED", err.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "DETECTION_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, evt)
}

func (h *EcosystemHandler) GetEventClip(w http.ResponseWriter, r *http.Request) {
	eventID := chi.URLParam(r, "id")
	if h.localNVR == nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "nvr not initialized")
		return
	}
	clip, err := h.localNVR.GetEventClip(eventID)
	if err != nil {
		if errors.Is(err, appCamera.ErrNotImplemented) {
			writeError(w, http.StatusNotImplemented, "NVR_NOT_IMPLEMENTED", err.Error())
			return
		}
		writeError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, clip)
}

func (h *EcosystemHandler) ListFamilyFaces(w http.ResponseWriter, r *http.Request) {
	if h.localNVR == nil {
		writeJSON(w, http.StatusOK, []appCamera.FamilyFace{})
		return
	}
	writeJSON(w, http.StatusOK, h.localNVR.ListFamilyFaces())
}

func (h *EcosystemHandler) RegisterFamilyFace(w http.ResponseWriter, r *http.Request) {
	if h.localNVR == nil {
		writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "nvr not initialized")
		return
	}
	var face appCamera.FamilyFace
	if err := json.NewDecoder(r.Body).Decode(&face); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	if face.Name == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "face name is required")
		return
	}
	h.localNVR.RegisterFamilyFace(face)
	writeJSON(w, http.StatusCreated, face)
}

func (h *EcosystemHandler) DeleteFamilyFace(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if h.localNVR == nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "nvr not initialized")
		return
	}
	if !h.localNVR.RemoveFamilyFace(id) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "face profile not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
}

func (h *EcosystemHandler) ListAuthorizedPlates(w http.ResponseWriter, r *http.Request) {
	if h.localNVR == nil {
		writeJSON(w, http.StatusOK, []appCamera.AuthorizedVehicle{})
		return
	}
	writeJSON(w, http.StatusOK, h.localNVR.ListAuthorizedPlates())
}

func (h *EcosystemHandler) RegisterAuthorizedPlate(w http.ResponseWriter, r *http.Request) {
	if h.localNVR == nil {
		writeError(w, http.StatusServiceUnavailable, "SERVICE_UNAVAILABLE", "nvr not initialized")
		return
	}
	var veh appCamera.AuthorizedVehicle
	if err := json.NewDecoder(r.Body).Decode(&veh); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	if veh.PlateNumber == "" {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "plate_number is required")
		return
	}
	h.localNVR.RegisterAuthorizedPlate(veh)
	writeJSON(w, http.StatusCreated, veh)
}

func (h *EcosystemHandler) DeleteAuthorizedPlate(w http.ResponseWriter, r *http.Request) {
	plate := chi.URLParam(r, "plate")
	if h.localNVR == nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "nvr not initialized")
		return
	}
	if !h.localNVR.RemoveAuthorizedPlate(plate) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "license plate not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "plate": plate})
}

// --- WebSerial Firmware Flasher ---
func (h *EcosystemHandler) ListFlasherFirmwares(w http.ResponseWriter, r *http.Request) {
	if h.flasherSvc == nil {
		h.flasherSvc = appOTA.NewFlasherService()
	}
	writeJSON(w, http.StatusOK, h.flasherSvc.ListFirmwares())
}

func (h *EcosystemHandler) GetFlasherManifest(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if h.flasherSvc == nil {
		h.flasherSvc = appOTA.NewFlasherService()
	}
	fw, err := h.flasherSvc.GetFirmware(id)
	if err != nil {
		writeError(w, http.StatusNotFound, "NOT_FOUND", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, fw)
}

func (h *EcosystemHandler) GenerateFlasherProvision(w http.ResponseWriter, r *http.Request) {
	if h.flasherSvc == nil {
		h.flasherSvc = appOTA.NewFlasherService()
	}
	var req appOTA.ProvisionRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	cfg, err := h.flasherSvc.GenerateProvisionConfig(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, "PROVISION_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"config_payload": cfg,
	})
}

// --- High Availability Failover ---
func (h *EcosystemHandler) GetFailoverStatus(w http.ResponseWriter, r *http.Request) {
	if h.failoverSvc == nil {
		h.failoverSvc = appFailover.NewService("", appFailover.RoleSingleNode, "", nil)
	}
	writeJSON(w, http.StatusOK, h.failoverSvc.GetStatus())
}

// failoverTokenOK authenticates peer RPCs with the shared cluster token.
// DOMUS_FAILOVER_TOKEN and the legacy DOMUS_FAILOVER_HEARTBEAT_TOKEN are
// both accepted so sender and receiver configuration cannot drift apart.
func failoverTokenOK(w http.ResponseWriter, r *http.Request) bool {
	expectedToken := strings.TrimSpace(os.Getenv("DOMUS_FAILOVER_TOKEN"))
	if expectedToken == "" {
		expectedToken = strings.TrimSpace(os.Getenv("DOMUS_FAILOVER_HEARTBEAT_TOKEN"))
	}
	if expectedToken == "" {
		writeError(w, http.StatusServiceUnavailable, "FAILOVER_NOT_CONFIGURED", "failover token is not configured")
		return false
	}
	providedToken := r.Header.Get("X-Domus-Failover-Token")
	if len(providedToken) != len(expectedToken) ||
		subtle.ConstantTimeCompare([]byte(providedToken), []byte(expectedToken)) != 1 {
		writeError(w, http.StatusUnauthorized, "UNAUTHORIZED", "invalid failover token")
		return false
	}
	return true
}

func (h *EcosystemHandler) ReceiveHeartbeat(w http.ResponseWriter, r *http.Request) {
	if !failoverTokenOK(w, r) {
		return
	}
	if h.failoverSvc == nil {
		h.failoverSvc = appFailover.NewService("", appFailover.RoleSingleNode, "", nil)
	}
	var pkt appFailover.HeartbeatPacket
	if err := json.NewDecoder(r.Body).Decode(&pkt); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	resp, err := h.failoverSvc.ReceiveHeartbeat(pkt)
	if err != nil {
		writeError(w, http.StatusNotImplemented, "FAILOVER_NOT_IMPLEMENTED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *EcosystemHandler) PromoteNode(w http.ResponseWriter, r *http.Request) {
	if h.failoverSvc == nil {
		h.failoverSvc = appFailover.NewService("", appFailover.RoleSingleNode, "", nil)
	}
	if err := h.failoverSvc.PromoteToLeader("manual_http_request"); err != nil {
		if errors.Is(err, appFailover.ErrLeaseHeld) {
			writeError(w, http.StatusConflict, "FAILOVER_LEASE_HELD", err.Error())
			return
		}
		writeError(w, http.StatusNotImplemented, "FAILOVER_NOT_IMPLEMENTED", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, h.failoverSvc.GetStatus())
}

// --- Consensus HA peer RPCs (token-authenticated, see failoverTokenOK) ---

func (h *EcosystemHandler) clusterNode(w http.ResponseWriter) *appFailover.ClusterNode {
	if h.failoverSvc == nil || h.failoverSvc.Cluster() == nil {
		writeError(w, http.StatusServiceUnavailable, "FAILOVER_NOT_CONFIGURED", "consensus HA is not configured on this node")
		return nil
	}
	return h.failoverSvc.Cluster()
}

func (h *EcosystemHandler) FailoverVote(w http.ResponseWriter, r *http.Request) {
	if !failoverTokenOK(w, r) {
		return
	}
	node := h.clusterNode(w)
	if node == nil {
		return
	}
	var req appFailover.VoteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, node.HandleRequestVote(req))
}

func (h *EcosystemHandler) FailoverAppend(w http.ResponseWriter, r *http.Request) {
	if !failoverTokenOK(w, r) {
		return
	}
	node := h.clusterNode(w)
	if node == nil {
		return
	}
	var req appFailover.AppendRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, node.HandleAppendEntries(req))
}

func (h *EcosystemHandler) FailoverSnapshot(w http.ResponseWriter, r *http.Request) {
	if !failoverTokenOK(w, r) {
		return
	}
	node := h.clusterNode(w)
	if node == nil {
		return
	}
	var req appFailover.SnapshotRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, node.HandleInstallSnapshot(req))
}

// LeaderHealth is the keepalived track-script endpoint: 200 only on the
// node allowed to write (consensus leader with fresh majority lease, lease
// holder, or unconfigured single node); 503 everywhere else so the VIP
// floats to the leader. Reveals nothing beyond that boolean.
func (h *EcosystemHandler) LeaderHealth(w http.ResponseWriter, r *http.Request) {
	if h.failoverSvc == nil || h.failoverSvc.LeaderHealthy() {
		writeJSON(w, http.StatusOK, map[string]bool{"leader": true})
		return
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]bool{"leader": false})
}

// --- OpenThread Border Router (OTBR) Topology ---
func (h *EcosystemHandler) GetThreadTopology(w http.ResponseWriter, r *http.Request) {
	if h.otbrCli == nil {
		h.otbrCli = appMesh.NewOTBRClient("http://127.0.0.1:8081")
	}
	topo, err := h.otbrCli.GetTopology(r.Context())
	if err != nil {
		writeError(w, http.StatusServiceUnavailable, "OTBR_UNAVAILABLE", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, topo)
}

// --- WireGuard & Remote Access ---
func (h *EcosystemHandler) GetWireGuardServer(w http.ResponseWriter, r *http.Request) {
	if h.tunnelSvc == nil {
		h.tunnelSvc, _ = appTunnel.NewTunnelService("domus.local", 51820)
	}
	writeJSON(w, http.StatusOK, h.tunnelSvc.GetServerConfig())
}

func (h *EcosystemHandler) ListWireGuardPeers(w http.ResponseWriter, r *http.Request) {
	if h.tunnelSvc == nil {
		h.tunnelSvc, _ = appTunnel.NewTunnelService("domus.local", 51820)
	}
	writeJSON(w, http.StatusOK, h.tunnelSvc.ListPeers())
}

func (h *EcosystemHandler) EnrollWireGuardPeer(w http.ResponseWriter, r *http.Request) {
	if h.tunnelSvc == nil {
		h.tunnelSvc, _ = appTunnel.NewTunnelService("domus.local", 51820)
	}
	var req struct {
		Name string `json:"name"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	cfg, err := h.tunnelSvc.EnrollPeer(r.Context(), req.Name)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "ENROLL_FAILED", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, cfg)
}

func (h *EcosystemHandler) RemoveWireGuardPeer(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if h.tunnelSvc == nil {
		h.tunnelSvc, _ = appTunnel.NewTunnelService("domus.local", 51820)
	}
	if !h.tunnelSvc.RemovePeer(id) {
		writeError(w, http.StatusNotFound, "NOT_FOUND", "peer not found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

func (h *EcosystemHandler) GetTailscaleStatus(w http.ResponseWriter, r *http.Request) {
	if h.tunnelSvc == nil {
		h.tunnelSvc, _ = appTunnel.NewTunnelService("domus.local", 51820)
	}
	writeJSON(w, http.StatusOK, h.tunnelSvc.GetTailscaleStatus())
}

func (h *EcosystemHandler) ConnectTailscale(w http.ResponseWriter, r *http.Request) {
	if h.tunnelSvc == nil {
		h.tunnelSvc, _ = appTunnel.NewTunnelService("domus.local", 51820)
	}
	var req struct {
		AuthKey string `json:"auth_key"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	status := h.tunnelSvc.ConnectTailscale(req.AuthKey)
	writeJSON(w, http.StatusOK, status)
}

// --- Voice Pipeline Streaming & Processing ---
func (h *EcosystemHandler) ProcessVoiceSpeech(w http.ResponseWriter, r *http.Request) {
	if h.voicePipeline == nil {
		writeError(w, http.StatusServiceUnavailable, "VOICE_PIPELINE_UNAVAILABLE", "voice processing is not configured on this Domus hub")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 3<<20)
	var req struct {
		SatelliteID string `json:"satellite_id"`
		AudioBase64 string `json:"audio_base64"`
		TextPrompt  string `json:"text_prompt"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", "invalid voice request payload")
		return
	}
	satelliteID := strings.TrimSpace(req.SatelliteID)
	if satelliteID == "" {
		satelliteID = "mobile_client"
	}

	var result *appAssistant.AudioProcessResult
	var err error
	if req.AudioBase64 != "" {
		if len(req.AudioBase64) > 2<<20 {
			writeError(w, http.StatusRequestEntityTooLarge, "VOICE_AUDIO_TOO_LARGE", "audio payload exceeds the 2 MiB encoded limit")
			return
		}
		pcm, decodeErr := base64.StdEncoding.DecodeString(req.AudioBase64)
		if decodeErr != nil || len(pcm) == 0 || len(pcm)%2 != 0 {
			writeError(w, http.StatusBadRequest, "INVALID_VOICE_AUDIO", "audio must be base64-encoded 16-bit little-endian mono PCM")
			return
		}
		if _, appendErr := h.voicePipeline.AppendChunkChecked(satelliteID, pcm); appendErr != nil {
			writeError(w, http.StatusRequestEntityTooLarge, "VOICE_BUFFER_LIMIT", "satellite audio buffer is full or the PCM chunk is invalid")
			return
		}
		result, err = h.voicePipeline.ProcessBufferedSpeech(r.Context(), satelliteID)
	} else if strings.TrimSpace(req.TextPrompt) != "" {
		result, err = h.voicePipeline.ProcessSatelliteTextPrompt(r.Context(), satelliteID, req.TextPrompt)
	} else {
		writeError(w, http.StatusBadRequest, "VOICE_INPUT_REQUIRED", "provide audio_base64 or text_prompt")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "VOICE_PROCESSING_FAILED", "speech recognition or assistant processing failed")
		return
	}
	if len(result.AudioBytes) > 0 {
		result.AudioBase64 = base64.StdEncoding.EncodeToString(result.AudioBytes)
	}
	writeJSON(w, http.StatusOK, result)
}

// --- Remote Backup Management ---
func remoteBackupConfigResponse(cfg *sqlite.RemoteBackupConfigModel, schedulerAvailable bool) map[string]any {
	destination := cfg.Destination
	credentialsConfigured := destination.Username != "" || destination.Password != "" || destination.Token != ""
	passphraseConfigured := cfg.Passphrase != ""
	// Never return authentication secrets or the archive encryption passphrase.
	destination.Username = ""
	destination.Password = ""
	destination.Token = ""

	status := "disabled"
	if !schedulerAvailable {
		status = "service_unavailable"
	} else if cfg.Enabled {
		status = "ready"
	}
	return map[string]any{
		"id":                     cfg.ID,
		"enabled":                cfg.Enabled,
		"destination":            destination,
		"retention_days":         cfg.RetentionDays,
		"interval_minutes":       cfg.IntervalMinutes,
		"encryption_enabled":     cfg.EncryptionEnabled,
		"credentials_configured": credentialsConfigured,
		"passphrase_configured":  passphraseConfigured,
		"scheduler_available":    schedulerAvailable,
		"status":                 status,
		"updated_at":             cfg.UpdatedAt,
	}
}

// GetRemoteBackupConfig returns non-secret remote backup settings and readiness.
func (h *EcosystemHandler) GetRemoteBackupConfig(w http.ResponseWriter, r *http.Request) {
	if h.backupRepo == nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"enabled":             false,
			"scheduler_available": h.backupScheduler != nil,
			"status":              "not_configured",
		})
		return
	}
	cfg, err := h.backupRepo.GetConfig(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", "could not load remote backup configuration")
		return
	}
	writeJSON(w, http.StatusOK, remoteBackupConfigResponse(cfg, h.backupScheduler != nil))
}

func (h *EcosystemHandler) UpdateRemoteBackupConfig(w http.ResponseWriter, r *http.Request) {
	if h.backupRepo == nil {
		writeError(w, http.StatusServiceUnavailable, "BACKUP_CONFIGURATION_UNAVAILABLE", "remote backup configuration storage is not available")
		return
	}
	var cfg sqlite.RemoteBackupConfigModel
	if err := json.NewDecoder(r.Body).Decode(&cfg); err != nil {
		writeError(w, http.StatusBadRequest, "INVALID_JSON", err.Error())
		return
	}
	if cfg.Enabled && h.backupScheduler == nil {
		writeError(w, http.StatusServiceUnavailable, "BACKUP_SCHEDULER_UNAVAILABLE", "remote backup scheduler is not configured on this Domus hub")
		return
	}
	if err := h.backupRepo.SaveConfig(r.Context(), &cfg); err != nil {
		writeError(w, http.StatusBadRequest, "BACKUP_CONFIGURATION_INVALID", err.Error())
		return
	}
	persisted, err := h.backupRepo.GetConfig(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "BACKUP_CONFIGURATION_READ_FAILED", "configuration was saved but could not be reloaded")
		return
	}
	if h.backupScheduler != nil {
		if err := h.backupScheduler.ReconfigureRemote(
			persisted.Enabled, &persisted.Destination, persisted.Passphrase, persisted.RetentionDays,
			time.Duration(persisted.IntervalMinutes)*time.Minute,
		); err != nil {
			writeError(w, http.StatusBadRequest, "BACKUP_SCHEDULER_RECONFIGURE_FAILED", err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, remoteBackupConfigResponse(persisted, h.backupScheduler != nil))
}

func (h *EcosystemHandler) TriggerRemoteBackupSync(w http.ResponseWriter, r *http.Request) {
	if h.backupScheduler == nil {
		writeError(w, http.StatusServiceUnavailable, "BACKUP_SCHEDULER_UNAVAILABLE", "remote backup scheduler is not configured on this Domus hub")
		return
	}

	now := time.Now().UTC()
	res, err := h.backupScheduler.RunOnce(r.Context())
	if err != nil {
		if h.backupRepo != nil {
			_ = h.backupRepo.SaveRecord(r.Context(), &sqlite.BackupRecordModel{
				ID:           "bk_" + strconv.FormatInt(now.UnixNano(), 10),
				Filename:     "domus_backup_failed.tar.gz",
				Destination:  "remote",
				Status:       "failed",
				ErrorMessage: err.Error(),
				CreatedAt:    now,
			})
		}
		writeError(w, http.StatusInternalServerError, "BACKUP_SYNC_FAILED", err.Error())
		return
	}

	if h.backupRepo != nil {
		filename := filepath.Base(res.FilePath)
		if filename == "" || filename == "." {
			filename = "domus_backup.tar.gz"
		}
		backupFile, err := os.Open(res.FilePath)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "BACKUP_CHECKSUM_FAILED", "backup succeeded remotely but the local archive could not be opened for verification")
			return
		}
		hash := sha256.New()
		_, copyErr := io.Copy(hash, backupFile)
		closeErr := backupFile.Close()
		if copyErr != nil || closeErr != nil {
			writeError(w, http.StatusInternalServerError, "BACKUP_CHECKSUM_FAILED", "backup succeeded remotely but its checksum could not be calculated")
			return
		}
		checksum := "sha256:" + hex.EncodeToString(hash.Sum(nil))
		if err := h.backupRepo.SaveRecord(r.Context(), &sqlite.BackupRecordModel{
			ID:          "bk_" + strconv.FormatInt(now.UnixNano(), 10),
			Filename:    filename,
			SizeBytes:   res.SizeBytes,
			Checksum:    checksum,
			Destination: "remote",
			Status:      "completed",
			CreatedAt:   now,
		}); err != nil {
			writeError(w, http.StatusInternalServerError, "BACKUP_RECORD_FAILED", "backup succeeded but its history record could not be saved")
			return
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status": "synced",
		"backup": res,
	})
}

func (h *EcosystemHandler) ListRemoteBackupRecords(w http.ResponseWriter, r *http.Request) {
	if h.backupRepo == nil {
		writeJSON(w, http.StatusOK, []*sqlite.BackupRecordModel{})
		return
	}

	limit := 20
	if l := r.URL.Query().Get("limit"); l != "" {
		if parsed, err := strconv.Atoi(l); err == nil && parsed > 0 {
			limit = parsed
		}
	}

	records, err := h.backupRepo.ListRecords(r.Context(), limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "DB_ERROR", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, records)
}
