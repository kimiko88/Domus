package entity

import "testing"

func TestValidCommand(t *testing.T) {
	cases := []struct {
		domain, entDomain, service string
		want                       bool
	}{
		{"light", "light", "turn_on", true},
		{"", "light", "set_brightness", true},
		{"lock", "light", "unlock", false},
		{"", "light", "unlock", false},
		{"lock", "lock", "unlock", true},
		{"", "alarm_control_panel", "disarm", true},
		{"", "switch", "disarm", false},
		{"light", "light", "turn_on; rm", false},
		{"light", "light", "", false},
		{"light", "switch", "turn_on", false},
	}
	for _, c := range cases {
		if got := ValidCommand(c.domain, c.entDomain, c.service); got != c.want {
			t.Errorf("ValidCommand(%q,%q,%q)=%v want %v", c.domain, c.entDomain, c.service, got, c.want)
		}
	}
}
