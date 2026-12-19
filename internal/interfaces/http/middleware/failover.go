package middleware

import (
	"encoding/json"
	"net/http"
	"strings"

	appfailover "github.com/domus-hub/domus/internal/application/failover"
)

// FailoverFence rejects mutating API requests on a configured HA node that
// does not currently hold the leadership lease. Reads, heartbeat and the
// explicit promote endpoint remain available so a standby can be promoted.
func FailoverFence(svc *appfailover.Service) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if svc == nil || !svc.Configured() || svc.CanWrite() {
				next.ServeHTTP(w, r)
				return
			}
			switch r.Method {
			case http.MethodGet, http.MethodHead, http.MethodOptions:
				next.ServeHTTP(w, r)
				return
			}
			// Peer consensus RPCs and explicit promotion must reach a fenced
			// standby: they are how it learns the term and catches up. They
			// are token-authenticated in the handlers.
			if strings.HasSuffix(r.URL.Path, "/system/failover/heartbeat") ||
				strings.HasSuffix(r.URL.Path, "/system/failover/promote") ||
				strings.HasSuffix(r.URL.Path, "/system/failover/vote") ||
				strings.HasSuffix(r.URL.Path, "/system/failover/append") ||
				strings.HasSuffix(r.URL.Path, "/system/failover/snapshot") {
				next.ServeHTTP(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": "HA_STANDBY_FENCED", "message": "this node does not hold the HA leadership lease; writes are fenced"}})
		})
	}
}
