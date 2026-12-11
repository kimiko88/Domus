// Package events defines the domain event types and the event bus contract.
// All domain events are value objects: immutable after creation.
package events

import "time"

// EventType identifies the kind of domain event.
type EventType string

const (
	// SystemStarted fires once when the application finishes startup.
	SystemStarted EventType = "system.started"

	// DeviceDiscovered fires when an adapter finds a new device.
	DeviceDiscovered EventType = "device.discovered"
	// DeviceOnline fires when a previously-offline device comes back online.
	DeviceOnline EventType = "device.online"
	// DeviceOffline fires when a device stops responding.
	DeviceOffline EventType = "device.offline"

	// IntegrationStateChanged fires when an integration adapter connects, disconnects, or changes health state.
	IntegrationStateChanged EventType = "integration.state_changed"

	// EntityStateChanged fires every time an entity's state or availability changes.
	EntityStateChanged EventType = "entity.state_changed"

	// CommandRequested fires when a user or automation requests a command on an entity.
	CommandRequested EventType = "command.requested"
	// CommandSucceeded fires when the adapter confirms a command was accepted.
	CommandSucceeded EventType = "command.succeeded"
	// CommandFailed fires when a command could not be executed.
	CommandFailed EventType = "command.failed"

	// AutomationTriggered fires when an automation's trigger condition is met.
	AutomationTriggered EventType = "automation.triggered"
	// AutomationRunCompleted fires when an automation run finishes successfully.
	AutomationRunCompleted EventType = "automation.run_completed"
	// AutomationRunFailed fires when an automation run encounters a fatal error.
	AutomationRunFailed EventType = "automation.run_failed"

	// SceneActivated fires when a scene is applied.
	SceneActivated EventType = "scene.activated"

	// NotificationCreated fires when an internal notification is generated.
	NotificationCreated EventType = "notification.created"

	// CameraDetected fires when a camera reports a generic detection.
	CameraDetected EventType = "camera.detected"
	// CameraMotionDetected fires when an Imou or local camera reports motion.
	CameraMotionDetected EventType = "camera.motion_detected"
	// CameraPersonDetected fires when a camera reports a person/human detection.
	CameraPersonDetected EventType = "camera.person_detected"
	// CameraAlarmReceived fires when a camera reports a security alarm event.
	CameraAlarmReceived EventType = "camera.alarm_received"
	// XiaomiPropertyChanged fires when a Xiaomi MIoT property changes.
	XiaomiPropertyChanged EventType = "xiaomi.property_changed"
	// XiaomiMIoTEvent fires when a Xiaomi MIoT event is reported.
	XiaomiMIoTEvent EventType = "xiaomi.miot_event"
	// XiaomiDeviceStatusChanged fires when a Xiaomi cloud device goes online/offline.
	XiaomiDeviceStatusChanged EventType = "xiaomi.device_status_changed"

	// TagScanned fires when an NFC tag or QR code is scanned.
	TagScanned EventType = "tag.scanned"

	// CalendarEventStart fires when a scheduled calendar event begins.
	CalendarEventStart EventType = "calendar.event_start"

	// CalendarEventEnd fires when a scheduled calendar event ends.
	CalendarEventEnd EventType = "calendar.event_end"

	// MediaStateChanged fires when a media player state, volume, or track changes.
	MediaStateChanged EventType = "media.state_changed"

	// OTAStateChanged fires when a device firmware upgrade state updates.
	OTAStateChanged EventType = "ota.state_changed"

	// AlarmTriggered fires when the security alarm enters triggered state.
	AlarmTriggered EventType = "alarm.triggered"

	// AlarmDisarmed fires when the security alarm is successfully disarmed.
	AlarmDisarmed EventType = "alarm.disarmed"

	// WebhookReceived fires when an inbound webhook is executed.
	WebhookReceived EventType = "webhook.received"

	// PresenceUpdated fires when a person's spatial zone or GPS presence state changes.
	PresenceUpdated EventType = "presence.updated"

	// ScheduleTriggered fires when a weekly matrix or time schedule transitions.
	ScheduleTriggered EventType = "schedule.triggered"

	// FinanceExpenseCreated fires when a household expense is recorded.
	FinanceExpenseCreated EventType = "finance.expense_created"

	// FinanceExpenseUpdated fires when an expense record is modified.
	FinanceExpenseUpdated EventType = "finance.expense_updated"

	// FinanceExpenseDeleted fires when an expense record is removed.
	FinanceExpenseDeleted EventType = "finance.expense_deleted"

	// FinanceBudgetUpdated fires when a monthly budget target is set or modified.
	FinanceBudgetUpdated EventType = "finance.budget_updated"

	// FinanceBudgetAlert fires when spending approaches or exceeds a category budget limit.
	FinanceBudgetAlert EventType = "finance.budget_alert"

	// PantryLowStock fires when a pantry item quantity drops to or below its minimum threshold.
	PantryLowStock EventType = "pantry.low_stock"

	// PantryExpiringAlert fires when pantry items are nearing or past their expiration date.
	PantryExpiringAlert EventType = "pantry.expiring_alert"

	// MealPlanConsumed fires when a planned meal is prepared and pantry stocks are scaled and deducted.
	MealPlanConsumed EventType = "meal_plan.consumed"

	// HomeMaintenanceDue marks a configured maintenance milestone notification.
	HomeMaintenanceDue EventType = "home_maintenance.due"
	// IntelligenceCorrelationDetected reports a deterministic cross-module signal correlation.
	IntelligenceCorrelationDetected EventType = "intelligence.correlation_detected"

	// ReceiptProcessed fires when a scanned receipt is parsed and imported into pantry and finance.
	ReceiptProcessed EventType = "receipt.processed"

	// EmergencyTriggered fires immediately when a life-safety hazard (gas, water leak, smoke) trips safe-stop.
	EmergencyTriggered EventType = "emergency.triggered"

	// EmergencyReset fires when an operator disarms and resets an emergency latch.
	EmergencyReset EventType = "emergency.reset"

	// NetworkLeakAlert fires when an isolated IoT device attempts to communicate with an unauthorized external WAN host.
	NetworkLeakAlert EventType = "network.leak_alert"

	// NetworkDeviceQuarantined fires when an IoT device is actively quarantined on the router/firewall.
	NetworkDeviceQuarantined EventType = "network.device_quarantined"

	// USBDevicePlugged fires when a supported serial dongle (Zigbee, Z-Wave, ConBee) is connected.
	USBDevicePlugged EventType = "usb.plugged"

	// USBDeviceUnplugged fires when a dongle is detached.
	USBDeviceUnplugged EventType = "usb.unplugged"

	// PresenceCommuteUpdated fires when a user's commute ETA or transit progress is updated.
	PresenceCommuteUpdated EventType = "presence.commute_updated"

	// IntercomDoorbellRing fires when a video doorbell button is pressed.
	IntercomDoorbellRing EventType = "intercom.doorbell_ring"

	// IntercomGateUnlocked fires when an operator unlocks the gate or door from the intercom feed.
	IntercomGateUnlocked EventType = "intercom.gate_unlocked"
)

// Event is the common envelope for all domain events.
// Handlers must not mutate the event after receiving it.
type Event struct {
	// ID is a unique identifier for this event occurrence (UUID recommended).
	ID string `json:"id"`

	// Type identifies the kind of event.
	Type EventType `json:"type"`

	// Payload carries event-specific data. Handlers should type-assert to the
	// expected payload struct. nil is valid for events without extra data.
	Payload any `json:"payload,omitempty"`

	// OccurredAt is the wall-clock time the event happened.
	OccurredAt time.Time `json:"occurred_at"`

	// Source is the adapter or component that produced the event.
	// Examples: "mqtt_generic", "zigbee2mqtt", "user:550e8400-...", "system".
	Source string `json:"source,omitempty"`

	// TraceParent carries the W3C traceparent (version-trace_id-parent_id-trace_flags) for distributed tracing.
	TraceParent string `json:"traceparent,omitempty"`
}
