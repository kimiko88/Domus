package notification

import (
	"testing"

	"github.com/domus-hub/domus/internal/domain/medicine"
)

func TestMedicineIntakePushAudienceSeparatesActionButtons(t *testing.T) {
	therapy := &medicine.Therapy{
		ID: "therapy-1", MedicineID: "med-1", MedicineName: "Farmaco",
		AssignedUserID: "assigned-user", AssignedName: "Anna", Dose: "1 compressa",
		NotifyFamily: true,
	}
	intake := &medicine.TherapyIntake{
		ID: "intake-1", TherapyID: "therapy-1",
		ScheduledDate: "2026-12-11", ScheduledTime: "08:00", Status: medicine.IntakePending,
	}

	_, _, assignedData, assignedOK := medicineIntakePushForUser(therapy, intake, "assigned-user")
	if !assignedOK || assignedData["kind"] != "medicine_intake_due" {
		t.Fatalf("assigned member must receive the actionable notification: %+v", assignedData)
	}
	if _, ok := assignedData["actions"]; !ok {
		t.Fatal("assigned member notification must contain action buttons")
	}
	if assignedData["therapy_id"] != therapy.ID || assignedData["intake_id"] != intake.ID {
		t.Fatalf("assigned notification does not contain its own intake reference: %+v", assignedData)
	}

	_, _, familyData, familyOK := medicineIntakePushForUser(therapy, intake, "other-family-member")
	if !familyOK || familyData["kind"] != "medicine_intake_family_notice" {
		t.Fatalf("other family member should receive an informational notice: %+v", familyData)
	}
	for _, forbidden := range []string{"actions", "therapy_id", "intake_id", "assigned_user_id"} {
		if _, exists := familyData[forbidden]; exists {
			t.Fatalf("family notice must not expose %q: %+v", forbidden, familyData)
		}
	}

	therapy.NotifyFamily = false
	if _, _, _, shouldSend := medicineIntakePushForUser(therapy, intake, "other-family-member"); shouldSend {
		t.Fatal("non-assignee must not receive a notification when family alerts are disabled")
	}
	if _, _, onlyAssigneeData, shouldSend := medicineIntakePushForUser(therapy, intake, "assigned-user"); !shouldSend || onlyAssigneeData["kind"] != "medicine_intake_due" {
		t.Fatal("assigned member must still receive the actionable reminder")
	}
}
