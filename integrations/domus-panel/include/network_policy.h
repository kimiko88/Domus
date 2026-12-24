#pragma once
#include <stdint.h>
namespace domus_panel {
enum class ToggleAction : uint8_t { kNone = 0, kTurnOn, kTurnOff };
inline bool deadlineReached(uint32_t now, uint32_t deadline) {
  return static_cast<int32_t>(now - deadline) >= 0;
}
inline char asciiLower(char value) {
  return (value >= 'A' && value <= 'Z') ? static_cast<char>(value + ('a' - 'A')) : value;
}
inline bool equalsIgnoreAsciiCase(const char* left, const char* right) {
  if (!left || !right) return false;
  while (*left && *right) {
    if (asciiLower(*left++) != asciiLower(*right++)) return false;
  }
  return *left == '\0' && *right == '\0';
}
inline bool isControllableDomain(const char* domain) {
  return equalsIgnoreAsciiCase(domain, "light") || equalsIgnoreAsciiCase(domain, "switch");
}
inline ToggleAction actionForState(const char* state) {
  if (equalsIgnoreAsciiCase(state, "on") || equalsIgnoreAsciiCase(state, "true")) return ToggleAction::kTurnOff;
  if (equalsIgnoreAsciiCase(state, "off") || equalsIgnoreAsciiCase(state, "false")) return ToggleAction::kTurnOn;
  return ToggleAction::kNone;
}
inline bool commandRevisionIsCurrent(uint32_t requested, uint32_t current) {
  return requested == current;
}
}  // namespace domus_panel
