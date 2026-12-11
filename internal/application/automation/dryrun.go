// Package automation provides the dry-run what-if simulator and condition execution tracer.
package automation

import (
	"context"
	"fmt"
	"strconv"
	"time"
	_ "time/tzdata"

	domauto "github.com/domus-hub/domus/internal/domain/automation"
	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/domus-hub/domus/internal/domain/events"
)

// ConditionTrace represents the outcome and evaluation reasoning for a single condition rule.
type TriggerTrace struct {
	TriggerID string `json:"trigger_id,omitempty"`
	Platform string `json:"platform"`
	Matched bool `json:"matched"`
	EventID string `json:"event_id,omitempty"`
	Reason string `json:"reason"`
}

type ConditionTrace struct {
	ConditionType string           `json:"condition_type"`
	EntityKey     string           `json:"entity_key,omitempty"`
	ActualValue   any              `json:"actual_value,omitempty"`
	ExpectedValue any              `json:"expected_value,omitempty"`
	Passed        bool             `json:"passed"`
	Reason        string           `json:"reason"`
	SubTraces     []ConditionTrace `json:"sub_traces,omitempty"`
}

// DryRunResult provides the simulated execution outcome of an automation.
type DryRunResult struct {
	AutomationID     string           `json:"automation_id"`
	Passed           bool             `json:"passed"`
	TriggersEvaluated bool            `json:"triggers_evaluated"`
	Warnings         []string         `json:"warnings,omitempty"`
	EvaluatedAt      time.Time        `json:"evaluated_at"`
	TriggerTraces []TriggerTrace `json:"trigger_traces,omitempty"`
	Traces           []ConditionTrace `json:"traces"`
	Actions          []domauto.Action `json:"actions_would_execute"`
}

// Simulator executes What-If evaluations against live or simulated entity states.
type Simulator struct {
	entities entity.Repository
	sun      *SunEngine
}

// NewSimulator creates an automation dry-run simulator.
func NewSimulator(entities entity.Repository, sun *SunEngine) *Simulator {
	return &Simulator{
		entities: entities,
		sun:      sun,
	}
}

// DryRun evaluates the automation rules without triggering real device side effects.
func (s *Simulator) DryRun(ctx context.Context, a *domauto.Automation, evalTime time.Time) (*DryRunResult, error) {
	result := &DryRunResult{
		AutomationID: a.ID,
		EvaluatedAt:  evalTime,
		TriggersEvaluated: false,
		Warnings: []string{"Trigger conditions are not simulated; this result evaluates configured conditions against current entity state only."},
		Traces: make([]ConditionTrace, 0, len(a.Conditions)),
	}

	allPassed := true
	for _, cond := range a.Conditions {
		trace := s.evaluateCondition(ctx, cond, evalTime, nil)
		result.Traces = append(result.Traces, trace)
		if !trace.Passed {
			allPassed = false
		}
	}

	result.Passed = allPassed
	if allPassed {
		result.Actions = a.Actions
	}

	return result, nil
}

func (s *Simulator) evaluateCondition(ctx context.Context, c domauto.Condition, now time.Time, matchedTriggers map[string]bool) ConditionTrace {
	trace := ConditionTrace{
		ConditionType: c.Condition,
		EntityKey:     c.EntityKey,
	}

	switch c.Condition {
	case "and":
		if len(c.Conditions) == 0 {
			trace.Passed = false
			trace.Reason = "AND block has no child conditions"
			return trace
		}
		passed := true
		for _, sub := range c.Conditions {
			subTrace := s.evaluateCondition(ctx, sub, now, matchedTriggers)
			trace.SubTraces = append(trace.SubTraces, subTrace)
			if !subTrace.Passed {
				passed = false
			}
		}
		trace.Passed = passed
		trace.Reason = fmt.Sprintf("AND block: %d of %d passed", countPassed(trace.SubTraces), len(trace.SubTraces))
		return trace

	case "or":
		if len(c.Conditions) == 0 {
			trace.Passed = false
			trace.Reason = "OR block has no child conditions"
			return trace
		}
		passed := false
		for _, sub := range c.Conditions {
			subTrace := s.evaluateCondition(ctx, sub, now, matchedTriggers)
			trace.SubTraces = append(trace.SubTraces, subTrace)
			if subTrace.Passed {
				passed = true
			}
		}
		trace.Passed = passed
		trace.Reason = fmt.Sprintf("OR block: %d of %d passed", countPassed(trace.SubTraces), len(trace.SubTraces))
		return trace

	case "not":
		if len(c.Conditions) != 1 {
			trace.Passed = false
			trace.Reason = "NOT block must contain exactly one child condition"
			return trace
		}
		passed := true
		for _, sub := range c.Conditions {
			subTrace := s.evaluateCondition(ctx, sub, now, matchedTriggers)
			trace.SubTraces = append(trace.SubTraces, subTrace)
			if subTrace.Passed {
				passed = false
			}
		}
		trace.Passed = passed
		trace.Reason = "NOT block evaluation"
		return trace

	case "trigger":
		key := c.TriggerID
		if key == "" { key = c.State }
		trace.ExpectedValue = key
		trace.Passed = key != "" && matchedTriggers[key]
		trace.Reason = "Trigger was matched by the supplied simulation events"
		if !trace.Passed { trace.Reason = "The referenced trigger did not match the supplied simulation events" }
		return trace

	case "state":
		trace.ExpectedValue = c.State
		ent, err := s.getEntity(ctx, c.EntityKey)
		if err != nil {
			trace.Passed = false
			trace.Reason = "Entity not found or repository error: " + err.Error()
			return trace
		}
		trace.ActualValue = ent.State
		trace.Passed = ent.State == c.State
		trace.Reason = fmt.Sprintf("Expected state '%s', actual state is '%s'", c.State, ent.State)
		return trace

	case "numeric_state":
		ent, err := s.getEntity(ctx, c.EntityKey)
		if err != nil {
			trace.Passed = false
			trace.Reason = "Entity not found"
			return trace
		}
		num, err := strconv.ParseFloat(ent.State, 64)
		if err != nil {
			trace.Passed = false
			trace.Reason = "State is not a valid number: " + ent.State
			return trace
		}
		trace.ActualValue = num

		passed := true
		reason := fmt.Sprintf("Actual value: %.2f", num)
		if c.Above != nil {
			trace.ExpectedValue = fmt.Sprintf("> %.2f", *c.Above)
			if num <= *c.Above {
				passed = false
				reason += fmt.Sprintf(" (failed: not above %.2f)", *c.Above)
			}
		}
		if c.Below != nil {
			if num >= *c.Below {
				passed = false
				reason += fmt.Sprintf(" (failed: not below %.2f)", *c.Below)
			}
		}
		trace.Passed = passed
		trace.Reason = reason
		return trace

	case "time":
		curTime := now.Format("15:04:05")
		trace.ActualValue = curTime
		if c.After == "" && c.Before == "" {
			trace.Passed = false
			trace.Reason = "Time condition has no lower or upper bound"
			return trace
		}
		passed := true
		switch {
		case c.After != "" && c.Before != "":
			if c.After <= c.Before {
				passed = curTime >= c.After && curTime <= c.Before
			} else {
				// Overnight window, e.g. 22:00–06:00.
				passed = curTime >= c.After || curTime <= c.Before
			}
		case c.After != "":
			passed = curTime >= c.After
		case c.Before != "":
			passed = curTime <= c.Before
		}
		trace.Passed = passed
		trace.ExpectedValue = fmt.Sprintf("after=%s before=%s", c.After, c.Before)
		trace.Reason = fmt.Sprintf("Current time %s (after: %s, before: %s)", curTime, c.After, c.Before)
		return trace

	default:
		trace.Passed = false
		trace.Reason = "Unsupported condition type; simulation fails closed: " + c.Condition
		return trace
	}
}


type SimulationScenario struct {
    Events []events.Event `json:"events,omitempty"`
    TimeZone string `json:"time_zone,omitempty"`
}

// DryRunScenario evaluates configured trigger types against supplied synthetic
// events and the requested clock time. It only computes a trace: no action is
// dispatched, no automation run is persisted, and no entity is mutated.
func (s *Simulator) DryRunScenario(ctx context.Context, a *domauto.Automation, evalTime time.Time, scenario SimulationScenario) (*DryRunResult, error) {
    if a == nil { return nil, fmt.Errorf("automation: scenario requires an automation") }
    location := time.Local
    if scenario.TimeZone != "" {
        loaded, err := time.LoadLocation(scenario.TimeZone)
        if err != nil { return nil, fmt.Errorf("automation: invalid scenario time zone: %w", err) }
        location = loaded
    }
    if evalTime.IsZero() { evalTime = time.Now() }
    evalTime = evalTime.In(location)
    evaluator := NewEvaluator()
    matched := make(map[string]bool, len(a.Triggers)*2)
    result := &DryRunResult{
        AutomationID: a.ID,
        EvaluatedAt: evalTime,
        TriggersEvaluated: true,
        TriggerTraces: make([]TriggerTrace, 0, len(a.Triggers)),
        Traces: make([]ConditionTrace, 0, len(a.Conditions)),
        Actions: []domauto.Action{},
    }
    anyTriggerMatched := false
    for _, trigger := range a.Triggers {
        trace := TriggerTrace{TriggerID: trigger.ID, Platform: trigger.Platform}
        switch trigger.Platform {
        case "time":
            trace.Matched = evaluator.EvaluateTimeTrigger(trigger, evalTime)
            if trace.Matched { trace.Reason = "Configured local time and weekday match the scenario clock" } else { trace.Reason = "Configured local time or weekday does not match the scenario clock" }
        case "sun":
            if s.sun == nil {
                trace.Reason = "Solar trigger cannot be evaluated: home coordinates are not configured"
                result.Warnings = append(result.Warnings, "Solar trigger skipped because the SunEngine is unavailable.")
            } else {
                position := s.sun.Calculate(evalTime)
                target := position.Sunrise
                if trigger.EventType == "sunset" { target = position.Sunset }
                delta := evalTime.Sub(target)
                if delta < 0 { delta = -delta }
                trace.Matched = !target.IsZero() && delta < time.Minute
                trace.Reason = "Solar trigger compared against calculated sunrise or sunset"
            }
        default:
            for _, event := range scenario.Events {
                if evaluator.EvaluateTrigger(trigger, event) {
                    trace.Matched = true
                    trace.EventID = event.ID
                    trace.Reason = "Matched supplied event " + string(event.Type)
                    break
                }
            }
            if !trace.Matched && trace.Reason == "" {
                trace.Reason = "No supplied event matched this trigger"
            }
        }
        key := trigger.ID
        if key == "" { key = trigger.Platform }
        if trace.Matched {
            anyTriggerMatched = true
            matched[key] = true
        }
        result.TriggerTraces = append(result.TriggerTraces, trace)
    }

    allConditionsPassed := true
    for _, condition := range a.Conditions {
        trace := s.evaluateCondition(ctx, condition, evalTime, matched)
        result.Traces = append(result.Traces, trace)
        if !trace.Passed { allConditionsPassed = false }
    }
    result.Passed = a.Enabled && anyTriggerMatched && allConditionsPassed
    if !a.Enabled {
        result.Warnings = append(result.Warnings, "The automation is disabled; actions will not execute.")
    }
    if !anyTriggerMatched {
        result.Warnings = append(result.Warnings, "No configured trigger matched the supplied events or scenario time.")
    }
    if a.Enabled && anyTriggerMatched && allConditionsPassed {
        result.Actions = append(result.Actions, a.Actions...)
    }
    return result, nil
}

func (s *Simulator) getEntity(ctx context.Context, key string) (*entity.Entity, error) {
	if s.entities == nil {
		return nil, fmt.Errorf("entity repo not configured")
	}
	return s.entities.GetByKey(ctx, key)
}

func countPassed(traces []ConditionTrace) int {
	cnt := 0
	for _, t := range traces {
		if t.Passed {
			cnt++
		}
	}
	return cnt
}
