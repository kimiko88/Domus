// Package main implements an EN 13757-4 OMS Wireless M-Bus WebAssembly (WASI) parser.
// Compile target: tinygo build -o plugin.wasm -target=wasi main.go
package main

import (
	"unsafe"
)

// MeterReading represents normalized consumption telemetry extracted from OMS telegrams.
type MeterReading struct {
	MeterID       string  `json:"meter_id"`
	Medium        string  `json:"medium"` // "water", "gas", "heat", "electricity"
	TotalVolumeM3 float64 `json:"total_volume_m3"`
	CurrentFlowM3 float64 `json:"current_flow_m3_h"`
	BatteryYears  float64 `json:"battery_remaining_years"`
	TamperAlarm   bool    `json:"tamper_alarm"`
	Manufacturer  string  `json:"manufacturer"`
}

//export domus_handle_event
func domus_handle_event(ptr unsafe.Pointer, size int) uint64 {
	return 0
}

//export domus_decode_wmbus_telegram
func domus_decode_wmbus_telegram(ptr unsafe.Pointer, size int) uint64 {
	// No decoder is implemented in this prototype: return no result
	// instead of fabricated telemetry.
	_ = unsafe.Slice((*byte)(ptr), size)
	return 0
}

func main() {}
