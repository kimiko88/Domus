package template_entity_test

import (
	"testing"

	"github.com/domus-hub/domus/internal/domain/template_entity"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTemplateValidate_Strict(t *testing.T) {
	valid := &template_entity.TemplateEntity{ID: "1", EntityID: "sensor.total", StateTemplate: "{{ 1 }}",
		SourceEntityIDs: []string{"sensor.a"}}
	require.NoError(t, valid.Validate())
	assert.Equal(t, "sensor", valid.Domain)
	for name, e := range map[string]*template_entity.TemplateEntity{
		"bad id":       {ID: "1", EntityID: "sensor", StateTemplate: "x"},
		"extra dot":    {ID: "1", EntityID: "a.b.c", StateTemplate: "x"},
		"domain clash": {ID: "1", EntityID: "sensor.total", Domain: "light", StateTemplate: "x"},
		"bad source":   {ID: "1", EntityID: "sensor.total", StateTemplate: "x", SourceEntityIDs: []string{"nope"}},
		"dup source":   {ID: "1", EntityID: "sensor.total", StateTemplate: "x", SourceEntityIDs: []string{"sensor.a", "sensor.a"}},
		"uppercase id": {ID: "1", EntityID: "Sensor.Total", StateTemplate: "x"},
	} {
		t.Run(name, func(t *testing.T) { assert.Error(t, e.Validate()) })
	}
}
