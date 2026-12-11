package notification

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestTaskDueDedupeKeyIncludesNormalizedDeadline(t *testing.T) {
	deadline := time.Date(2026, time.December, 2, 10, 30, 0, 0, time.UTC)
	sameInstant := deadline.In(time.FixedZone("UTC+1", 60*60))

	first := taskDueDedupeKey("chore-1", deadline)
	assert.Equal(t, first, taskDueDedupeKey("chore-1", sameInstant))
	assert.NotEqual(t, first, taskDueDedupeKey("chore-1", deadline.Add(time.Hour)))
	assert.NotEqual(t, first, taskDueDedupeKey("chore-2", deadline))
}
