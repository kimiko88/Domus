package notification

import (
	"testing"

	domainmedicine "github.com/domus-hub/domus/internal/domain/medicine"
)

func TestMedicineIntakePushForUser_OnlyAssignedRecipientGetsActions(t *testing.T) {
	therapy := &domainmedicine.Therapy{
		ID:             "therapy-anna",
		MedicineID:     "medicine-1",
		MedicineName:   "Farmaco di prova",
		AssignedUserID: "member-anna",
		AssignedName:   "Anna",
		Dose:           "1 compressa",
		NotifyFamily:   true,
	}
	intake := &domainmedicine.TherapyIntake{
		ID:            "intake-1",
		TherapyID:     therapy.ID,
		ScheduledDate: "2026-12-11",
		ScheduledTime: "08:00",
		Status:        domainmedicine.IntakePending,
	}

	t.Run("assigned member receives actionable notification", func(t *testing.T) {
		_, _, data, ok := medicineIntakePushForUser(therapy, intake, "member-anna")
		if !ok {
			t.Fatal("assigned member should receive the reminder")
		}
		if data["kind"] != "medicine_intake_due" {
			t.Fatalf("assigned notification kind = %v, want medicine_intake_due", data["kind"])
		}
		if data["therapy_id"] != therapy.ID || data["intake_id"] != intake.ID {
			t.Fatalf("assigned notification is missing the action references: %+v", data)
		}
		actions, ok := data["actions"].([]map[string]string)
		if !ok || len(actions) != 2 {
			t.Fatalf("assigned notification actions = %#v, want two actions", data["actions"])
		}
		if actions[0]["action"] != domainmedicine.IntakeTaken ||
			actions[1]["action"] != domainmedicine.IntakeNotTaken {
			t.Fatalf("unexpected intake actions: %+v", actions)
		}
	})

	t.Run("other family members receive information without action payload", func(t *testing.T) {
		_, _, data, ok := medicineIntakePushForUser(therapy, intake, "member-luca")
		if !ok {
			t.Fatal("family member should receive the informational reminder when notify_family is enabled")
		}
		if data["kind"] != "medicine_intake_family_notice" {
			t.Fatalf("family notification kind = %v, want medicine_intake_family_notice", data["kind"])
		}
		for _, key := range []string{"actions", "therapy_id", "intake_id", "assigned_user_id"} {
			if _, exists := data[key]; exists {
				t.Fatalf("informational family notification must not contain %q: %+v", key, data)
			}
		}
	})

	t.Run("other family members receive nothing when family notifications are disabled", func(t *testing.T) {
		privateTherapy := *therapy
		privateTherapy.NotifyFamily = false
		if _, _, _, ok := medicineIntakePushForUser(&privateTherapy, intake, "member-luca"); ok {
			t.Fatal("unassigned family member should not receive a reminder when notify_family is disabled")
		}
	})

	t.Run("assigned member still receives a reminder when family notices are disabled", func(t *testing.T) {
		privateTherapy := *therapy
		privateTherapy.NotifyFamily = false
		_, _, data, ok := medicineIntakePushForUser(&privateTherapy, intake, "member-anna")
		if !ok || data["kind"] != "medicine_intake_due" {
			t.Fatalf("assigned member reminder should remain actionable: ok=%v data=%+v", ok, data)
		}
	})
}
