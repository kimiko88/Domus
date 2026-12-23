#pragma once
#include <Arduino.h>

// User-confirmed PCB marking: ESP32-2432S028. These common CYD pins remain assumptions until electrically verified.
namespace board {
constexpr int kTftBacklight = 21;
constexpr int kTouchSck = 25;
constexpr int kTouchMiso = 39;
constexpr int kTouchMosi = 32;
constexpr int kTouchCs = 33;
constexpr int kTouchIrq = 36;
constexpr uint16_t kScreenWidth = 240;
constexpr uint16_t kScreenHeight = 320;

// Initial placeholders: calibrate raw touch coordinates on the actual board.
constexpr int kTouchRawXMin = 200;
constexpr int kTouchRawXMax = 3900;
constexpr int kTouchRawYMin = 200;
constexpr int kTouchRawYMax = 3900;
constexpr bool kTouchSwapXY = true;
constexpr bool kTouchInvertX = false;
constexpr bool kTouchInvertY = true;
}  // namespace board
