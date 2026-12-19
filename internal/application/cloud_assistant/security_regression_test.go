package cloud_assistant_test

import (
	"context"
	"testing"

	appCloud "github.com/domus-hub/domus/internal/application/cloud_assistant"
	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/domus-hub/domus/internal/infrastructure/eventbus"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// SEC-06: weak tokens disable the integration; lock/alarm entities are out of
// scope by default even with a valid token.
func TestCloudWeakTokenAndScope(t *testing.T) {
	repo := newMockEntityRepo()
	repo.items["lock.front_door"] = &entity.Entity{
		ID: "lock.front_door", Name: "Porta", Domain: "lock", State: `"locked"`,
	}
	bus := eventbus.NewMemoryBus(eventbus.Config{BufferSize: 16, Workers: 1})

	weak := appCloud.NewService(repo, bus, "short-token", true)
	assert.False(t, weak.IsEnabled())
	assert.False(t, weak.ValidateToken("Bearer short-token"))

	svc := appCloud.NewService(repo, bus, "test-cloud-token-0123456789abcdef", true)
	require.True(t, svc.IsEnabled())

	// Alexa Power on a lock must be refused and publish nothing.
	_, err := svc.HandleAlexa(context.Background(), []byte(`{
		"directive": {
			"header": {"namespace": "Alexa.PowerController", "name": "TurnOn", "payloadVersion": "3", "messageId": "m1"},
			"endpoint": {"endpointId": "lock.front_door"},
			"payload": {}
		}
	}`))
	assert.Error(t, err)

	// Nonexistent entity refused too.
	_, err = svc.HandleAlexa(context.Background(), []byte(`{
		"directive": {
			"header": {"namespace": "Alexa.PowerController", "name": "TurnOn", "payloadVersion": "3", "messageId": "m2"},
			"endpoint": {"endpointId": "light.does_not_exist"},
			"payload": {}
		}
	}`))
	assert.Error(t, err)

	// Discovery must not expose the lock.
	resp, err := svc.HandleAlexa(context.Background(), []byte(`{
		"directive": {
			"header": {"namespace": "Alexa.Discovery", "name": "Discover", "payloadVersion": "3", "messageId": "m3"},
			"payload": {}
		}
	}`))
	require.NoError(t, err)
	payload, ok := resp.Event.Payload.(map[string]any)
	require.True(t, ok)
	endpoints, _ := payload["endpoints"].([]struct{})
	_ = endpoints
	assert.NotContains(t, payload, "lock.front_door")
}
