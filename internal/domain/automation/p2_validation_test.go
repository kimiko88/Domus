package automation_test

import (
	"math"
	"testing"

	"github.com/domus-hub/domus/internal/domain/automation"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func p2Valid() *automation.Automation {
	return &automation.Automation{
		Name:     "p2",
		Triggers: []automation.Trigger{{ID: "t1", Platform: "time", At: "07:30", Days: []int{1, 2}}},
		Actions:  []automation.Action{{Type: "service", Service: "turn_on", TargetEntityKey: "light.a"}},
	}
}

// C20/C34: unknown types and unbounded values are rejected at write time.
func TestValidate_Strict(t *testing.T) {
	require.NoError(t, p2Valid().Validate())
	cases := map[string]func(*automation.Automation){
		"unknown mode":      func(a *automation.Automation) { a.ExecutionMode = "sometimes" },
		"cooldown overflow": func(a *automation.Automation) { a.CooldownSeconds = 1 << 40 },
		"unknown platform":  func(a *automation.Automation) { a.Triggers[0].Platform = "telepathy" },
		"bad clock":         func(a *automation.Automation) { a.Triggers[0].At = "25:99" },
		"bad day":           func(a *automation.Automation) { a.Triggers[0].Days = []int{8} },
		"dup trigger id": func(a *automation.Automation) {
			a.Triggers = append(a.Triggers, automation.Trigger{ID: "t1", Platform: "event", EventType: "x"})
		},
		"unknown condition": func(a *automation.Automation) {
			a.Conditions = []automation.Condition{{Condition: "numeric_sttae", EntityKey: "sensor.t"}}
		},
		"unknown action": func(a *automation.Automation) { a.Actions[0].Type = "explode" },
		"negative delay": func(a *automation.Automation) {
			a.Actions = []automation.Action{{Type: "delay", DelayMs: -5}}
		},
		"delay overflow": func(a *automation.Automation) {
			a.Actions = []automation.Action{{Type: "delay", DelayMs: 1 << 50}}
		},
		"repeat unbounded": func(a *automation.Automation) {
			a.Actions = []automation.Action{{Type: "repeat", Repeat: &automation.RepeatConfig{
				Count: 100000, Sequence: []automation.Action{{Type: "delay", DelayMs: 1}}}}}
		},
		"nan bound": func(a *automation.Automation) {
			nan := math.NaN()
			a.Triggers = []automation.Trigger{{Platform: "numeric_state", EntityKey: "sensor.t", Above: &nan}}
		},
		"deep nesting": func(a *automation.Automation) {
			act := automation.Action{Type: "delay", DelayMs: 1}
			for i := 0; i < 20; i++ {
				act = automation.Action{Type: "parallel", Parallel: []automation.Action{act}}
			}
			a.Actions = []automation.Action{act}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			a := p2Valid()
			mutate(a)
			assert.Error(t, a.Validate())
		})
	}
}
