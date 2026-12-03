package mesh_test

import (
	"context"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/application/mesh"
	"github.com/domus-hub/domus/internal/domain/device"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type mockDeviceRepo struct {
	devices []*device.Device
}

func (m *mockDeviceRepo) Create(ctx context.Context, d *device.Device) error {
	m.devices = append(m.devices, d)
	return nil
}
func (m *mockDeviceRepo) GetByID(ctx context.Context, id string) (*device.Device, error) {
	for _, d := range m.devices {
		if d.ID == id {
			return d, nil
		}
	}
	return nil, device.ErrDeviceNotFound
}
func (m *mockDeviceRepo) GetByExternalID(ctx context.Context, integrationID, externalID string) (*device.Device, error) {
	return nil, device.ErrDeviceNotFound
}
func (m *mockDeviceRepo) List(ctx context.Context, filter device.ListFilter) ([]*device.Device, error) {
	return m.devices, nil
}
func (m *mockDeviceRepo) Update(ctx context.Context, d *device.Device) error { return nil }
func (m *mockDeviceRepo) SetOnline(ctx context.Context, id string, online bool) error {
	return nil
}
func (m *mockDeviceRepo) Delete(ctx context.Context, id string) error { return nil }

func TestMeshService_GetTopology_UsesOnlyReportedRFMetadata(t *testing.T) {
	ctx := context.Background()
	repo := &mockDeviceRepo{devices: []*device.Device{
		{ID: "dev_a", Name: "Presa A", IntegrationID: "zigbee2mqtt", Model: "router plug", Online: true,
			Metadata: `{"lqi": 214, "battery": 87, "parent_id":"dev_coord", "node_type":"router"}`},
		{ID: "dev_b", Name: "Sensore B", IntegrationID: "zigbee2mqtt", Model: "sensor", Online: true,
			Metadata: `{"battery": 42}`},
		{ID: "dev_c", Name: "Sensore C", IntegrationID: "zigbee2mqtt", Model: "sensor", Online: false,
			Metadata: `{}`},
	}}
	topo, err := mesh.NewService(repo).GetTopology(ctx, "zigbee")
	require.NoError(t, err)
	require.Len(t, topo.Nodes, 3)
	assert.Empty(t, topo.Links, "a link must not be drawn to an invented coordinator")
	assert.True(t, topo.Nodes[0].LQIAvailable)
	assert.Equal(t, 214, topo.Nodes[0].LQI)
	assert.NotNil(t, topo.Nodes[0].Battery)
	assert.Equal(t, 87, *topo.Nodes[0].Battery)
	assert.False(t, topo.Nodes[1].LQIAvailable)
	assert.Equal(t, 0, topo.Nodes[1].LQI, "missing LQI remains an unavailable field, not a synthetic zero")
	assert.False(t, topo.Nodes[2].LQIAvailable)
}

func TestMeshService_RejectsUnsupportedProtocol(t *testing.T) {
	_, err := mesh.NewService(&mockDeviceRepo{}).GetTopology(context.Background(), "wifi")
	require.Error(t, err)
}
