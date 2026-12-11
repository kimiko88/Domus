package notification

import (
	"strings"
	"testing"
)

func TestLocalizedWebPushMedicineExpiryAndIntakeRemainDistinct(t *testing.T) {
	expiryTitle, expiryBody := localizedWebPushMessage("en", "Medicine expiry reminder", "Original body", map[string]any{
		"kind": "medicine_expiry",
		"name": "Test medicine",
		"days_remaining": 3,
	})
	if expiryTitle != "Medicine expiry reminder" || !strings.Contains(expiryBody, "expires in 3 days") {
		t.Fatalf("unexpected medicine expiry localization: title=%q body=%q", expiryTitle, expiryBody)
	}

	intakeTitle, intakeBody := localizedWebPushMessage("en", "Medicine reminder", "Original body", map[string]any{
		"kind": "medicine_intake",
		"name": "Test medicine",
		"amount": 1.0,
		"unit": "tablet",
		"patient_name": "Alex",
	})
	if intakeTitle != "Medicine reminder" {
		t.Fatalf("unexpected medicine intake title: %q", intakeTitle)
	}
	for _, expected := range []string{"Alex", "1 tablet", "Test medicine"} {
		if !strings.Contains(intakeBody, expected) {
			t.Fatalf("medicine intake body %q does not contain %q", intakeBody, expected)
		}
	}
}

func TestMedicineIntakeActionButtonsAreExclusiveToAssignedPatient(t *testing.T) {
	patientActions := medicineIntakeActions("patient-1", "patient-1")
	if len(patientActions) != 2 || patientActions[0]["action"] != "taken" || patientActions[1]["action"] != "not_taken" {
		t.Fatalf("assigned patient should receive taken/not-taken actions, got %#v", patientActions)
	}
	for _, recipient := range []string{"family-1", "family-2", "guest-1", ""} {
		if actions := medicineIntakeActions("patient-1", recipient); len(actions) != 0 {
			t.Fatalf("non-patient recipient %q must not receive confirmation actions: %#v", recipient, actions)
		}
	}
}

func TestLocalizedMedicineIntakeActionsPreserveAvailableLanguages(t *testing.T) {
	actions := []map[string]string{{"action": "taken", "title": "Assunta"}, {"action": "not_taken", "title": "Non assunta"}}
	cases := map[string][]string{
		"it": {"Assunta", "Non assunta"},
		"en": {"Taken", "Not taken"},
		"fr": {"Prise", "Non prise"},
		"es": {"Tomada", "No tomada"},
		"de": {"Eingenommen", "Nicht eingenommen"},
		"ru": {"Принято", "Не принято"},
	}
	for locale, want := range cases {
		got := localizedWebPushActions(locale, actions)
		if len(got) != 2 || got[0]["title"] != want[0] || got[1]["title"] != want[1] {
			t.Errorf("unexpected localized actions for %s: %#v", locale, got)
		}
	}
}
