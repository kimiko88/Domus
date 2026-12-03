package ocpp_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/plugins/ocpp"
	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"
)

func dialStation(t *testing.T, serverURL, stationID, password string) (*websocket.Conn, *http.Response, error) {
	t.Helper()
	dialer := websocket.Dialer{
		HandshakeTimeout: 3 * time.Second,
		Subprotocols: []string{"ocpp1.6"},
	}
	header := http.Header{}
	header.Set("Authorization", "Basic "+basicAuth(stationID, password))
	url := "ws" + serverURL[len("http"):] + "/" + stationID
	return dialer.Dial(url, header)
}

func basicAuth(username, password string) string {
	return base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
}

func TestCentralSystem_AuthTelemetryAndSetChargingProfile(t *testing.T) {
	controller := ocpp.NewController(nil, ocpp.ControllerConfig{
		GridVoltage: 230, MaxContractWatts: 6000, MinCurrentAmps: 6,
		MaxCurrentAmps: 32, DefaultMode: ocpp.ModeSolarOptimized,
	})
	central, err := ocpp.NewCentralSystem(controller, ocpp.CentralSystemConfig{
		Password: "test-charge-point-secret",
		AllowedChargePointIDs: []string{"wallbox-garage"},
		HeartbeatInterval: 30 * time.Second,
		CallTimeout: 3 * time.Second,
	})
	require.NoError(t, err)
	server := httptest.NewServer(central)
	defer server.Close()
	defer central.Close()

	conn, response, err := dialStation(t, server.URL, "wallbox-garage", "test-charge-point-secret")
	require.NoError(t, err)
	if response != nil { defer response.Body.Close() }
	defer conn.Close()
	require.Equal(t, "ocpp1.6", conn.Subprotocol())
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(3*time.Second)))

	// A station must be accepted only after it sends a valid BootNotification.
	boot, err := ocpp.FormatCall("boot-1", ocpp.ActionBootNotification, ocpp.BootNotificationReq{
		ChargePointVendor: "Wallbox",
		ChargePointModel: "Pulsar",
		ChargePointSerial: "SERIAL-001",
	})
	require.NoError(t, err)
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, boot))
	_, responseBytes, err := conn.ReadMessage()
	require.NoError(t, err)
	var bootEnvelope []json.RawMessage
	require.NoError(t, json.Unmarshal(responseBytes, &bootEnvelope))
	require.Len(t, bootEnvelope, 3)
	var bootType int
	var bootID string
	require.NoError(t, json.Unmarshal(bootEnvelope[0], &bootType))
	require.NoError(t, json.Unmarshal(bootEnvelope[1], &bootID))
	require.Equal(t, ocpp.MessageTypeResult, bootType)
	require.Equal(t, "boot-1", bootID)
	var bootResponse ocpp.BootNotificationConf
	require.NoError(t, json.Unmarshal(bootEnvelope[2], &bootResponse))
	require.Equal(t, "Accepted", bootResponse.Status)
	require.Equal(t, 30, bootResponse.Interval)

	// A real heartbeat updates the heartbeat clock, not the meter reading.
	heartbeat, err := ocpp.FormatCall("heartbeat-1", ocpp.ActionHeartbeat, map[string]any{})
	require.NoError(t, err)
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, heartbeat))
	_, _, err = conn.ReadMessage()
	require.NoError(t, err)

	// MeterValues populate only measurands explicitly reported by the station.
	meterValues, err := ocpp.FormatCall("meter-1", ocpp.ActionMeterValues, ocpp.MeterValuesReq{
		ConnectorID: 1,
		MeterValue: []ocpp.MeterValue{{
			Timestamp: time.Now().UTC(),
			SampledValue: []ocpp.SampledValue{
				{Value: "2.3", Measurand: "Power.Active.Import", Unit: "kW"},
				{Value: "10.0", Measurand: "Current.Import", Unit: "A"},
				{Value: "75", Measurand: "SoC", Unit: "Percent"},
				{Value: "15.4", Measurand: "Energy.Active.Import.Register", Unit: "kWh"},
			},
		}},
	})
	require.NoError(t, err)
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, meterValues))
	_, _, err = conn.ReadMessage()
	require.NoError(t, err)

	telemetry, _, exists := controller.GetStatus("wallbox-garage")
	require.True(t, exists)
	require.Equal(t, ocpp.StatusUnknown, telemetry.Status)
	require.InDelta(t, 2300, telemetry.ActivePowerW, 0.001)
	require.InDelta(t, 10, telemetry.DeliveredAmps, 0.001)
	require.InDelta(t, 75, telemetry.VehicleSoC, 0.001)
	require.InDelta(t, 15400, telemetry.EnergyWh, 0.001)
	require.False(t, telemetry.LastSeenAt.IsZero())
	require.False(t, telemetry.LastHeartbeatAt.IsZero())

	// Domus sends an OCPP CALL and waits for the station's CALLRESULT.
	profileResult := make(chan error, 1)
	go func() {
		profileResult <- central.SetChargingProfile(context.Background(), "wallbox-garage", 12)
	}()
	_, outbound, err := conn.ReadMessage()
	require.NoError(t, err)
	msgType, callID, action, payload, err := ocpp.ParseRawCall(outbound)
	require.NoError(t, err)
	require.Equal(t, ocpp.MessageTypeCall, msgType)
	require.Equal(t, ocpp.ActionSetChargingProfile, action)
	var profile ocpp.SetChargingProfileReq
	require.NoError(t, json.Unmarshal(payload, &profile))
	require.Equal(t, 0, profile.ConnectorID)
	require.Equal(t, "A", profile.ChargingProfile.ChargingSchedule.ChargingRateUnit)
	require.Len(t, profile.ChargingProfile.ChargingSchedule.ChargingSchedulePeriod, 1)
	require.InDelta(t, 12, profile.ChargingProfile.ChargingSchedule.ChargingSchedulePeriod[0].Limit, 0.001)

	accepted, err := json.Marshal([]any{ocpp.MessageTypeResult, callID, map[string]string{"status": "Accepted"}})
	require.NoError(t, err)
	require.NoError(t, conn.WriteMessage(websocket.TextMessage, accepted))
	select {
	case err := <-profileResult:
		require.NoError(t, err)
	case <-time.After(4 * time.Second):
		t.Fatal("SetChargingProfile did not complete after the station accepted it")
	}

	require.Contains(t, central.ConnectedChargePoints(), "wallbox-garage")
}

func TestCentralSystem_RejectsWrongPasswordAndUnenrolledStations(t *testing.T) {
	controller := ocpp.NewController(nil, ocpp.ControllerConfig{})
	central, err := ocpp.NewCentralSystem(controller, ocpp.CentralSystemConfig{
		Password: "station-password",
		AllowedChargePointIDs: []string{"wallbox-garage"},
	})
	require.NoError(t, err)
	server := httptest.NewServer(central)
	defer server.Close()
	defer central.Close()

	_, response, err := dialStation(t, server.URL, "wallbox-garage", "wrong-password")
	require.Error(t, err)
	require.NotNil(t, response)
	require.Equal(t, http.StatusUnauthorized, response.StatusCode)
	_ = response.Body.Close()

	_, response, err = dialStation(t, server.URL, "unregistered-wallbox", "station-password")
	require.Error(t, err)
	require.NotNil(t, response)
	require.Equal(t, http.StatusForbidden, response.StatusCode)
	_ = response.Body.Close()
}

func TestCentralSystem_RequiresExplicitEnrollment(t *testing.T) {
	_, err := ocpp.NewCentralSystem(ocpp.NewController(nil, ocpp.ControllerConfig{}), ocpp.CentralSystemConfig{
		Password: "station-password",
	})
	require.Error(t, err)
}
