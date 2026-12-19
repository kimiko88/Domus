package entity

import "regexp"

var serviceNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// ValidCommand reports whether a client-supplied (domain, service) pair
// may be dispatched to an entity of entDomain (SEC-15). The domain, when
// supplied, must match the entity's own domain; the service must be a
// plain identifier; lock/alarm verbs are only valid on their own domain
// so a light controller cannot unlock a door by naming the service.
func ValidCommand(domain, entDomain, service string) bool {
	if domain != "" && domain != entDomain {
		return false
	}
	if !serviceNamePattern.MatchString(service) {
		return false
	}
	switch service {
	case "lock", "unlock":
		return entDomain == "lock"
	case "arm", "arm_away", "arm_home", "arm_night", "disarm":
		return entDomain == "alarm_control_panel"
	}
	return true
}
