// Package audit defines the audit repository interface (port).
package audit

import (
	"context"
	"time"
)

// Repository is the domain port for recording and querying audit logs.
// PagedRepository provides bounded audit queries and the total matching entry count.
type PagedRepository interface {
	ListPage(ctx context.Context, limit, offset int) ([]*Entry, int, error)
}

// ChainVerifier is implemented by repositories that can verify the
// audit hash chain end to end.
type ChainVerifier interface {
	VerifyChain(ctx context.Context) (verified int, legacy int, err error)
}

type Repository interface {
	Record(ctx context.Context, entry *Entry) error
	List(ctx context.Context, limit int) ([]*Entry, error)
	PurgeOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
}
