// Package middleware provides HTTP middlewares for Domus.
package middleware

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// SEC-03 limits: bounded key length, bounded cache, bounded cached body.
const (
	maxIdempotencyKeyLength = 128
	maxIdempotencyEntries   = 1024
	maxIdempotencyBodyBytes = 1 << 20 // request body hashed for scoping
	maxCachedResponseBytes  = 1 << 20
	maxIdempotencyTTL       = 5 * time.Minute
)

// IdempotentResponse caches the HTTP response for an executed mutation.
type IdempotentResponse struct {
	StatusCode int
	Header     http.Header
	Body       []byte
	ExpiresAt  time.Time
	InProgress bool
}

// IdempotencyStore manages thread-safe caching of idempotency keys.
type IdempotencyStore struct {
	mu      sync.RWMutex
	cache   map[string]*IdempotentResponse
	ttl     time.Duration
	stopCh  chan struct{}
	stopped bool
}

// NewIdempotencyStore creates an in-memory idempotency cache with an active background purger.
func NewIdempotencyStore(ttl time.Duration) *IdempotencyStore {
	if ttl <= 0 {
		ttl = 60 * time.Second
	}
	if ttl > maxIdempotencyTTL {
		ttl = maxIdempotencyTTL
	}
	s := &IdempotencyStore{
		cache:  make(map[string]*IdempotentResponse),
		ttl:    ttl,
		stopCh: make(chan struct{}),
	}

	go s.purgeLoop()
	return s
}

func (s *IdempotencyStore) purgeLoop() {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-s.stopCh:
			return
		case <-ticker.C:
			s.mu.Lock()
			now := time.Now()
			for k, v := range s.cache {
				if now.After(v.ExpiresAt) {
					delete(s.cache, k)
				}
			}
			s.mu.Unlock()
		}
	}
}

// Close stops the background purger.
func (s *IdempotencyStore) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.stopped {
		s.stopped = true
		close(s.stopCh)
	}
}

type responseRecorder struct {
	http.ResponseWriter
	statusCode int
	body       bytes.Buffer
	overflow   bool
}

func (rec *responseRecorder) WriteHeader(code int) {
	rec.statusCode = code
	rec.ResponseWriter.WriteHeader(code)
}

func (rec *responseRecorder) Write(b []byte) (int, error) {
	if rec.body.Len()+len(b) <= maxCachedResponseBytes {
		rec.body.Write(b)
	} else {
		rec.overflow = true
	}
	return rec.ResponseWriter.Write(b)
}

// isAuthPath reports whether the path is an authentication endpoint whose
// responses must never be cached or replayed (SEC-03).
func isAuthPath(path string) bool {
	return strings.Contains(path, "/auth/") || strings.HasSuffix(path, "/auth")
}

// Idempotency returns a middleware that guarantees at-most-once execution of
// mutating requests. SEC-03 scoping rules:
//   - the cache key is scoped to the authenticated user (or "anon"), method,
//     path and a SHA-256 of the request body, so a key can never replay
//     another user's response or a different operation;
//   - authentication endpoints are never cached;
//   - responses carrying Set-Cookie are never cached, and Set-Cookie is
//     stripped from any cached header set;
//   - key length, cache size, body size and TTL are bounded.
func Idempotency(store *IdempotencyStore) func(http.Handler) http.Handler {
	if store == nil {
		store = NewIdempotencyStore(60 * time.Second)
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}

			key := r.Header.Get("X-Idempotency-Key")
			if key == "" {
				key = r.Header.Get("Idempotency-Key")
			}
			if key == "" || isAuthPath(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}
			if len(key) > maxIdempotencyKeyLength {
				writeJSONError(w, http.StatusBadRequest, "invalid_idempotency_key", "idempotency key too long")
				return
			}

			// Hash the body for scoping, restoring it for the handler.
			var bodyHash string
			if r.Body != nil {
				body, err := io.ReadAll(io.LimitReader(r.Body, maxIdempotencyBodyBytes+1))
				if err != nil {
					writeJSONError(w, http.StatusBadRequest, "bad_request", "cannot read request body")
					return
				}
				_ = r.Body.Close()
				r.Body = io.NopCloser(bytes.NewReader(body))
				if len(body) > maxIdempotencyBodyBytes {
					// Too large to scope safely: execute without caching.
					next.ServeHTTP(w, r)
					return
				}
				sum := sha256.Sum256(body)
				bodyHash = hex.EncodeToString(sum[:])
			}

			userScope := "anon"
			if u := GetUser(r.Context()); u != nil && u.ID != "" {
				userScope = u.ID
			}
			scopedKey := userScope + "\x00" + r.Method + "\x00" + r.URL.RequestURI() + "\x00" + bodyHash + "\x00" + key

			store.mu.Lock()
			entry, exists := store.cache[scopedKey]
			now := time.Now()

			if exists {
				if now.Before(entry.ExpiresAt) {
					if entry.InProgress {
						store.mu.Unlock()
						w.Header().Set("Content-Type", "application/json")
						w.WriteHeader(http.StatusConflict)
						_ = json.NewEncoder(w).Encode(map[string]any{
							"error":   "request_in_progress",
							"message": "A mutation with this idempotency key is currently processing",
						})
						return
					}

					header := entry.Header.Clone()
					body := append([]byte(nil), entry.Body...)
					status := entry.StatusCode
					store.mu.Unlock()
					for h, vals := range header {
						if strings.EqualFold(h, "Set-Cookie") {
							continue
						}
						for _, v := range vals {
							w.Header().Add(h, v)
						}
					}
					w.Header().Set("X-Cache-Lookup", "HIT-IDEMPOTENT")
					w.WriteHeader(status)
					_, _ = w.Write(body)
					return
				}
				delete(store.cache, scopedKey)
			}

			if len(store.cache) >= maxIdempotencyEntries {
				// Bounded cache: purge expired, otherwise execute uncached
				// rather than evicting in-flight entries or growing forever.
				for k, v := range store.cache {
					if now.After(v.ExpiresAt) {
						delete(store.cache, k)
					}
				}
				if len(store.cache) >= maxIdempotencyEntries {
					store.mu.Unlock()
					next.ServeHTTP(w, r)
					return
				}
			}

			store.cache[scopedKey] = &IdempotentResponse{
				InProgress: true,
				ExpiresAt:  now.Add(store.ttl),
			}
			store.mu.Unlock()

			rec := &responseRecorder{
				ResponseWriter: w,
				statusCode:     http.StatusOK,
			}
			next.ServeHTTP(rec, r)

			store.mu.Lock()
			defer store.mu.Unlock()

			// Never cache credential-bearing or oversized responses.
			if rec.overflow || len(rec.Header().Values("Set-Cookie")) > 0 {
				delete(store.cache, scopedKey)
				return
			}
			clonedHeader := make(http.Header)
			for h, vals := range rec.Header() {
				if strings.EqualFold(h, "Set-Cookie") {
					continue
				}
				clonedHeader[h] = append([]string(nil), vals...)
			}

			store.cache[scopedKey] = &IdempotentResponse{
				StatusCode: rec.statusCode,
				Header:     clonedHeader,
				Body:       append([]byte(nil), rec.body.Bytes()...),
				ExpiresAt:  time.Now().Add(store.ttl),
				InProgress: false,
			}
		})
	}
}
