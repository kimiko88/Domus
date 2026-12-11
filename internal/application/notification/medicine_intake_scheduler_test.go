package notification

import (
	"context"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/domain/medicine"
)

type medicineIntakeSchedulerRepoStub struct {
	therapies []*medicine.Therapy
	created   int
}

func (s *medicineIntakeSchedulerRepoStub) ListTherapies(context.Context, string) ([]*medicine.Therapy, error) {
	return s.therapies, nil
}
func (s *medicineIntakeSchedulerRepoStub) GetTherapy(context.Context, string) (*medicine.Therapy, error) {
	return nil, medicine.ErrTherapyNotFound
}
func (s *medicineIntakeSchedulerRepoStub) SaveTherapy(context.Context, *medicine.Therapy) error { return nil }
func (s *medicineIntakeSchedulerRepoStub) DeleteTherapy(context.Context, string) error { return nil }
func (s *medicineIntakeSchedulerRepoStub) ListActiveTherapies(context.Context, string) ([]*medicine.Therapy, error) {
	return s.therapies, nil
}
func (s *medicineIntakeSchedulerRepoStub) CreateIntakeIfAbsent(_ context.Context, therapyID, date, scheduledTime string) (*medicine.TherapyIntake, bool, error) {
	s.created++
	return &medicine.TherapyIntake{
		ID: "intake-1", TherapyID: therapyID,
		ScheduledDate: date, ScheduledTime: scheduledTime, Status: medicine.IntakePending,
	}, true, nil
}
func (s *medicineIntakeSchedulerRepoStub) GetIntake(context.Context, string) (*medicine.TherapyIntake, error) {
	return nil, medicine.ErrIntakeNotFound
}
func (s *medicineIntakeSchedulerRepoStub) ListIntakes(context.Context, string) ([]*medicine.TherapyIntake, error) {
	return nil, nil
}
func (s *medicineIntakeSchedulerRepoStub) ResolveIntake(context.Context, string, string, string) (*medicine.TherapyIntake, error) {
	return nil, medicine.ErrIntakeNotFound
}

func TestReminderScheduler_RecordsDueDoseEvenWhenPushIsUnavailable(t *testing.T) {
	location, err := time.LoadLocation("Europe/Rome")
	if err != nil { t.Fatalf("load Europe/Rome: %v", err) }
	now := time.Now().In(location)
	scheduledTime := now.Add(-4 * time.Minute).Format("15:04")
	repo := &medicineIntakeSchedulerRepoStub{
		therapies: []*medicine.Therapy{{
			ID: "therapy-1", MedicineID: "med-1", MedicineName: "Farmaco",
			AssignedUserID: "family-member", Dose: "1 compressa",
			Times: []string{scheduledTime}, StartDate: now.Format("2006-01-02"),
			EndDate: now.Format("2006-01-02"), Active: true,
		}},
	}

	scheduler := NewReminderScheduler(nil, nil, nil, nil, time.Minute, nil).WithMedicineTherapies(repo)
	if err := scheduler.Check(context.Background()); err != nil {
		t.Fatalf("check reminders without web push: %v", err)
	}
	if repo.created != 1 {
		t.Fatalf("overdue dose should be retained for in-app confirmation even without push, got %d records", repo.created)
	}
}
