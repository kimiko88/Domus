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
