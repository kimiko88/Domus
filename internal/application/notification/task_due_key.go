package notification

import "time"

// taskDueDedupeKey identifies a notification by both chore and scheduled deadline.
// Rescheduling the same chore therefore permits one new notification for the new deadline.
func taskDueDedupeKey(choreID string, dueDate time.Time) string {
	return "task:due:" + choreID + ":" + dueDate.UTC().Format(time.RFC3339Nano)
}
