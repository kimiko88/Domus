// Package history defines errors shared by history application and persistence code.
package history

import "errors"

// ErrBatchCommitOutcomeUnknown indicates that a batch commit returned an error
// after the database may already have committed it. Retrying such a batch
// blindly could create duplicate state-history records.
var ErrBatchCommitOutcomeUnknown = errors.New("history batch commit outcome unknown")
