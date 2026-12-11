package intelligence

import (
    "testing"
    "time"

    "github.com/domus-hub/domus/internal/domain/events"
    "github.com/stretchr/testify/require"
)

func TestCorrelator_DetectsRelatedDeviceFailureAndDeduplicates(t *testing.T) {
    correlator:=NewCorrelator(nil)
    defer correlator.Close()
    now:=time.Now().UTC()
    require.Empty(t,correlator.Process(events.Event{
        ID:"offline-1",Type:events.DeviceOffline,OccurredAt:now,
        Payload:map[string]any{"entity_key":"switch.garage"},
    }))
    insights:=correlator.Process(events.Event{
        ID:"command-2",Type:events.CommandFailed,OccurredAt:now.Add(time.Minute),
        Payload:map[string]any{"entity_key":"switch.garage"},
    })
    require.Len(t,insights,1)
    require.Equal(t,"device_command_degradation",insights[0].Kind)
    require.Equal(t,0.90,insights[0].Confidence)
    require.False(t,insights[0].ActionTaken)
    require.Len(t,correlator.Recent(10),1)

    require.Empty(t,correlator.Process(events.Event{
        ID:"command-2",Type:events.CommandFailed,OccurredAt:now.Add(time.Minute),
        Payload:map[string]any{"entity_key":"switch.garage"},
    }),"the same event ID must not create another insight")
}

func TestCorrelator_DoesNotJoinDifferentDeviceContexts(t *testing.T) {
    correlator:=NewCorrelator(nil)
    defer correlator.Close()
    now:=time.Now().UTC()
    correlator.Process(events.Event{ID:"offline-a",Type:events.DeviceOffline,OccurredAt:now,Payload:map[string]any{"entity_key":"switch.garage"}})
    insights:=correlator.Process(events.Event{ID:"failed-b",Type:events.CommandFailed,OccurredAt:now.Add(time.Second),Payload:map[string]any{"entity_key":"switch.kitchen"}})
    require.Empty(t,insights)
    require.Empty(t,correlator.Recent(10))
}

func TestCorrelator_ReportsMealAndStockAssociationAsInformational(t *testing.T) {
    correlator:=NewCorrelator(nil)
    defer correlator.Close()
    now:=time.Now().UTC()
    correlator.Process(events.Event{ID:"meal",Type:events.MealPlanConsumed,OccurredAt:now})
    insights:=correlator.Process(events.Event{ID:"stock",Type:events.PantryLowStock,OccurredAt:now.Add(2*time.Minute),Payload:map[string]any{"pantry_item_id":"item-1"}})
    require.Len(t,insights,1)
    require.Equal(t,"meal_inventory_pressure",insights[0].Kind)
    require.Equal(t,"info",insights[0].Severity)
}
