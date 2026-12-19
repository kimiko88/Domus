// Package webhook provides application services for managing and processing inbound webhooks.
package webhook

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/domus-hub/domus/internal/domain/events"
	"github.com/domus-hub/domus/internal/domain/webhook"
	"github.com/google/uuid"
)

// SEC-07 bounds.
const (
	minWebhookSecretLength = 16
	webhookRateLimit       = 60 // executions per webhook per minute
	maxTrackedWebhooks     = 10000
)

type Service struct {
	db  *sql.DB
	bus events.Bus
	mu  sync.RWMutex

	rateMu     sync.Mutex
	rateWindow map[string][]time.Time
}

func NewService(db *sql.DB, bus events.Bus) *Service {
	return &Service{
		db:         db,
		bus:        bus,
		rateWindow: make(map[string][]time.Time),
	}
}

func (s *Service) allowExecution(webhookID string) bool {
	s.rateMu.Lock()
	defer s.rateMu.Unlock()
	now := time.Now()
	cutoff := now.Add(-time.Minute)
	attempts := s.rateWindow[webhookID]
	kept := attempts[:0]
	for _, t := range attempts {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= webhookRateLimit {
		s.rateWindow[webhookID] = kept
		return false
	}
	if _, exists := s.rateWindow[webhookID]; !exists && len(s.rateWindow) >= maxTrackedWebhooks {
		for k, v := range s.rateWindow {
			if len(v) == 0 || !v[len(v)-1].After(cutoff) {
				delete(s.rateWindow, k)
			}
		}
		if len(s.rateWindow) >= maxTrackedWebhooks {
			return false
		}
	}
	s.rateWindow[webhookID] = append(kept, now)
	return true
}

// CreateWebhook registers a new inbound webhook endpoint. SEC-07: the public
// ID carries 128 bits of entropy; a secret is mandatory (generated when the
// caller does not supply one, returned exactly once in the result) and only
// its SHA-256 hash is stored.
func (s *Service) CreateWebhook(ctx context.Context, name, secretToken, allowedMethods string) (*webhook.Webhook, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	trimmedName := strings.TrimSpace(name)
	if trimmedName == "" {
		return nil, fmt.Errorf("webhook: name cannot be empty")
	}

	secret := strings.TrimSpace(secretToken)
	if secret == "" {
		raw := make([]byte, 32)
		if _, err := rand.Read(raw); err != nil {
			return nil, fmt.Errorf("webhook: generate secret: %w", err)
		}
		secret = hex.EncodeToString(raw)
	} else if len(secret) < minWebhookSecretLength {
		return nil, webhook.ErrSecretRequired
	}

	idRaw := make([]byte, 16) // 128-bit public ID
	if _, err := rand.Read(idRaw); err != nil {
		return nil, fmt.Errorf("webhook: generate id: %w", err)
	}
	whID := "wh_" + hex.EncodeToString(idRaw)
	if allowedMethods == "" {
		allowedMethods = "POST"
	}

	now := time.Now().UTC()
	wh := &webhook.Webhook{
		ID:             uuid.NewString(),
		Name:           trimmedName,
		WebhookID:      whID,
		SecretToken:    secret, // plaintext returned once; hash persisted below
		AllowedMethods: allowedMethods,
		Enabled:        true,
		TriggerCount:   0,
		CreatedAt:      now,
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO webhooks (
			id, name, webhook_id, secret_token, allowed_methods, enabled, trigger_count, created_at
		) VALUES (?, ?, ?, ?, ?, 1, 0, ?)
	`, wh.ID, wh.Name, wh.WebhookID, webhook.HashSecret(secret), wh.AllowedMethods, wh.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("webhook: failed to insert: %w", err)
	}

	return wh, nil
}

// ListWebhooks returns all configured webhook endpoints without secrets.
func (s *Service) ListWebhooks(ctx context.Context) ([]webhook.Webhook, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, webhook_id, secret_token, allowed_methods, enabled, last_triggered_at, trigger_count, created_at
		FROM webhooks
		ORDER BY created_at DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var list []webhook.Webhook
	for rows.Next() {
		var wh webhook.Webhook
		var lastTrig sql.NullTime
		var secToken sql.NullString

		if err := rows.Scan(
			&wh.ID, &wh.Name, &wh.WebhookID, &secToken, &wh.AllowedMethods, &wh.Enabled,
			&lastTrig, &wh.TriggerCount, &wh.CreatedAt,
		); err != nil {
			return nil, err
		}

		// SEC-07: secrets/hashes are never returned by list endpoints.
		wh.SecretToken = ""
		if lastTrig.Valid {
			t := lastTrig.Time
			wh.LastTriggeredAt = &t
		}
		list = append(list, wh)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	if list == nil {
		list = []webhook.Webhook{}
	}
	return list, nil
}

// DeleteWebhook removes a webhook endpoint.
func (s *Service) DeleteWebhook(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	res, err := s.db.ExecContext(ctx, "DELETE FROM webhooks WHERE id = ? OR webhook_id = ?", id, id)
	if err != nil {
		return err
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		return webhook.ErrWebhookNotFound
	}
	return nil
}

// ExecuteWebhook processes an incoming HTTP webhook request and fires domain
// events. SEC-07: authentication is mandatory (HMAC signature over the body
// with key SHA-256(secret), or X-Domus-Token header); legacy webhooks with
// empty/plaintext secrets fail closed and must be recreated. Executions are
// rate limited per webhook, and credential headers/query params are stripped
// before the event reaches the bus/logbook.
func (s *Service) ExecuteWebhook(ctx context.Context, webhookID, method string, headers http.Header, query map[string]string, body []byte) (*webhook.Webhook, error) {
	if !s.allowExecution(webhookID) {
		return nil, webhook.ErrRateLimited
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	row := s.db.QueryRowContext(ctx, `
		SELECT id, name, webhook_id, secret_token, allowed_methods, enabled, last_triggered_at, trigger_count, created_at
		FROM webhooks
		WHERE webhook_id = ?
	`, webhookID)

	var wh webhook.Webhook
	var secToken sql.NullString
	var lastTrig sql.NullTime

	err := row.Scan(
		&wh.ID, &wh.Name, &wh.WebhookID, &secToken, &wh.AllowedMethods, &wh.Enabled,
		&lastTrig, &wh.TriggerCount, &wh.CreatedAt,
	)
	if err == sql.ErrNoRows {
		return nil, webhook.ErrWebhookNotFound
	} else if err != nil {
		return nil, err
	}

	if secToken.Valid {
		wh.SecretToken = secToken.String
	}
	if lastTrig.Valid {
		t := lastTrig.Time
		wh.LastTriggeredAt = &t
	}

	if !wh.Enabled {
		return nil, webhook.ErrWebhookDisabled
	}

	if !wh.IsMethodAllowed(method) {
		return nil, webhook.ErrMethodNotAllowed
	}

	sigHeader := headers.Get("X-Domus-Signature")
	if sigHeader == "" {
		sigHeader = headers.Get("X-Hub-Signature-256")
	}
	tokenHeader := headers.Get("X-Domus-Token")
	if !wh.VerifyToken(tokenHeader) && !wh.VerifySignature(body, sigHeader) {
		return nil, webhook.ErrInvalidSignature
	}

	now := time.Now().UTC()
	wh.TriggerCount++
	wh.LastTriggeredAt = &now

	_, _ = s.db.ExecContext(ctx, `
		UPDATE webhooks SET trigger_count = ?, last_triggered_at = ? WHERE id = ?
	`, wh.TriggerCount, now, wh.ID)

	if s.bus != nil {
		safeHeaders := make(http.Header, len(headers))
		for k, vals := range headers {
			switch http.CanonicalHeaderKey(k) {
			case "Authorization", "Cookie", "X-Domus-Token", "X-Domus-Signature", "X-Hub-Signature-256":
				continue
			}
			safeHeaders[k] = append([]string(nil), vals...)
		}
		safeQuery := make(map[string]string, len(query))
		for k, v := range query {
			if strings.EqualFold(k, "token") || strings.EqualFold(k, "secret") {
				continue
			}
			safeQuery[k] = v
		}
		_ = s.bus.Publish(ctx, events.Event{
			ID:         uuid.NewString(),
			Type:       events.WebhookReceived,
			OccurredAt: now,
			Source:     "webhook:" + wh.WebhookID,
			Payload: map[string]any{
				"webhook_id": wh.WebhookID,
				"name":       wh.Name,
				"method":     method,
				"headers":    safeHeaders,
				"query":      safeQuery,
				"body":       string(body),
				"timestamp":  now.Format(time.RFC3339),
			},
		})
	}

	wh.SecretToken = ""
	return &wh, nil
}
