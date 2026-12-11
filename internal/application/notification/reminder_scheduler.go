// Package notification includes server-side household expiry and stock reminder scheduling.
package notification

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	_ "time/tzdata"
	"time"

	domainchore "github.com/domus-hub/domus/internal/domain/chore"
	"github.com/domus-hub/domus/internal/domain/events"
	domainhome "github.com/domus-hub/domus/internal/domain/homecare"
	domainmedicine "github.com/domus-hub/domus/internal/domain/medicine"
	domainnotification "github.com/domus-hub/domus/internal/domain/notification"
	domainpantry "github.com/domus-hub/domus/internal/domain/pantry"
)

type ReminderScheduler struct {
	push       *WebPushService
	chores     domainchore.Repository
	homeCare   domainhome.Repository
	bus        events.Bus
	medicines  domainmedicine.Repository
	pantry     domainpantry.PantryRepository
	therapies  domainmedicine.TherapyRepository
	interval   time.Duration
	logger     *slog.Logger
	mu         sync.Mutex
	cancel     context.CancelFunc
	done       chan struct{}
}

func NewReminderScheduler(push *WebPushService, chores domainchore.Repository, medicines domainmedicine.Repository, pantry domainpantry.PantryRepository, interval time.Duration, logger *slog.Logger) *ReminderScheduler {
	if interval <= 0 { interval = time.Hour }
	if logger == nil { logger = slog.Default() }
	return &ReminderScheduler{push: push, chores: chores, medicines: medicines, pantry: pantry, interval: interval, logger: logger}
}

// WithMedicineTherapies attaches the medication plan repository without changing
// the scheduler constructor used by existing integrations.
func (s *ReminderScheduler) WithMedicineTherapies(repo domainmedicine.TherapyRepository) *ReminderScheduler {
	s.therapies = repo
	return s
}

// WithHomeCare enables the 30, 7 and 1 day maintenance reminders.
func (s *ReminderScheduler) WithHomeCare(repo domainhome.Repository) *ReminderScheduler {
	s.homeCare = repo
	return s
}

func (s *ReminderScheduler) WithEventBus(bus events.Bus) *ReminderScheduler {
    s.bus = bus
    return s
}

func (s *ReminderScheduler) Start(parent context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancel != nil { return errors.New("web push reminder scheduler is already running") }
	if (s.push == nil || !s.push.Enabled()) && s.therapies == nil && (s.homeCare == nil || s.bus == nil) { return nil }
	ctx, cancel := context.WithCancel(parent)
	s.cancel = cancel
	s.done = make(chan struct{})
	go s.loop(ctx, s.done)
	return nil
}

func (s *ReminderScheduler) Stop(ctx context.Context) {
	s.mu.Lock()
	cancel, done := s.cancel, s.done
	if cancel == nil { s.mu.Unlock(); return }
	s.cancel = nil
	s.done = nil
	cancel()
	s.mu.Unlock()
	select {
	case <-done:
	case <-ctx.Done():
		s.logger.WarnContext(ctx, "timed out waiting for Web Push reminder scheduler shutdown")
	}
}

func (s *ReminderScheduler) loop(ctx context.Context, done chan struct{}) {
	defer close(done)
	run := func() {
		checkCtx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		defer cancel()
		if err := s.Check(checkCtx); err != nil {
			s.logger.WarnContext(checkCtx, "scheduled Web Push reminder check failed", "error", err)
		}
	}
	run()
	ticker := time.NewTicker(s.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			run()
		}
	}
}

// Check evaluates household inventory against each subscribed user's preferences.
func (s *ReminderScheduler) Check(ctx context.Context) error {
	if s.therapies == nil && (s.push == nil || !s.push.Enabled()) && (s.homeCare == nil || s.bus == nil) { return nil }
	var failures []error

	if err := s.checkMedicineIntakes(ctx); err != nil {
		failures = append(failures, err)
	}
	if err := s.checkMaintenanceReminders(ctx); err != nil {
		failures = append(failures, err)
	}
	if s.push == nil || !s.push.Enabled() {
		return errors.Join(failures...)
	}

	if s.chores != nil {
		overdue, listErr := s.chores.List(ctx, domainchore.Filter{Status: domainchore.StatusOverdue})
		if listErr != nil {
			failures = append(failures, fmt.Errorf("list overdue chores: %w", listErr))
		} else {
			recipients, recipientErr := s.push.Recipients(ctx, "task_alerts")
			if recipientErr != nil { failures = append(failures, recipientErr) }
			for _, task := range overdue {
				if task.DueDate == nil {
					continue
				}
				for _, recipient := range recipients {
					if task.AssignedUserID != "" && task.AssignedUserID != recipient.UserID { continue }
					key := taskDueDedupeKey(task.ID, *task.DueDate)
					data := map[string]any{"kind":"task_due","name":task.Title,"task_id":task.ID,"due_date":task.DueDate.UTC().Format(time.RFC3339Nano),"url":"/chores"}
					if err := s.push.SendOnce(ctx, recipient.UserID, key, "Promemoria faccenda", task.Title, "task_alerts", data); err != nil {
						failures = append(failures, fmt.Errorf("task %s for user %s: %w", task.ID, recipient.UserID, err))
					}
				}
			}
		}
	}

	medicineExpiryRecipients, err := s.push.Recipients(ctx, "medicine_expiry_alerts")
	if err != nil { failures = append(failures, err) }
	medicineStockRecipients, err := s.push.Recipients(ctx, "medicine_low_stock_alerts")
	if err != nil { failures = append(failures, err) }
	medicineUsers := uniqueRecipientIDs(medicineExpiryRecipients, medicineStockRecipients)
	if len(medicineUsers) > 0 && s.medicines != nil {
		items, listErr := s.medicines.List(ctx, domainmedicine.Filter{})
		if listErr != nil {
			failures = append(failures, fmt.Errorf("list medicines: %w", listErr))
		} else {
			for _, userID := range medicineUsers {
				prefs, prefErr := s.push.Preferences(ctx, userID)
				if prefErr != nil { failures = append(failures, prefErr); continue }
				for _, item := range items {
					expiration := item.EffectiveExpirationDate
					if expiration == "" { expiration = item.CalculateEffectiveExpiration() }
					if prefs.MedicineExpiryAlerts && prefs.MedicineExpiryDays > 0 {
						if days, ok := daysUntil(expiration, time.Now()); ok && days <= prefs.MedicineExpiryDays {
							key := "medicine:expiry:" + item.ID + ":" + expiration
							data := map[string]any{"kind":"medicine_expiry","name":item.Name,"days_remaining":days,"medicine_id":item.ID,"url":"/medicines"}
							if err := s.push.SendOnce(ctx, userID, key, "Promemoria scadenza farmaco", item.Name, "medicine_expiry_alerts", data); err != nil { failures = append(failures, err) }
						}
					}
					stockKey := "medicine:low-stock:" + item.ID
					if prefs.MedicineLowStockAlerts && item.MinThreshold > 0 && item.Quantity <= item.MinThreshold {
						data := map[string]any{"kind":"medicine_low_stock","name":item.Name,"medicine_id":item.ID,"quantity":item.Quantity,"unit":string(item.Unit),"url":"/medicines"}
						if err := s.push.SendOnce(ctx, userID, stockKey, "Scorta farmaco bassa", item.Name, "medicine_low_stock_alerts", data); err != nil { failures = append(failures, err) }
					} else if item.MinThreshold <= 0 || item.Quantity > item.MinThreshold {
						if err := s.push.repo.ReleaseWebPushDelivery(ctx, userID, stockKey); err != nil { failures = append(failures, err) }
					}
				}
			}
		}
	}

	foodExpiryRecipients, err := s.push.Recipients(ctx, "food_expiry_alerts")
	if err != nil { failures = append(failures, err) }
	foodStockRecipients, err := s.push.Recipients(ctx, "food_low_stock_alerts")
	if err != nil { failures = append(failures, err) }
	foodUsers := uniqueRecipientIDs(foodExpiryRecipients, foodStockRecipients)
	if len(foodUsers) > 0 && s.pantry != nil {
		items, listErr := s.pantry.ListPantryItems(ctx, "", "")
		if listErr != nil {
			failures = append(failures, fmt.Errorf("list pantry items: %w", listErr))
		} else {
			for _, userID := range foodUsers {
				prefs, prefErr := s.push.Preferences(ctx, userID)
				if prefErr != nil { failures = append(failures, prefErr); continue }
				for _, item := range items {
					expiration := ""
					if item.ExpirationDate != nil { expiration = strings.TrimSpace(*item.ExpirationDate) }
					if prefs.FoodExpiryAlerts && prefs.FoodExpiryDays > 0 && expiration != "" {
						if days, ok := daysUntil(expiration, time.Now()); ok && days <= prefs.FoodExpiryDays {
							key := "food:expiry:" + item.ID + ":" + expiration
							data := map[string]any{"kind":"food_expiry","name":item.Name,"days_remaining":days,"pantry_item_id":item.ID,"url":"/pantry"}
							if err := s.push.SendOnce(ctx, userID, key, "Promemoria scadenza alimento", item.Name, "food_expiry_alerts", data); err != nil { failures = append(failures, err) }
						}
					}
					stockKey := "food:low-stock:" + item.ID
					if prefs.FoodLowStockAlerts && item.MinThreshold > 0 && item.Quantity <= item.MinThreshold {
						data := map[string]any{"kind":"food_low_stock","name":item.Name,"pantry_item_id":item.ID,"quantity":item.Quantity,"unit":string(item.Unit),"url":"/pantry"}
						if err := s.push.SendOnce(ctx, userID, stockKey, "Scorta alimento bassa", item.Name, "food_low_stock_alerts", data); err != nil { failures = append(failures, err) }
					} else if item.MinThreshold <= 0 || item.Quantity > item.MinThreshold {
						if err := s.push.repo.ReleaseWebPushDelivery(ctx, userID, stockKey); err != nil { failures = append(failures, err) }
					}
				}
			}
		}
	}
	return errors.Join(failures...)
}

func uniqueRecipientIDs(groups ...[]domainnotification.WebPushSubscription) []string {
	seen := make(map[string]struct{})
	users := make([]string, 0)
	for _, group := range groups {
		for _, subscription := range group {
			if subscription.UserID == "" { continue }
			if _, ok := seen[subscription.UserID]; ok { continue }
			seen[subscription.UserID] = struct{}{}
			users = append(users, subscription.UserID)
		}
	}
	return users
}

func daysUntil(value string, now time.Time) (int, bool) {
	value = strings.TrimSpace(value)
	if len(value) > 10 { value = value[:10] }
	date, err := time.Parse("2006-01-02", value)
	if err != nil { return 0, false }
	today := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	return int(date.Sub(today).Hours() / 24), true
}


func (s *ReminderScheduler) checkMedicineIntakes(ctx context.Context) error {
	if s.therapies == nil {
		return nil
	}
	var failures []error
	recipientIDs := []string{}
	if s.push != nil && s.push.Enabled() {
		recipients, recipientErr := s.push.Recipients(ctx, "medicine_intake_alerts")
		if recipientErr != nil {
			failures = append(failures, fmt.Errorf("list medicine intake recipients: %w", recipientErr))
		} else {
			recipientIDs = uniqueRecipientIDs(recipients)
		}
	}
	location, err := time.LoadLocation("Europe/Rome")
	if err != nil {
		location = time.Local
	}
	now := time.Now().In(location)
	date := now.Format("2006-01-02")
	therapies, err := s.therapies.ListActiveTherapies(ctx, date)
	if err != nil {
		return errors.Join(append(failures, fmt.Errorf("list active medicine therapies: %w", err))...)
	}
	for _, therapy := range therapies {
		if therapy == nil || !therapy.Active {
			continue
		}
		for _, timeText := range therapy.Times {
			parsed, parseErr := time.Parse("15:04", timeText)
			if parseErr != nil {
				failures = append(failures, fmt.Errorf("therapy %s has invalid time %q: %w", therapy.ID, timeText, parseErr))
				continue
			}
			scheduled := time.Date(now.Year(), now.Month(), now.Day(), parsed.Hour(), parsed.Minute(), 0, 0, location)
			lateBy := now.Sub(scheduled)
			if lateBy < 0 {
				continue
			}
			intake, _, intakeErr := s.therapies.CreateIntakeIfAbsent(ctx, therapy.ID, date, timeText)
			if intakeErr != nil {
				failures = append(failures, fmt.Errorf("create intake for therapy %s at %s: %w", therapy.ID, timeText, intakeErr))
				continue
			}
			if intake == nil || intake.Status != domainmedicine.IntakePending {
				continue
			}
			// Always retain a pending dose for the assigned member's in-app
			// history. Push delivery is restricted to a short grace window.
			if lateBy > 3*time.Minute {
				continue
			}

			for _, userID := range recipientIDs {
				assigned := userID == therapy.AssignedUserID
				if !assigned && !therapy.NotifyFamily {
					continue
				}
				title, body, data, shouldSend := medicineIntakePushForUser(therapy, intake, userID)
				if !shouldSend {
					continue
				}
				key := "medicine:intake:" + intake.ID
				if err := s.push.SendOnce(ctx, userID, key, title, body, "medicine_intake_alerts", data); err != nil {
					failures = append(failures, fmt.Errorf("send medicine intake reminder for therapy %s to user %s: %w", therapy.ID, userID, err))
				}
			}
		}
	}
	return errors.Join(failures...)
}


func medicineIntakePushForUser(therapy *domainmedicine.Therapy, intake *domainmedicine.TherapyIntake, userID string) (string, string, map[string]any, bool) {
	if therapy == nil || intake == nil || userID == "" {
		return "", "", nil, false
	}
	assigned := userID == therapy.AssignedUserID
	if !assigned && !therapy.NotifyFamily {
		return "", "", nil, false
	}
	title := "Promemoria terapia familiare"
	body := therapy.AssignedName + " deve assumere " + therapy.MedicineName + " (" + therapy.Dose + ")."
	data := map[string]any{
		"kind": "medicine_intake_family_notice",
		"name": therapy.MedicineName,
		"dose": therapy.Dose,
		"assigned_name": therapy.AssignedName,
		"scheduled_date": intake.ScheduledDate,
		"scheduled_time": intake.ScheduledTime,
		"medicine_id": therapy.MedicineID,
		"url": "/medicines",
	}
	if assigned {
		title = "Promemoria assunzione farmaco"
		body = therapy.MedicineName + " · " + therapy.Dose
		data["kind"] = "medicine_intake_due"
		data["therapy_id"] = therapy.ID
		data["intake_id"] = intake.ID
		data["assigned_user_id"] = therapy.AssignedUserID
		data["actions"] = []map[string]string{
			{"action": domainmedicine.IntakeTaken, "title": "Assunto"},
			{"action": domainmedicine.IntakeNotTaken, "title": "Non assunto"},
		}
	}
	return title, body, data, true
}



// maintenanceReminderThreshold returns one of the three exact calendar-day
// milestones. Exact matching avoids emitting several stale notifications at
// once after a prolonged shutdown; delivery retries are handled by SendOnce.
func maintenanceReminderThreshold(dueAt, now time.Time) int {
    dueDate, err := time.Parse("2006-01-02", dueAt.In(mustRomeLocation()).Format("2006-01-02"))
    if err != nil { return 0 }
    today, err := time.Parse("2006-01-02", now.In(mustRomeLocation()).Format("2006-01-02"))
    if err != nil { return 0 }
    days := int(dueDate.Sub(today).Hours() / 24)
    switch days {
    case 30, 7, 1:
        return days
    default:
        return 0
    }
}

func mustRomeLocation() *time.Location {
    location, err := time.LoadLocation("Europe/Rome")
    if err != nil { return time.UTC }
    return location
}

func (s *ReminderScheduler) checkMaintenanceReminders(ctx context.Context) error {
    if s.homeCare == nil { return nil }
    records, err := s.homeCare.ListMaintenance(ctx, "", "planned")
    if err != nil {
        return fmt.Errorf("list planned maintenance: %w", err)
    }
    var recipients []domainnotification.WebPushSubscription
    pushEnabled := s.push != nil && s.push.Enabled()
    if pushEnabled {
        recipients, err = s.push.Recipients(ctx, "maintenance_alerts")
        if err != nil {
            return fmt.Errorf("list maintenance reminder recipients: %w", err)
        }
    }
    now := time.Now().UTC()
    for _, record := range records {
        if record == nil || record.DueAt == nil || record.Status != "planned" {
            continue
        }
        milestone := maintenanceReminderThreshold(*record.DueAt, now)
        if milestone == 0 { continue }
        due := record.DueAt.UTC().Format(time.RFC3339Nano)
        dedupe := fmt.Sprintf("home-maintenance:%s:%s:%d", record.ID, due, milestone)

        payload := map[string]any{
            "maintenance_id": record.ID,
            "asset_id": record.AssetID,
            "name": record.Title,
            "days_remaining": milestone,
            "due_at": due,
        }
        if record.AssetID != "" {
            if asset, assetErr := s.homeCare.GetAsset(ctx, record.AssetID); assetErr == nil && asset != nil {
                if asset.DeviceID != "" { payload["device_id"] = asset.DeviceID }
                if asset.AreaID != "" { payload["area_id"] = asset.AreaID }
            }
        }
        if s.bus != nil {
            _ = s.bus.Publish(ctx, events.Event{
                ID: dedupe,
                Type: events.HomeMaintenanceDue,
                OccurredAt: now,
                Source: "domus.homecare.scheduler",
                Payload: payload,
            })
        }
        if !pushEnabled { continue }
        data := map[string]any{
            "kind": "home_maintenance_due",
            "maintenance_id": record.ID,
            "name": record.Title,
            "days_remaining": milestone,
            "due_at": due,
            "url": "/home-care",
        }
        if record.AssetID != "" { data["asset_id"] = record.AssetID }
        for _, recipient := range recipients {
            if recipient.UserID == "" { continue }
            if err := s.push.SendOnce(ctx, recipient.UserID, dedupe,
                "Promemoria manutenzione", record.Title, "maintenance_alerts", data); err != nil {
                s.logger.WarnContext(ctx, "maintenance reminder delivery failed",
                    "maintenance_id", record.ID, "user_id", recipient.UserID, "days", milestone, "error", err)
            }
        }
    }
    return nil
}
