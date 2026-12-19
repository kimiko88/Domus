// Package main implements day-ahead dynamic electricity tariff indexing and normalization.
// Compile target: tinygo build -o plugin.wasm -target=wasi main.go
package main

import (
	"encoding/json"
	"unsafe"
)

type HourlyTariff struct {
	Hour       int     `json:"hour"`
	PriceEurKwh float64 `json:"price_eur_kwh"`
	IsCheapest bool    `json:"is_cheapest"`
	IsPeak     bool    `json:"is_peak"`
}

type MarketTariffsDay struct {
	Zone    string         `json:"zone"`
	Date    string         `json:"date"`
	Average float64        `json:"average_eur_kwh"`
	Hours   []HourlyTariff `json:"hours"`
}

//export domus_handle_event
func domus_handle_event(ptr unsafe.Pointer, size int) uint64 {
	return 0
}

//export domus_parse_market_prices
func domus_parse_market_prices(ptr unsafe.Pointer, size int) uint64 {
	// Only normalize prices actually supplied by the caller; never invent
	// a synthetic tariff curve or a fixed date.
	buf := unsafe.Slice((*byte)(ptr), size)
	var day MarketTariffsDay
	if err := json.Unmarshal(buf, &day); err != nil || len(day.Hours) == 0 {
		return 0
	}
	sum := 0.0
	cheapest, peak := 0, 0
	for i, h := range day.Hours {
		sum += h.PriceEurKwh
		if h.PriceEurKwh < day.Hours[cheapest].PriceEurKwh {
			cheapest = i
		}
		if h.PriceEurKwh > day.Hours[peak].PriceEurKwh {
			peak = i
		}
	}
	day.Average = sum / float64(len(day.Hours))
	for i := range day.Hours {
		day.Hours[i].IsCheapest = i == cheapest
		day.Hours[i].IsPeak = i == peak
	}
	out, err := json.Marshal(day)
	if err != nil {
		return 0
	}
	outPtr := uintptr(unsafe.Pointer(&out[0]))
	return (uint64(outPtr) << 32) | uint64(len(out))
}

func main() {}
