#include "network_policy.h"
#include <stdio.h>
#include <stdlib.h>
namespace {
int testsRun = 0;
int testsFailed = 0;
void check(bool condition, const char* expression, int line) {
  ++testsRun;
  if (!condition) {
    ++testsFailed;
    fprintf(stderr, "FAIL line %d: %s\n", line, expression);
  }
}
#define CHECK(expression) check((expression), #expression, __LINE__)
void testDeadlineComparisonAndWraparound() {
  using domus_panel::deadlineReached;
  CHECK(deadlineReached(100, 100));
  CHECK(deadlineReached(101, 100));
  CHECK(!deadlineReached(99, 100));
  CHECK(deadlineReached(5, 0xFFFFFFF0u));
  CHECK(!deadlineReached(0xFFFFFFE0u, 5));
}
void testToggleStateMapping() {
  using domus_panel::ToggleAction;
  using domus_panel::actionForState;
  CHECK(actionForState("ON") == ToggleAction::kTurnOff);
  CHECK(actionForState("on") == ToggleAction::kTurnOff);
  CHECK(actionForState("true") == ToggleAction::kTurnOff);
  CHECK(actionForState("OFF") == ToggleAction::kTurnOn);
  CHECK(actionForState("off") == ToggleAction::kTurnOn);
  CHECK(actionForState("false") == ToggleAction::kTurnOn);
  CHECK(actionForState("unknown") == ToggleAction::kNone);
  CHECK(actionForState("") == ToggleAction::kNone);
  CHECK(actionForState(nullptr) == ToggleAction::kNone);
}
void testAllowedDomains() {
  using domus_panel::isControllableDomain;
  CHECK(isControllableDomain("light"));
  CHECK(isControllableDomain("switch"));
  CHECK(isControllableDomain("LIGHT"));
  CHECK(isControllableDomain("Switch"));
  CHECK(!isControllableDomain("climate"));
  CHECK(!isControllableDomain("scene"));
  CHECK(!isControllableDomain(nullptr));
}
void testQueuedCommandRevisionGuard() {
  using domus_panel::commandRevisionIsCurrent;
  CHECK(commandRevisionIsCurrent(0, 0));
  CHECK(commandRevisionIsCurrent(42, 42));
  CHECK(!commandRevisionIsCurrent(41, 42));
  CHECK(!commandRevisionIsCurrent(42, 43));
  CHECK(commandRevisionIsCurrent(0, 0));
}
}
int main() {
  testDeadlineComparisonAndWraparound();
  testToggleStateMapping();
  testAllowedDomains();
  testQueuedCommandRevisionGuard();
  if (testsFailed != 0) {
    fprintf(stderr, "%d/%d native policy checks failed\n", testsFailed, testsRun);
    return EXIT_FAILURE;
  }
  printf("PASS: %d native policy checks\n", testsRun);
  return EXIT_SUCCESS;
}
