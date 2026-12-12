package medicine

import (
	"context"
)

// Filter specifies query constraints when retrieving medicine records.
type Filter struct {
	Location     Location
	Search       string
	ExpiringDays *int  // Items expiring within N days
	IsExpired    *bool // True to get only expired items
	ColdChain    *bool // Filter by requires cold chain
	LowStock     *bool // Filter by quantity <= min_threshold
}

// PageRepository is an optional extension for bounded medicine inventory queries.
type PageRepository interface {
	ListPage(ctx context.Context, filter Filter, limit, offset int) ([]*Medicine, int, error)
}

// Stats contains aggregate inventory counts without materializing every medicine row.
type Stats struct {
	Total      int `json:"total"`
	Expired    int `json:"expired"`
	Expiring   int `json:"expiring"`
	ColdChain  int `json:"cold_chain"`
	LowStock   int `json:"low_stock"`
}

// StatsRepository returns aggregate medicine counts for dashboard cards.
type StatsRepository interface {
	GetStats(ctx context.Context) (Stats, error)
}

// Repository defines persistence operations for medicine inventory.
type Repository interface {
	Create(ctx context.Context, item *Medicine) error
	GetByID(ctx context.Context, id string) (*Medicine, error)
	Update(ctx context.Context, item *Medicine) error
	Delete(ctx context.Context, id string) error
	List(ctx context.Context, filter Filter) ([]*Medicine, error)
}

 // PAODefaultRepository remembers the after-opening lifetime for future packages
 // with the same normalized medicine name.
 type PAODefaultRepository interface {
 	GetPAODays(ctx context.Context, nameKey string) (int, bool, error)
 	SavePAODays(ctx context.Context, nameKey, displayName string, days int) error
 }

 // BatchRepository stores multiple packages atomically.
 type BatchRepository interface {
 	CreateMany(ctx context.Context, items []*Medicine) error
 }
