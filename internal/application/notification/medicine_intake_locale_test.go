package notification

import (
	"strings"
	"testing"
)

func TestLocalizedMedicineIntakeNotificationsAndActions(t *testing.T) {
	locales := []string{"it", "en", "fr", "es", "de", "ru"}
	dueData := map[string]any{
		"kind": "medicine_intake_due",
		"name": "Farmaco di prova",
		"dose": "1 compressa",
		"scheduled_time": "08:30",
	}
	familyData := map[string]any{
		"kind": "medicine_intake_family_notice",
		"name": "Farmaco di prova",
		"dose": "1 compressa",
		"assigned_name": "Anna",
		"scheduled_time": "08:30",
	}
	for _, locale := range locales {
		t.Run(locale, func(t *testing.T) {
			dueTitle, dueBody := localizedWebPushMessage(locale, "fallback", "fallback", dueData)
			if dueTitle == "fallback" || !strings.Contains(dueBody, "Farmaco di prova") || !strings.Contains(dueBody, "08:30") {
				t.Fatalf("unexpected due message for %s: %q / %q", locale, dueTitle, dueBody)
			}
			familyTitle, familyBody := localizedWebPushMessage(locale, "fallback", "fallback", familyData)
			if familyTitle == "fallback" || !strings.Contains(familyBody, "Anna") || !strings.Contains(familyBody, "Farmaco di prova") {
				t.Fatalf("unexpected family message for %s: %q / %q", locale, familyTitle, familyBody)
			}
			actions := localizedMedicineIntakeActions(locale)
			if len(actions) != 2 || actions[0]["action"] != "taken" || actions[1]["action"] != "not_taken" {
				t.Fatalf("invalid intake actions for %s: %+v", locale, actions)
			}
			if actions[0]["title"] == "" || actions[1]["title"] == "" {
				t.Fatalf("empty localized action labels for %s", locale)
			}
		})
	}
}
