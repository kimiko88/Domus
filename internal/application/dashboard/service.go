package dashboard

import (
	"context"
	"crypto/rand"
	"strings"
	"time"

	"github.com/domus-hub/domus/internal/domain/dashboard"
	"github.com/google/uuid"
)

// MaxShareDuration caps share-token lifetime (SEC-16).
const MaxShareDuration = 7 * 24 * time.Hour

// Service manages custom widget dashboards and kiosk configurations.
type Service struct {
	repo      dashboard.Repository
	secretKey []byte
}

// NewService constructs a dashboard service.
func NewService(repo dashboard.Repository) *Service {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		panic("dashboard: crypto/rand unavailable for share key: " + err.Error())
	}
	return &Service{
		repo:      repo,
		secretKey: key,
	}
}

// WithSecretKey configures a deterministic secret key for share token signing.
func (s *Service) WithSecretKey(key []byte) *Service {
	if len(key) > 0 {
		s.secretKey = key
	}
	return s
}

// Create validates and saves a new dashboard.
func (s *Service) Create(ctx context.Context, d *dashboard.Dashboard) error {
	if strings.TrimSpace(d.Title) == "" {
		return dashboard.ErrInvalidTitle
	}
	if d.ID == "" {
		d.ID = uuid.NewString()
	}
	if d.Icon == "" {
		d.Icon = "layout-dashboard"
	}
	return s.repo.Create(ctx, d)
}

// GetByID returns a dashboard by ID.
func (s *Service) GetByID(ctx context.Context, id string) (*dashboard.Dashboard, error) {
	return s.repo.GetByID(ctx, id)
}

// List returns all configured dashboards.
func (s *Service) List(ctx context.Context) ([]*dashboard.Dashboard, error) {
	return s.repo.List(ctx)
}

// Update updates an existing dashboard.
func (s *Service) Update(ctx context.Context, d *dashboard.Dashboard) error {
	if strings.TrimSpace(d.Title) == "" {
		return dashboard.ErrInvalidTitle
	}
	return s.repo.Update(ctx, d)
}

// Delete removes a dashboard.
func (s *Service) Delete(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, id)
}

// SetDefault designates a dashboard as the default homepage.
func (s *Service) SetDefault(ctx context.Context, id string) error {
	return s.repo.SetDefault(ctx, id)
}

// CreateShareToken generates a signed temporary share token for guest or iframe display.
func (s *Service) CreateShareToken(ctx context.Context, id string, duration time.Duration, readOnly bool) (string, *dashboard.ShareTokenPayload, error) {
	d, err := s.repo.GetByID(ctx, id)
	if err != nil {
		return "", nil, err
	}

	if duration <= 0 {
		duration = 24 * time.Hour
	}
	if duration > MaxShareDuration {
		duration = MaxShareDuration
	}

	now := time.Now().UTC()
	payload := dashboard.ShareTokenPayload{
		JTI:         uuid.NewString(),
		DashboardID: d.ID,
		Title:       d.Title,
		ReadOnly:    readOnly,
		CreatedAt:   now,
		ExpiresAt:   now.Add(duration),
	}

	token, err := dashboard.GenerateShareToken(payload, s.secretKey)
	if err != nil {
		return "", nil, err
	}

	return token, &payload, nil
}

// GetShared verifies the share token and returns the targeted dashboard.
func (s *Service) GetShared(ctx context.Context, token string) (*dashboard.Dashboard, *dashboard.ShareTokenPayload, error) {
	payload, err := dashboard.ValidateShareToken(token, s.secretKey)
	if err != nil {
		return nil, nil, err
	}
	if store, ok := s.repo.(dashboard.ShareRevocationStore); ok && payload.JTI != "" {
		revoked, err := store.IsShareTokenRevoked(ctx, payload.JTI)
		if err != nil {
			return nil, nil, err
		}
		if revoked {
			return nil, nil, dashboard.ErrInvalidShareToken
		}
	}

	d, err := s.repo.GetByID(ctx, payload.DashboardID)
	if err != nil {
		return nil, nil, err
	}

	return d, payload, nil
}

// RevokeShareToken invalidates a previously issued share token by JTI.
// The token itself is presented by the admin revoking it.
func (s *Service) RevokeShareToken(ctx context.Context, token string) error {
	payload, err := dashboard.ValidateShareToken(token, s.secretKey)
	if err != nil {
		return err
	}
	if payload.JTI == "" {
		return dashboard.ErrInvalidShareToken
	}
	store, ok := s.repo.(dashboard.ShareRevocationStore)
	if !ok {
		return dashboard.ErrInvalidShareToken
	}
	return store.RevokeShareToken(ctx, payload.JTI, payload.DashboardID, payload.ExpiresAt)
}
