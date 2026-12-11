package notification

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
	_ "time/tzdata"

	domainmedicine "github.com/domus-hub/domus/internal/domain/medicine"
	domainuser "github.com/domus-hub/domus/internal/domain/user"
)

type MedicineRegimenScheduler struct {
	regimens domainmedicine.RegimenRepository
	users domainuser.UserRepository
	push *WebPushService
	interval time.Duration
	logger *slog.Logger
	mu sync.Mutex
	cancel context.CancelFunc
	done chan struct{}
}

func NewMedicineRegimenScheduler(regimens domainmedicine.RegimenRepository, users domainuser.UserRepository, push *WebPushService, interval time.Duration, logger *slog.Logger) *MedicineRegimenScheduler {
	if interval <= 0 { interval = time.Minute }
	if logger == nil { logger = slog.Default() }
	return &MedicineRegimenScheduler{regimens: regimens, users: users, push: push, interval: interval, logger: logger}
}

func (s *MedicineRegimenScheduler) Start(parent context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil { return errors.New("medicine regimen scheduler is already running") }
	if s.regimens == nil || s.users == nil { return nil }
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	s.done = make(chan struct{})
	go s.loop(ctx, s.done)
	return nil
}

func (s *MedicineRegimenScheduler) Stop(ctx context.Context) {
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	if cancel == nil { s.mu.Unlock(); return }
	s.cancel, s.done = nil, nil
	cancel()
	s.mu.Unlock()
	select {
	case <-done:
	case <-ctx.Done():
		s.logger.WarnContext(ctx, "timed out waiting for medicine reminder scheduler shutdown")
	}
}

func (s *MedicineRegimenScheduler) loop(ctx context.Context, done chan struct{}) {
	defer close(done)
	run := func() {
		checkCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
		defer cancel()
		if err := s.Check(checkCtx, time.Now()); err != nil {
			s.logger.WarnContext(checkCtx, "medicine regimen reminder check failed", "error", err)
		}
	}
	run()
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done(): return
		case <-ticker.C: run()
		}
	}
}

// Check materializes one pending intake per scheduled occurrence and notifies
// either the patient alone or all enabled household members. Only the patient
// receives actionable buttons; the confirmation endpoint enforces the same rule.
func medicineIntakeActions(patientUserID, recipientUserID string) []map[string]string {
	if patientUserID == "" || recipientUserID != patientUserID {
		return nil
	}
	return []map[string]string{
		{"action": "taken", "title": "Assunta"},
		{"action": "not_taken", "title": "Non assunta"},
	}
}

func (s *MedicineRegimenScheduler) Check(ctx context.Context, now time.Time) error {
	if s.regimens == nil || s.users == nil { return nil }
	items, err := s.regimens.ListRegimens(ctx)
	if err != nil { return fmt.Errorf("list medicine regimens: %w", err) }
	members, err := s.users.List(ctx)
	if err != nil { return fmt.Errorf("list family members: %w", err) }
	var failures []error

	for _, regimen := range items {
		if regimen == nil || !regimen.Active { continue }
		location, locErr := time.LoadLocation(regimen.Timezone)
		if locErr != nil {
			failures = append(failures, fmt.Errorf("invalid timezone %q for regimen %s: %w", regimen.Timezone, regimen.ID, locErr))
			continue
		}
		localNow := now.In(location)
		today := localNow.Format("2006-01-02")
		if today < regimen.StartsOn || (regimen.EndsOn != nil && today > *regimen.EndsOn) { continue }

		weekday := int(localNow.Weekday())
		if weekday == 0 { weekday = 7 }
		if len(regimen.Schedule.Weekdays) > 0 {
			allowed := false
			for _, day := range regimen.Schedule.Weekdays { if day == weekday { allowed = true; break } }
			if !allowed { continue }
		}

		for _, rawTime := range regimen.Schedule.Times {
			parsed, parseErr := time.Parse("15:04", rawTime)
			if parseErr != nil { continue }
			due := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), parsed.Hour(), parsed.Minute(), 0, 0, location)
			// Skip wall-clock times that do not exist during the spring DST jump.
			if due.In(location).Format("15:04") != rawTime { continue }
			age := localNow.Sub(due)
			// A five-minute grace window covers normal scheduler jitter and restarts
			// without sending stale reminders many hours after the planned dose.
			if age < 0 { continue }
			intake, createErr := s.regimens.CreateOrGetIntake(ctx, &domainmedicine.Intake{
				RegimenID: regimen.ID, DueAt: due.UTC(), Status: domainmedicine.IntakePending,
			})
			if createErr != nil {
				failures = append(failures, fmt.Errorf("create intake for regimen %s: %w", regimen.ID, createErr))
				continue
			}
			if intake.Status != domainmedicine.IntakePending { continue }
			// Record overdue occurrences after a server restart, but don't send stale alerts.
			if age > 5*time.Minute || s.push == nil || !s.push.Enabled() { continue }

			recipients := make([]string, 0, len(members))
			for _, member := range members {
				if member == nil || !member.Enabled || member.IsGuest || member.Role == domainuser.RoleGuest || member.IsGuestExpired() { continue }
				if regimen.DeliveryScope == domainmedicine.DeliveryScopePatient && member.ID != regimen.PatientUserID { continue }
				recipients = append(recipients, member.ID)
			}
			for _, recipientID := range recipients {
				preferences, preferenceErr := s.push.Preferences(ctx, recipientID)
				if preferenceErr != nil {
					failures = append(failures, fmt.Errorf("load medicine intake notification preference for %s: %w", recipientID, preferenceErr))
					continue
				}
				if !preferences.MedicineIntakeAlerts { continue }

				data := map[string]any{
					"kind": "medicine_intake",
					"name": intake.MedicineName,
					"amount": intake.Amount,
					"unit": string(intake.Unit),
					"patient_name": intake.PatientUsername,
					"patient_user_id": intake.PatientUserID,
					"intake_id": intake.ID,
					"url": "/medicines/intake/" + intake.ID,
				}
				actions := medicineIntakeActions(regimen.PatientUserID, recipientID)
				key := "medicine:intake:" + intake.ID
				if sendErr := s.push.SendOnceWithActions(ctx, recipientID, key, "Promemoria farmaco", intake.MedicineName, "medicine_intake_alerts", data, actions); sendErr != nil {
					failures = append(failures, fmt.Errorf("send medicine reminder to %s for intake %s: %w", recipientID, intake.ID, sendErr))
				}
			}
		}
	}
	return errors.Join(failures...)
}
