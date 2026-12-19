// Package automation defines the automation domain models, DSL, and repository interface.
package automation

import (
	"errors"
	"fmt"
	"math"
	"strings"
	"time"
)

var (
	ErrAutomationNotFound = errors.New("automation: not found")
	ErrInvalidName        = errors.New("automation: name cannot be empty")
	ErrMissingTriggers    = errors.New("automation: at least one trigger is required")
	ErrMissingActions     = errors.New("automation: at least one action is required")
)

const (
	RunStatusRunning   = "running"
	RunStatusCompleted = "completed"
	RunStatusFailed    = "failed"
	RunStatusSkipped   = "skipped"
)

// Trigger defines a condition source that causes an automation to evaluate.
type Trigger struct {
	ID         string   `json:"id,omitempty"` // Unique trigger identifier (e.g. "movimento", "timeout")
	Platform   string   `json:"platform"`     // "state", "numeric_state", "time", "sun", "geofence", "event"
	EntityKey  string   `json:"entity_key,omitempty"`
	Attribute  string   `json:"attribute,omitempty"` // Optional numeric attribute, e.g. current_temperature
	From       string   `json:"from,omitempty"`
	To         string   `json:"to,omitempty"`
	Above      *float64 `json:"above,omitempty"`
	Below      *float64 `json:"below,omitempty"`
	At         string   `json:"at,omitempty"`   // "07:30:00"
	Days       []int    `json:"days,omitempty"` // ISO weekdays: Monday=1 through Sunday=7; empty means every day
	EventType  string   `json:"event_type,omitempty"`
	ForSeconds int      `json:"for_seconds,omitempty"`
}

// Condition defines a filter that must evaluate to true for actions to execute.
type Condition struct {
	Condition  string      `json:"condition"` // "state", "numeric_state", "time", "and", "or", "not", "trigger"
	TriggerID  string      `json:"trigger_id,omitempty"`
	EntityKey  string      `json:"entity_key,omitempty"`
	Attribute  string      `json:"attribute,omitempty"` // Numeric attribute to inspect, e.g. current_temperature
	State      string      `json:"state,omitempty"`
	Above      *float64    `json:"above,omitempty"`
	Below      *float64    `json:"below,omitempty"`
	After      string      `json:"after,omitempty"`  // "HH:MM:SS"
	Before     string      `json:"before,omitempty"` // "HH:MM:SS"
	Conditions []Condition `json:"conditions,omitempty"`
}

// ChooseBranch defines a conditional execution branch within a choose action.
type ChooseBranch struct {
	Conditions []Condition `json:"conditions"`
	Sequence   []Action    `json:"sequence"`
}

// RepeatConfig defines loop configurations for repeat action.
type RepeatConfig struct {
	Count    int         `json:"count,omitempty"`
	While    []Condition `json:"while,omitempty"`
	Until    []Condition `json:"until,omitempty"`
	Sequence []Action    `json:"sequence"`
}

// Action defines an operation performed when triggers and conditions pass.
type Action struct {
	Type            string         `json:"type"`              // "service", "delay", "event", "choose", "if", "repeat", "parallel"
	Service         string         `json:"service,omitempty"` // "turn_on", "turn_off", "toggle"
	TargetEntityKey string         `json:"target_entity_key,omitempty"`
	Profile         string         `json:"profile,omitempty"` // climate profile: comfort, eco, night, away
	Temperature     *float64       `json:"temperature,omitempty"`
	DurationMinutes int            `json:"duration_minutes,omitempty"` // restore previous setpoint after this many minutes
	Params          map[string]any `json:"params,omitempty"`
	DelayMs         int            `json:"delay_ms,omitempty"`
	EventType       string         `json:"event_type,omitempty"`
	EventPayload    map[string]any `json:"event_payload,omitempty"`
	Choose          []ChooseBranch `json:"choose,omitempty"`
	Default         []Action       `json:"default,omitempty"`
	If              []Condition    `json:"if,omitempty"`
	Then            []Action       `json:"then,omitempty"`
	Else            []Action       `json:"else,omitempty"`
	Repeat          *RepeatConfig  `json:"repeat,omitempty"`
	Parallel        []Action       `json:"parallel,omitempty"`
}

// Automation represents an event-driven automation rule.
type Automation struct {
	ID              string      `json:"id"`
	Name            string      `json:"name"`
	Description     string      `json:"description,omitempty"`
	Enabled         bool        `json:"enabled"`
	Triggers        []Trigger   `json:"triggers"`
	Conditions      []Condition `json:"conditions"`
	Actions         []Action    `json:"actions"`
	ExecutionMode   string      `json:"execution_mode"` // "single", "restart", "queued", "parallel"
	CooldownSeconds int         `json:"cooldown_seconds"`
	LastRunAt       *time.Time  `json:"last_run_at,omitempty"`
	LastStatus      string      `json:"last_status,omitempty"`
	CreatedAt       time.Time   `json:"created_at"`
	UpdatedAt       time.Time   `json:"updated_at"`
}

// Validation bounds (C20/C34): rules are user input persisted as JSON and
// executed against physical devices, so unknown types, unbounded nesting,
// repeat counts and delays are rejected at write time instead of being
// silently ignored (or overflowing time.Duration) at run time.
const (
	MaxTriggers        = 64
	MaxConditions      = 256
	MaxActions         = 512
	MaxNestingDepth    = 8
	MaxRepeatCount     = 1000
	MaxDelayMs         = 24 * 60 * 60 * 1000
	MaxCooldownSeconds = 24 * 60 * 60
)

// Validate checks the automation rule invariants.
func (a *Automation) Validate() error {
	if strings.TrimSpace(a.Name) == "" {
		return ErrInvalidName
	}
	if len(a.Triggers) == 0 {
		return ErrMissingTriggers
	}
	if len(a.Triggers) > MaxTriggers {
		return fmt.Errorf("automation: at most %d triggers allowed", MaxTriggers)
	}
	if len(a.Actions) == 0 {
		return ErrMissingActions
	}
	if a.ExecutionMode == "" {
		a.ExecutionMode = "single"
	}
	switch a.ExecutionMode {
	case "single", "restart", "queued", "parallel":
	default:
		return fmt.Errorf("automation: unknown execution_mode %q", a.ExecutionMode)
	}
	if a.CooldownSeconds < 0 || a.CooldownSeconds > MaxCooldownSeconds {
		return fmt.Errorf("automation: cooldown_seconds must be between 0 and %d", MaxCooldownSeconds)
	}
	seenTriggerIDs := make(map[string]struct{})
	for _, trigger := range a.Triggers {
		if trigger.ID != "" {
			if _, dup := seenTriggerIDs[trigger.ID]; dup {
				return fmt.Errorf("automation: duplicate trigger id %q", trigger.ID)
			}
			seenTriggerIDs[trigger.ID] = struct{}{}
		}
		if err := validateTrigger(trigger); err != nil {
			return err
		}
	}
	condCount := 0
	for _, cond := range a.Conditions {
		if err := validateCondition(cond, 0, &condCount); err != nil {
			return err
		}
	}
	actionCount := 0
	return validateActions(a.Actions, 0, &actionCount)
}

func validateTrigger(trigger Trigger) error {
	if trigger.ForSeconds < 0 || trigger.ForSeconds > 24*60*60 {
		return errors.New("automation: trigger for_seconds must be between 0 and 86400")
	}
	if trigger.ForSeconds > 0 && trigger.Platform != "state" && trigger.Platform != "numeric_state" {
		return errors.New("automation: for_seconds is supported only by state and numeric_state triggers")
	}
	if trigger.From != "" && trigger.Platform != "state" {
		return errors.New("automation: from is supported only by state triggers")
	}
	switch trigger.Platform {
	case "state":
		if strings.TrimSpace(trigger.EntityKey) == "" {
			return errors.New("automation: state trigger requires entity_key")
		}
	case "numeric_state":
		if strings.TrimSpace(trigger.EntityKey) == "" {
			return errors.New("automation: numeric_state trigger requires entity_key")
		}
		if trigger.Above == nil && trigger.Below == nil {
			return errors.New("automation: numeric_state trigger requires above or below")
		}
		if err := validateNumericBounds(trigger.Above, trigger.Below); err != nil {
			return err
		}
	case "time":
		if !validClock(trigger.At) {
			return fmt.Errorf("automation: time trigger at %q must be HH:MM or HH:MM:SS", trigger.At)
		}
		seenDays := make(map[int]struct{})
		for _, day := range trigger.Days {
			if day < 1 || day > 7 {
				return fmt.Errorf("automation: time trigger day %d must be ISO weekday 1-7", day)
			}
			if _, dup := seenDays[day]; dup {
				return fmt.Errorf("automation: duplicate time trigger day %d", day)
			}
			seenDays[day] = struct{}{}
		}
	case "sun":
		if trigger.EventType != "sunrise" && trigger.EventType != "sunset" {
			return errors.New("automation: sun trigger event_type must be sunrise or sunset")
		}
	case "geofence":
		if trigger.EventType != "enter_home" && trigger.EventType != "leave_home" {
			return errors.New("automation: geofence trigger event_type must be enter_home or leave_home")
		}
	case "event":
		if strings.TrimSpace(trigger.EventType) == "" {
			return errors.New("automation: event trigger requires event_type")
		}
	default:
		return fmt.Errorf("automation: unknown trigger platform %q", trigger.Platform)
	}
	return nil
}

func validClock(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return false
	}
	if _, err := time.Parse("15:04:05", v); err == nil {
		return true
	}
	_, err := time.Parse("15:04", v)
	return err == nil
}

func validateNumericBounds(above, below *float64) error {
	for _, v := range []*float64{above, below} {
		if v != nil && (math.IsNaN(*v) || math.IsInf(*v, 0)) {
			return errors.New("automation: numeric bounds must be finite")
		}
	}
	if above != nil && below != nil && *above >= *below {
		return errors.New("automation: numeric above must be below the below bound")
	}
	return nil
}

func validateCondition(cond Condition, depth int, count *int) error {
	if depth > MaxNestingDepth {
		return fmt.Errorf("automation: conditions nested deeper than %d", MaxNestingDepth)
	}
	*count++
	if *count > MaxConditions {
		return fmt.Errorf("automation: at most %d conditions allowed", MaxConditions)
	}
	switch cond.Condition {
	case "state":
		if strings.TrimSpace(cond.EntityKey) == "" || cond.State == "" {
			return errors.New("automation: state condition requires entity_key and state")
		}
	case "numeric_state":
		if strings.TrimSpace(cond.EntityKey) == "" {
			return errors.New("automation: numeric_state condition requires entity_key")
		}
		if cond.Above == nil && cond.Below == nil {
			return errors.New("automation: numeric_state condition requires above or below")
		}
		if err := validateNumericBounds(cond.Above, cond.Below); err != nil {
			return err
		}
	case "time":
		if cond.After != "" && !validClock(cond.After) {
			return fmt.Errorf("automation: time condition after %q must be HH:MM or HH:MM:SS", cond.After)
		}
		if cond.Before != "" && !validClock(cond.Before) {
			return fmt.Errorf("automation: time condition before %q must be HH:MM or HH:MM:SS", cond.Before)
		}
	case "trigger":
		if strings.TrimSpace(cond.TriggerID) == "" {
			return errors.New("automation: trigger condition requires trigger_id")
		}
	case "and", "or", "not":
		if len(cond.Conditions) == 0 {
			return fmt.Errorf("automation: %s condition requires child conditions", cond.Condition)
		}
		for _, sub := range cond.Conditions {
			if err := validateCondition(sub, depth+1, count); err != nil {
				return err
			}
		}
	default:
		return fmt.Errorf("automation: unknown condition %q", cond.Condition)
	}
	return nil
}

func validateActions(actions []Action, depth int, count *int) error {
	if depth > MaxNestingDepth {
		return fmt.Errorf("automation: actions nested deeper than %d", MaxNestingDepth)
	}
	for _, act := range actions {
		*count++
		if *count > MaxActions {
			return fmt.Errorf("automation: at most %d actions allowed", MaxActions)
		}
		if err := validateAction(act, depth, count); err != nil {
			return err
		}
	}
	return nil
}

func validateAction(act Action, depth int, count *int) error {
	switch act.Type {
	case "service":
		if strings.TrimSpace(act.Service) == "" || strings.TrimSpace(act.TargetEntityKey) == "" {
			return errors.New("automation: service action requires service and target_entity_key")
		}
	case "delay":
		if act.DelayMs < 0 || act.DelayMs > MaxDelayMs {
			return fmt.Errorf("automation: delay_ms must be between 0 and %d", MaxDelayMs)
		}
	case "event":
		if strings.TrimSpace(act.EventType) == "" {
			return errors.New("automation: event action requires event_type")
		}
	case "climate_profile":
		if strings.TrimSpace(act.TargetEntityKey) == "" {
			return errors.New("automation: climate_profile action requires target_entity_key")
		}
		if act.DurationMinutes < 0 || act.DurationMinutes > 1440 {
			return errors.New("automation: climate_profile duration_minutes must be between 0 and 1440")
		}
		if act.Temperature != nil && (math.IsNaN(*act.Temperature) || math.IsInf(*act.Temperature, 0) || *act.Temperature < 5 || *act.Temperature > 35) {
			return errors.New("automation: climate_profile temperature must be between 5 and 35")
		}
	case "choose":
		if len(act.Choose) == 0 {
			return errors.New("automation: choose action requires at least one branch")
		}
		condCount := 0
		for _, branch := range act.Choose {
			if len(branch.Sequence) == 0 {
				return errors.New("automation: choose branch requires a sequence")
			}
			for _, cond := range branch.Conditions {
				if err := validateCondition(cond, depth+1, &condCount); err != nil {
					return err
				}
			}
			if err := validateActions(branch.Sequence, depth+1, count); err != nil {
				return err
			}
		}
		return validateActions(act.Default, depth+1, count)
	case "if", "if_then_else":
		if len(act.Then) == 0 {
			return errors.New("automation: if action requires a then sequence")
		}
		condCount := 0
		for _, cond := range act.If {
			if err := validateCondition(cond, depth+1, &condCount); err != nil {
				return err
			}
		}
		if err := validateActions(act.Then, depth+1, count); err != nil {
			return err
		}
		return validateActions(act.Else, depth+1, count)
	case "repeat":
		if act.Repeat == nil || len(act.Repeat.Sequence) == 0 {
			return errors.New("automation: repeat action requires a sequence")
		}
		if act.Repeat.Count < 0 || act.Repeat.Count > MaxRepeatCount {
			return fmt.Errorf("automation: repeat count must be between 0 and %d", MaxRepeatCount)
		}
		if act.Repeat.Count == 0 && len(act.Repeat.While) == 0 && len(act.Repeat.Until) == 0 {
			return errors.New("automation: repeat requires count, while, or until")
		}
		condCount := 0
		for _, cond := range append(append([]Condition{}, act.Repeat.While...), act.Repeat.Until...) {
			if err := validateCondition(cond, depth+1, &condCount); err != nil {
				return err
			}
		}
		return validateActions(act.Repeat.Sequence, depth+1, count)
	case "parallel":
		if len(act.Parallel) == 0 {
			return errors.New("automation: parallel action requires actions")
		}
		return validateActions(act.Parallel, depth+1, count)
	default:
		return fmt.Errorf("automation: unknown action type %q", act.Type)
	}
	return nil
}

// AutomationRun records a single execution of an automation.
type AutomationRun struct {
	ID             string     `json:"id"`
	AutomationID   string     `json:"automation_id"`
	StartedAt      time.Time  `json:"started_at"`
	FinishedAt     *time.Time `json:"finished_at,omitempty"`
	Status         string     `json:"status"`          // "running", "completed", "failed", "skipped"
	TriggerContext string     `json:"trigger_context"` // JSON string
	Log            string     `json:"log"`
	DurationMs     int64      `json:"duration_ms"`
}

// Complete marks the run as finished.
func (r *AutomationRun) Complete(finishedAt time.Time, log string) {
	r.FinishedAt = &finishedAt
	r.Status = RunStatusCompleted
	r.Log = log
	r.DurationMs = finishedAt.Sub(r.StartedAt).Milliseconds()
}

// Fail marks the run as failed.
func (r *AutomationRun) Fail(finishedAt time.Time, errMsg string) {
	r.FinishedAt = &finishedAt
	r.Status = RunStatusFailed
	r.Log = errMsg
	r.DurationMs = finishedAt.Sub(r.StartedAt).Milliseconds()
}
