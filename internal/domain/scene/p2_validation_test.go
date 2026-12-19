package scene_test

import (
	"testing"

	"github.com/domus-hub/domus/internal/domain/scene"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSceneValidate_Strict(t *testing.T) {
	valid := &scene.Scene{Name: "x", Actions: []scene.Action{{EntityKey: "light.a", Service: "turn_on"}}}
	require.NoError(t, valid.Validate())
	for name, actions := range map[string][]scene.Action{
		"empty entity":  {{EntityKey: "", Service: "turn_on"}},
		"no domain":     {{EntityKey: "light", Service: "turn_on"}},
		"empty service": {{EntityKey: "light.a", Service: ""}},
		"duplicate": {
			{EntityKey: "light.a", Service: "turn_on"},
			{EntityKey: "light.a", Service: "turn_off"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			assert.Error(t, (&scene.Scene{Name: "x", Actions: actions}).Validate())
		})
	}
}
