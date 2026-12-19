// Package webhook defines domain models for inbound external HTTP webhooks.
package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

var (
	ErrWebhookNotFound  = errors.New("webhook: endpoint not found")
	ErrWebhookDisabled  = errors.New("webhook: endpoint is disabled")
	ErrMethodNotAllowed = errors.New("webhook: HTTP method not allowed")
	ErrInvalidSignature = errors.New("webhook: HMAC signature mismatch")
	ErrSecretRequired   = errors.New("webhook: a secret of at least 16 characters is required")
	ErrRateLimited      = errors.New("webhook: rate limit exceeded")
)

type Webhook struct {
	ID              string     `json:"id"`
	Name            string     `json:"name"`
	WebhookID       string     `json:"webhook_id"`
	SecretToken     string     `json:"secret_token,omitempty"`
	AllowedMethods  string     `json:"allowed_methods"` // "POST", "POST,GET"
	Enabled         bool       `json:"enabled"`
	LastTriggeredAt *time.Time `json:"last_triggered_at,omitempty"`
	TriggerCount    int        `json:"trigger_count"`
	CreatedAt       time.Time  `json:"created_at"`
}

// SecretHashPrefix marks a SHA-256-hashed webhook secret at rest (SEC-07).
const SecretHashPrefix = "sha256:"

// HashSecret derives the at-rest form of a webhook secret.
func HashSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return SecretHashPrefix + hex.EncodeToString(sum[:])
}

// SigningKey returns the HMAC key for a plaintext secret: SHA-256(secret).
// Clients sign the raw body with this key (hex header "sha256=<hmac>"), so
// the server only needs the hash at rest. A leaked hash can still forge
// signatures for that one webhook (inherent to symmetric verification), but
// it does not reveal a secret that may be reused elsewhere.
func SigningKey(secret string) []byte {
	sum := sha256.Sum256([]byte(secret))
	return sum[:]
}

// VerifySignature validates an incoming HMAC-SHA256 signature. SecretToken
// must be the hashed at-rest form; anything else (empty or legacy plaintext)
// fails closed.
func (w *Webhook) VerifySignature(body []byte, signatureHeader string) bool {
	stored := strings.TrimSpace(w.SecretToken)
	if !strings.HasPrefix(stored, SecretHashPrefix) {
		return false
	}
	key, err := hex.DecodeString(strings.TrimPrefix(stored, SecretHashPrefix))
	if err != nil || len(key) != sha256.Size {
		return false
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(body)
	expectedMAC := hex.EncodeToString(mac.Sum(nil))

	cleanHeader := strings.TrimPrefix(strings.TrimSpace(signatureHeader), "sha256=")
	return hmac.Equal([]byte(cleanHeader), []byte(expectedMAC))
}

// VerifyToken compares a presented bearer secret against the hashed secret
// at rest in constant time.
func (w *Webhook) VerifyToken(presented string) bool {
	stored := strings.TrimSpace(w.SecretToken)
	if presented == "" || !strings.HasPrefix(stored, SecretHashPrefix) {
		return false
	}
	return hmac.Equal([]byte(HashSecret(presented)), []byte(stored))
}

// IsMethodAllowed checks if the HTTP method is acceptable.
func (w *Webhook) IsMethodAllowed(method string) bool {
	if w.AllowedMethods == "" {
		return method == "POST"
	}
	methods := strings.Split(strings.ToUpper(w.AllowedMethods), ",")
	for _, m := range methods {
		if strings.TrimSpace(m) == strings.ToUpper(method) {
			return true
		}
	}
	return false
}
