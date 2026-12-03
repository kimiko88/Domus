package anomaly

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/domus-hub/domus/internal/domain/entity"
)

var ErrWaterFlowUnavailable = errors.New("water flow sensor reading is unavailable")

const DefaultWaterFlowMaxAge = 2 * time.Minute

type WaterFlowReading struct {
	EntityKey   string    `json:"entity_key"`
	FlowLMin    float64   `json:"flow_l_min"`
	LastUpdated time.Time `json:"last_updated_at"`
	Unit        string    `json:"unit"`
}

// ReadWaterFlowEntity reads a real flow-rate entity. It refuses to infer flow
// from a cumulative volume counter or from an unavailable/stale entity.
func ReadWaterFlowEntity(ctx context.Context, repo entity.Repository, entityKey string, now time.Time, maxAge time.Duration) (*WaterFlowReading, error) {
	if repo == nil || strings.TrimSpace(entityKey) == "" {
		return nil, ErrWaterFlowUnavailable
	}
	if maxAge <= 0 { maxAge = DefaultWaterFlowMaxAge }
	item, err := repo.GetByKey(ctx, strings.TrimSpace(entityKey))
	if err != nil { return nil, fmt.Errorf("%w: %v", ErrWaterFlowUnavailable, err) }
	if !item.Available || item.LastUpdatedAt.IsZero() {
		return nil, ErrWaterFlowUnavailable
	}
	age := now.Sub(item.LastUpdatedAt)
	if age < -30*time.Second || age > maxAge {
		return nil, fmt.Errorf("%w: sensor reading is stale", ErrWaterFlowUnavailable)
	}

	unit := strings.TrimSpace(strings.ToLower(item.UnitOfMeasurement))
	var value float64
	found := false
	var attrs map[string]any
	if strings.TrimSpace(item.Attributes) != "" {
		_ = json.Unmarshal([]byte(item.Attributes), &attrs)
	}
	for _, key := range []string{"flow_l_min", "flow_rate_l_min", "flow_rate", "liters_per_minute"} {
		if raw, ok := attrs[key]; ok {
			parsed, ok := numericValue(raw)
			if ok { value, found, unit = parsed, true, "l/min"; break }
		}
	}
	if !found {
		parsed, parseErr := strconv.ParseFloat(strings.TrimSpace(item.State), 64)
		if parseErr != nil { return nil, ErrWaterFlowUnavailable }
		switch unit {
		case "l/min", "lpm", "l/minute", "liter/min", "litre/min":
			value, found = parsed, true
		case "m3/h", "m³/h", "m^3/h":
			value, found, unit = parsed*1000/60, true, "l/min"
		default:
			return nil, fmt.Errorf("%w: entity unit %q is not a flow-rate unit", ErrWaterFlowUnavailable, item.UnitOfMeasurement)
		}
	}
	if !found || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return nil, ErrWaterFlowUnavailable
	}
	return &WaterFlowReading{
		EntityKey: item.EntityKey,
		FlowLMin: value,
		LastUpdated: item.LastUpdatedAt,
		Unit: "L/min",
	}, nil
}

func numericValue(value any) (float64, bool) {
	switch v := value.(type) {
	case float64:
		return v, true
	case int:
		return float64(v), true
	case int64:
		return float64(v), true
	case json.Number:
		n, err := v.Float64()
		return n, err == nil
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		return n, err == nil
	default:
		return 0, false
	}
}

// WaterMonitor periodically feeds fresh readings into the leak detector.
// Missing, unavailable and stale samples are skipped rather than treated as zero.
type WaterMonitor struct {
	service   *Service
	repo      entity.Repository
	entityKey string
	interval  time.Duration
	maxAge    time.Duration
}

func NewWaterMonitor(service *Service, repo entity.Repository, entityKey string, interval, maxAge time.Duration) (*WaterMonitor, error) {
	if service == nil || repo == nil || strings.TrimSpace(entityKey) == "" {
		return nil, errors.New("water monitor: service, entity repository and entity key are required")
	}
	if interval <= 0 { interval = 30 * time.Second }
	if maxAge <= 0 { maxAge = DefaultWaterFlowMaxAge }
	service.RegisterWaterMeter(entityKey)
	return &WaterMonitor{service: service, repo: repo, entityKey: strings.TrimSpace(entityKey), interval: interval, maxAge: maxAge}, nil
}

func (m *WaterMonitor) Run(ctx context.Context) {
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

func (m *WaterMonitor) sample(ctx context.Context) {
	now := time.Now().UTC()
	reading, err := ReadWaterFlowEntity(ctx, m.repo, m.entityKey, now, m.maxAge)
	if err != nil { return }
	m.service.CheckWaterFlow(reading.EntityKey, reading.FlowLMin, reading.LastUpdated)
}
