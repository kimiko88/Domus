package energy

import (
	"context"
	"fmt"
	"log/slog"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/domus-hub/domus/internal/plugins/ocpp"
)

// OCPPModulationMonitor connects an authenticated OCPP charge point to live
// solar-surplus and household-load entities. It never uses client-supplied or
// fabricated telemetry; stale/missing sensor values pause modulation.
type OCPPModulationMonitor struct {
	controller         *ocpp.Controller
	entities           entity.Repository
	chargePointID      string
	solarSurplusEntity string
	houseLoadEntity    string
	interval           time.Duration
	maxAge             time.Duration
	persist            func(context.Context, ocpp.WallboxTelemetry, ocpp.ChargingMode) error
}

func NewOCPPModulationMonitor(
	controller *ocpp.Controller,
	entities entity.Repository,
	chargePointID, solarSurplusEntity, houseLoadEntity string,
	interval, maxAge time.Duration,
) (*OCPPModulationMonitor, error) {
	if controller == nil || entities == nil {
		return nil, fmt.Errorf("ocpp monitor: controller and entity repository are required")
	}
	if strings.TrimSpace(chargePointID) == "" || strings.TrimSpace(solarSurplusEntity) == "" || strings.TrimSpace(houseLoadEntity) == "" {
		return nil, fmt.Errorf("ocpp monitor: charge point, solar surplus entity and house load entity are required")
	}
	if interval <= 0 {
		interval = 10 * time.Second
	}
	if maxAge <= 0 {
		maxAge = 45 * time.Second
	}
	return &OCPPModulationMonitor{
		controller:         controller,
		entities:           entities,
		chargePointID:      strings.TrimSpace(chargePointID),
		solarSurplusEntity: strings.TrimSpace(solarSurplusEntity),
		houseLoadEntity:    strings.TrimSpace(houseLoadEntity),
		interval:           interval,
		maxAge:             maxAge,
	}, nil
}

// WithPersistence stores each profile only after the wallbox has accepted it.
func (m *OCPPModulationMonitor) WithPersistence(
	persist func(context.Context, ocpp.WallboxTelemetry, ocpp.ChargingMode) error,
) *OCPPModulationMonitor {
	m.persist = persist
	return m
}

func (m *OCPPModulationMonitor) Run(ctx context.Context) {
	m.sample(ctx)
	ticker := time.NewTicker(m.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.sample(ctx)
		}
	}
}

func (m *OCPPModulationMonitor) sample(ctx context.Context) {
	now := time.Now().UTC()
	telemetry, _, exists := m.controller.GetStatus(m.chargePointID)
	if !exists || telemetry.LastSeenAt.IsZero() || now.Sub(telemetry.LastSeenAt) > m.maxAge || telemetry.LastSeenAt.After(now.Add(30*time.Second)) {
		slog.DebugContext(ctx, "OCPP automatic modulation skipped: charge-point telemetry is stale", "charge_point", m.chargePointID)
		return
	}
	solarSurplus, err := readPowerEntity(ctx, m.entities, m.solarSurplusEntity, now, m.maxAge)
	if err != nil {
		slog.DebugContext(ctx, "OCPP automatic modulation skipped: solar-surplus sensor unavailable", "entity", m.solarSurplusEntity, "error", err)
		return
	}
	houseLoad, err := readPowerEntity(ctx, m.entities, m.houseLoadEntity, now, m.maxAge)
	if err != nil {
		slog.DebugContext(ctx, "OCPP automatic modulation skipped: house-load sensor unavailable", "entity", m.houseLoadEntity, "error", err)
		return
	}
	result, err := m.controller.CalculateOptimalCurrent(ctx, m.chargePointID, solarSurplus, houseLoad, now)
	if err != nil {
		slog.WarnContext(ctx, "OCPP automatic modulation failed", "charge_point", m.chargePointID, "error", err)
		return
	}
	if m.persist != nil {
		updated, _, ok := m.controller.GetStatus(m.chargePointID)
		if ok {
			updated.OfferedAmps = result.TargetAmps
			if err := m.persist(ctx, updated, result.Mode); err != nil {
				slog.ErrorContext(ctx, "OCPP telemetry persistence failed", "charge_point", m.chargePointID, "error", err)
			}
		}
	}
}

func readPowerEntity(ctx context.Context, repo entity.Repository, key string, now time.Time, maxAge time.Duration) (float64, error) {
	item, err := repo.GetByKey(ctx, key)
	if err != nil {
		return 0, fmt.Errorf("read entity: %w", err)
	}
	if !item.Available || item.LastUpdatedAt.IsZero() {
		return 0, fmt.Errorf("entity is unavailable")
	}
	age := now.Sub(item.LastUpdatedAt)
	if age < -30*time.Second || age > maxAge {
		return 0, fmt.Errorf("entity reading is stale")
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(item.State), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
		return 0, fmt.Errorf("entity state is not a finite number")
	}
	switch strings.ToLower(strings.TrimSpace(item.UnitOfMeasurement)) {
	case "w", "watt", "watts":
	case "kw", "kilowatt", "kilowatts":
		value *= 1000
	default:
		return 0, fmt.Errorf("entity %q must use W or kW, got %q", key, item.UnitOfMeasurement)
	}
	if value < 0 {
		return 0, fmt.Errorf("entity %q has a negative value", key)
	}
	return value, nil
}
