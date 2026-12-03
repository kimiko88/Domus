package anomaly_test

import (
	"context"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/application/anomaly"
	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/stretchr/testify/require"
)

type waterEntityRepo struct {
	item *entity.Entity
	err error
}
func (r waterEntityRepo) Create(context.Context, *entity.Entity) error { return nil }
func (r waterEntityRepo) GetByID(context.Context, string) (*entity.Entity, error) { return r.item, r.err }
func (r waterEntityRepo) GetByKey(context.Context, string) (*entity.Entity, error) { return r.item, r.err }
func (r waterEntityRepo) List(context.Context, entity.ListFilter) ([]*entity.Entity, error) { return nil, nil }
func (r waterEntityRepo) Update(context.Context, *entity.Entity) error { return nil }
func (r waterEntityRepo) UpdateState(context.Context, string, string, string, bool, time.Time) error { return nil }
func (r waterEntityRepo) Delete(context.Context, string) error { return nil }

func TestReadWaterFlowEntityRequiresAvailableFreshFlowRate(t *testing.T) {
	now := time.Now().UTC()
	repo := waterEntityRepo{item: &entity.Entity{
		ID: "water", EntityKey: "sensor.water_flow", Name: "Water flow",
		UnitOfMeasurement: "m3/h", State: "0.12", Available: true,
		LastUpdatedAt: now.Add(-15 * time.Second),
	}}
	reading, err := anomaly.ReadWaterFlowEntity(context.Background(), repo, "sensor.water_flow", now, time.Minute)
	require.NoError(t, err)
	require.InDelta(t, 2.0, reading.FlowLMin, 0.0001)
	require.Equal(t, "L/min", reading.Unit)

	repo.item.UnitOfMeasurement = "m3"
	_, err = anomaly.ReadWaterFlowEntity(context.Background(), repo, "sensor.water_flow", now, time.Minute)
	require.ErrorIs(t, err, anomaly.ErrWaterFlowUnavailable, "cumulative cubic metres are not a flow rate")

	repo.item.UnitOfMeasurement = "L/min"
	repo.item.LastUpdatedAt = now.Add(-3 * time.Minute)
	_, err = anomaly.ReadWaterFlowEntity(context.Background(), repo, "sensor.water_flow", now, time.Minute)
	require.ErrorIs(t, err, anomaly.ErrWaterFlowUnavailable, "stale telemetry is not considered live")

	repo.item.LastUpdatedAt = now
	repo.item.Available = false
	_, err = anomaly.ReadWaterFlowEntity(context.Background(), repo, "sensor.water_flow", now, time.Minute)
	require.ErrorIs(t, err, anomaly.ErrWaterFlowUnavailable, "unavailable entity cannot be monitored")
}

func TestReadWaterFlowEntityReadsExplicitFlowAttribute(t *testing.T) {
	now := time.Now().UTC()
	repo := waterEntityRepo{item: &entity.Entity{
		ID: "water", EntityKey: "sensor.water_meter", Name: "Water meter",
		UnitOfMeasurement: "m3", State: "123.45",
		Attributes: `{"flow_l_min": "0.35"}`,
		Available: true, LastUpdatedAt: now,
	}}
	reading, err := anomaly.ReadWaterFlowEntity(context.Background(), repo, "sensor.water_meter", now, time.Minute)
	require.NoError(t, err)
	require.InDelta(t, 0.35, reading.FlowLMin, 0.0001)
}
