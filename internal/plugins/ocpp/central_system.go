package ocpp

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

const (
	DefaultHeartbeatInterval = 60 * time.Second
	DefaultCallTimeout       = 12 * time.Second
)

// CentralSystem is an authenticated OCPP 1.6J central system for a Domus hub.
// The endpoint uses HTTP Basic Auth with the charge point ID as username and
// a dedicated shared secret as password. Use TLS on networks you do not trust.
type CentralSystem struct {
	controller  *Controller
	password    string
	allowed     map[string]struct{}
	heartbeat   time.Duration
	callTimeout time.Duration
	upgrader    websocket.Upgrader

	mu        sync.RWMutex
	sessions  map[string]*stationSession
	profileID atomic.Int64
}

type CentralSystemConfig struct {
	Password              string
	AllowedChargePointIDs []string
	HeartbeatInterval     time.Duration
	CallTimeout           time.Duration
}

type stationSession struct {
	id        string
	conn      *websocket.Conn
	writeMu   sync.Mutex
	pendingMu sync.Mutex
	pending   map[string]chan stationResponse
	statusMu  sync.RWMutex
	statuses  map[int]ChargePointStatus
	done      chan struct{}
	closeOnce sync.Once
}

type stationResponse struct {
	payload json.RawMessage
	err     error
}

func NewCentralSystem(controller *Controller, cfg CentralSystemConfig) (*CentralSystem, error) {
	if controller == nil {
		return nil, errors.New("ocpp: controller is required")
	}
	if strings.TrimSpace(cfg.Password) == "" {
		return nil, errors.New("ocpp: a dedicated charge point password is required")
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = DefaultHeartbeatInterval
	}
	if cfg.CallTimeout <= 0 {
		cfg.CallTimeout = DefaultCallTimeout
	}
	allowed := make(map[string]struct{}, len(cfg.AllowedChargePointIDs))
 	for _, id := range cfg.AllowedChargePointIDs {
		id = strings.TrimSpace(id)
		if id != "" {
			allowed[id] = struct{}{}
		}
	}
	if len(allowed) == 0 {
		return nil, errors.New("ocpp: at least one explicitly enrolled charge point ID is required")
	}
	system := &CentralSystem{
		controller: controller,
		password: cfg.Password,
		allowed: allowed,
		heartbeat: cfg.HeartbeatInterval,
		callTimeout: cfg.CallTimeout,
		sessions: make(map[string]*stationSession),
		upgrader: websocket.Upgrader{
			ReadBufferSize: 4096,
			WriteBufferSize: 4096,
			Subprotocols: []string{"ocpp1.6"},
			CheckOrigin: func(r *http.Request) bool {
				// Wallboxes are native clients, not browser origins.
				return r.Header.Get("Origin") == ""
			},
		},
	}
	controller.WithProfileSender(system.SetChargingProfile)
	return system, nil
}

// ServeHTTP accepts a station connection at /{chargePointID}. Configure the
// wallbox URL as ws(s)://<domus-host>:<port>/<chargePointID>.
func (c *CentralSystem) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	stationID := strings.Trim(strings.TrimSpace(r.URL.Path), "/")
	if stationID == "" || strings.Contains(stationID, "/") || len(stationID) > 128 {
		http.Error(w, "charge point ID must be one path segment", http.StatusBadRequest)
		return
	}
	for _, ch := range stationID {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' ||
			ch >= '0' && ch <= '9' || ch == '-' || ch == '_' || ch == '.') {
			http.Error(w, "invalid charge point ID", http.StatusBadRequest)
			return
		}
	}
	username, password, ok := r.BasicAuth()
	if !ok || subtle.ConstantTimeCompare([]byte(username), []byte(stationID)) != 1 ||
		subtle.ConstantTimeCompare([]byte(password), []byte(c.password)) != 1 {
		w.Header().Set("WWW-Authenticate", `Basic realm="Domus OCPP", charset="UTF-8"`)
		http.Error(w, "unauthorized charge point", http.StatusUnauthorized)
		return
	}
	if _, ok := c.allowed[stationID]; !ok {
		http.Error(w, "charge point is not enrolled on this hub", http.StatusForbidden)
		return
	}
	if !strings.Contains(r.Header.Get("Sec-WebSocket-Protocol"), "ocpp1.6") {
		http.Error(w, "OCPP 1.6J subprotocol is required", http.StatusBadRequest)
		return
	}

	conn, err := c.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	session := &stationSession{
		id: stationID, conn: conn,
		pending: make(map[string]chan stationResponse),
		statuses: make(map[int]ChargePointStatus),
		done: make(chan struct{}),
	}
	c.mu.Lock()
	old := c.sessions[stationID]
	c.sessions[stationID] = session
	c.mu.Unlock()
	if old != nil {
		old.close(errors.New("ocpp: replaced by a newer station connection"))
	}
	c.readLoop(session)
}

func (s *stationSession) close(reason error) {
	s.closeOnce.Do(func() {
		close(s.done)
		_ = s.conn.Close()
		s.pendingMu.Lock()
		for id, ch := range s.pending {
			select {
			case ch <- stationResponse{err: reason}:
			default:
			}
			delete(s.pending, id)
		}
		s.pendingMu.Unlock()
	})
}

func (c *CentralSystem) readLoop(session *stationSession) {
	defer func() {
		session.close(errors.New("ocpp: station disconnected"))
		c.mu.Lock()
		if c.sessions[session.id] == session {
			delete(c.sessions, session.id)
		}
		c.mu.Unlock()
	}()

	session.conn.SetReadLimit(1 << 20)
	_ = session.conn.SetReadDeadline(time.Now().Add(2 * c.heartbeat))
	session.conn.SetPongHandler(func(string) error {
		return session.conn.SetReadDeadline(time.Now().Add(2 * c.heartbeat))
	})
	for {
		_, data, err := session.conn.ReadMessage()
		if err != nil {
			return
		}
		_ = session.conn.SetReadDeadline(time.Now().Add(2 * c.heartbeat))
		msgType, id, action, payload, err := ParseRawCall(data)
		if err != nil {
			continue
		}
		switch msgType {
		case MessageTypeCall:
			c.handleCall(session, id, action, payload)
		case MessageTypeResult:
			session.resolve(id, stationResponse{payload: payload})
		case MessageTypeError:
			var parts []json.RawMessage
			if json.Unmarshal(data, &parts) == nil && len(parts) >= 4 {
				var code, description string
				_ = json.Unmarshal(parts[2], &code)
				_ = json.Unmarshal(parts[3], &description)
				session.resolve(id, stationResponse{err: fmt.Errorf("ocpp call error %s: %s", code, description)})
			} else {
				session.resolve(id, stationResponse{err: errors.New("ocpp: station returned a malformed call error")})
			}
		}
	}
}

func (s *stationSession) resolve(id string, result stationResponse) {
	s.pendingMu.Lock()
	ch := s.pending[id]
	if ch != nil {
		delete(s.pending, id)
	}
	s.pendingMu.Unlock()
	if ch != nil {
		select {
		case ch <- result:
		default:
		}
	}
}

func (s *stationSession) writeJSON(data []byte) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	return s.conn.WriteMessage(websocket.TextMessage, data)
}

func (s *stationSession) respond(id string, payload any) error {
	data, err := FormatCallResult(id, payload)
	if err != nil {
		return err
	}
	return s.writeJSON(data)
}

func (s *stationSession) respondError(id, code, description string) error {
	idJSON, _ := json.Marshal(id)
	codeJSON, _ := json.Marshal(code)
	descJSON, _ := json.Marshal(description)
	detailsJSON, _ := json.Marshal(map[string]any{})
	message := []json.RawMessage{
		json.RawMessage(strconv.Itoa(MessageTypeError)),
		idJSON,
		codeJSON,
		descJSON,
		detailsJSON,
	}
	data, err := json.Marshal(message)
	if err != nil {
		return err
	}
	return s.writeJSON(data)
}

func (c *CentralSystem) handleCall(session *stationSession, id, action string, payload json.RawMessage) {
	switch action {
	case ActionBootNotification:
		var req BootNotificationReq
		if err := json.Unmarshal(payload, &req); err != nil ||
			strings.TrimSpace(req.ChargePointVendor) == "" || strings.TrimSpace(req.ChargePointModel) == "" {
			_ = session.respondError(id, "FormationViolation", "BootNotification requires chargePointVendor and chargePointModel")
			return
		}
		c.controller.EnsureChargePoint(session.id)
		_ = session.respond(id, BootNotificationConf{
			Status: "Accepted", CurrentTime: time.Now().UTC(),
			Interval: int(c.heartbeat.Seconds()),
		})
	case ActionHeartbeat:
		c.controller.UpdateHeartbeat(session.id, time.Now().UTC())
		_ = session.respond(id, map[string]any{"currentTime": time.Now().UTC()})
	case ActionStatusNotification:
		var req StatusNotificationReq
		if err := json.Unmarshal(payload, &req); err != nil || req.ConnectorID < 0 || !validChargePointStatus(req.Status) {
			_ = session.respondError(id, "FormationViolation", "invalid StatusNotification payload")
			return
		}
		session.statusMu.Lock()
		session.statuses[req.ConnectorID] = req.Status
		session.statusMu.Unlock()
		c.controller.UpdateStatusNotification(session.id, req.Status, time.Now().UTC())
		_ = session.respond(id, map[string]any{})
	case ActionMeterValues:
		var req MeterValuesReq
		if err := json.Unmarshal(payload, &req); err != nil || len(req.MeterValue) == 0 {
			_ = session.respondError(id, "FormationViolation", "MeterValues requires at least one meterValue")
			return
		}
		c.applyMeterValues(session, req)
		_ = session.respond(id, map[string]any{})
	case ActionStartTransaction:
		_ = session.respondError(id, "NotSupported", "transaction authorization is not enabled on this Domus central system")
	case ActionStopTransaction:
		_ = session.respond(id, map[string]any{})
	default:
		_ = session.respondError(id, "NotSupported", "unsupported OCPP action")
	}
}

func validChargePointStatus(status ChargePointStatus) bool {
	switch status {
	case StatusAvailable, StatusPreparing, StatusCharging, StatusSuspendedEVSE,
		StatusSuspendedEV, StatusFinishing, StatusFaulted:
		return true
	default:
		return false
	}
}

func (c *CentralSystem) applyMeterValues(session *stationSession, req MeterValuesReq) {
	var powerW, deliveredA, socPct, energyWh *float64
	var lastTimestamp time.Time
	for _, meter := range req.MeterValue {
		if !meter.Timestamp.IsZero() && (lastTimestamp.IsZero() || meter.Timestamp.After(lastTimestamp)) {
			lastTimestamp = meter.Timestamp
		}
		for _, sample := range meter.SampledValue {
			value, err := strconv.ParseFloat(strings.TrimSpace(sample.Value), 64)
			if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
				continue
			}
			measurand := strings.TrimSpace(sample.Measurand)
			if measurand == "" {
				measurand = "Energy.Active.Import.Register"
			}
			unit := strings.TrimSpace(sample.Unit)
			switch measurand {
			case "Power.Active.Import":
				switch unit {
				case "", "W":
				case "kW":
					value *= 1000
				default:
					continue
				}
				powerW = &value
			case "Current.Import":
				if unit != "" && unit != "A" { continue }
				deliveredA = &value
			case "SoC":
				if unit != "" && unit != "%" && unit != "Percent" { continue }
				if value < 0 || value > 100 { continue }
				socPct = &value
			case "Energy.Active.Import.Register":
				switch unit {
				case "", "Wh":
				case "kWh":
					value *= 1000
				default:
					continue
				}
				energyWh = &value
			}
		}
	}
	if powerW == nil && deliveredA == nil && socPct == nil && energyWh == nil {
		return
	}
	if lastTimestamp.IsZero() || lastTimestamp.After(time.Now().Add(30*time.Second)) {
		lastTimestamp = time.Now().UTC()
	}
	session.statusMu.RLock()
	status := session.statuses[req.ConnectorID]
	session.statusMu.RUnlock()
	c.controller.UpdateMeterValues(session.id, status, powerW, deliveredA, socPct, energyWh, lastTimestamp)
}

// SetChargingProfile sends a standard OCPP 1.6J smart charging profile to a live charge point.
func (c *CentralSystem) SetChargingProfile(ctx context.Context, chargePointID string, amps float64) error {
	c.mu.RLock()
	session := c.sessions[chargePointID]
	c.mu.RUnlock()
	if session == nil {
		return fmt.Errorf("ocpp: charge point %q is not connected", chargePointID)
	}
	if amps < 0 || amps > 80 || math.IsNaN(amps) || math.IsInf(amps, 0) {
		return fmt.Errorf("ocpp: charging profile current is outside the supported range")
	}
	profileID := int(c.profileID.Add(1))
	if profileID == 0 {
		profileID = int(c.profileID.Add(1))
	}
	request := SetChargingProfileReq{
		ConnectorID: 0,
		ChargingProfile: ChargingProfile{
			ChargingProfileID: profileID,
			StackLevel: 0,
			ChargingProfilePurpose: "TxDefaultProfile",
			ChargingProfileKind: "Absolute",
			ChargingSchedule: ChargingSchedule{
				StartSchedule: time.Now().UTC(),
				ChargingRateUnit: "A",
				ChargingSchedulePeriod: []ChargingSchedulePeriod{{StartPeriod: 0, Limit: amps}},
			},
		},
	}
	var response struct { Status string `json:"status"` }
	if err := session.call(ctx, c.callTimeout, ActionSetChargingProfile, request, &response); err != nil {
		return err
	}
	if response.Status != "Accepted" {
		return fmt.Errorf("ocpp: charge point rejected charging profile (%s)", response.Status)
	}
	return nil
}

func (s *stationSession) call(ctx context.Context, timeout time.Duration, action string, payload, output any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	callCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	id := uuid.NewString()
	ch := make(chan stationResponse, 1)
	s.pendingMu.Lock()
	select {
	case <-s.done:
		s.pendingMu.Unlock()
		return fmt.Errorf("ocpp: charge point %s is disconnected", s.id)
	default:
	}
	s.pending[id] = ch
	s.pendingMu.Unlock()

	data, err := FormatCall(id, action, payload)
	if err != nil {
		s.resolve(id, stationResponse{err: err})
		return err
	}
	if err := s.writeJSON(data); err != nil {
		s.resolve(id, stationResponse{err: err})
		return fmt.Errorf("ocpp: send %s to %s: %w", action, s.id, err)
	}

	select {
	case result := <-ch:
		if result.err != nil {
			return result.err
		}
		if output != nil && len(result.payload) > 0 {
			if err := json.Unmarshal(result.payload, output); err != nil {
				return fmt.Errorf("ocpp: decode %s response: %w", action, err)
			}
		}
		return nil
	case <-callCtx.Done():
		s.resolve(id, stationResponse{err: callCtx.Err()})
		return fmt.Errorf("ocpp: timed out waiting for %s response from %s: %w", action, s.id, callCtx.Err())
	case <-s.done:
		return fmt.Errorf("ocpp: charge point %s disconnected while waiting for %s", s.id, action)
	}
}

// ConnectedChargePoints returns only currently live authenticated stations.
func (c *CentralSystem) ConnectedChargePoints() []string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	ids := make([]string, 0, len(c.sessions))
	for id, session := range c.sessions {
		select {
		case <-session.done:
		default:
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

func (c *CentralSystem) IsConnected(chargePointID string) bool {
	c.mu.RLock()
	session := c.sessions[chargePointID]
	c.mu.RUnlock()
	if session == nil { return false }
	select {
	case <-session.done:
		return false
	default:
		return true
	}
}

// Close stops all live station sessions.
func (c *CentralSystem) Close() {
	c.mu.Lock()
	sessions := make([]*stationSession, 0, len(c.sessions))
	for id, session := range c.sessions {
		sessions = append(sessions, session)
		delete(c.sessions, id)
	}
	c.mu.Unlock()
	for _, session := range sessions {
		session.close(errors.New("ocpp: central system shutting down"))
	}
}
