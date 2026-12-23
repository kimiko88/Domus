#pragma once
#include <Arduino.h>

// User-confirmed PCB marking: ESP32-2432S028. The single micro-USB connector
// points to the original ILI9341/XPT2046 CYD revision. Verify electrically.
namespace board {
constexpr int kTftBacklight = 21;
constexpr int kTouchSck = 25;
constexpr int kTouchMiso = 39;
constexpr int kTouchMosi = 32;
constexpr int kTouchCs = 33;
constexpr int kTouchIrq = 36;
constexpr uint16_t kScreenWidth = 240;
constexpr uint16_t kScreenHeight = 320;

// Placeholder calibration values. Use the serial diagnostic to measure all
// four corners before changing these constants on the physical device.
constexpr int kTouchRawXMin = 200;
constexpr int kTouchRawXMax = 3900;
constexpr int kTouchRawYMin = 200;
constexpr int kTouchRawYMax = 3900;
constexpr bool kTouchSwapXY = true;
constexpr bool kTouchInvertX = false;
constexpr bool kTouchInvertY = true;
}  // namespace board
