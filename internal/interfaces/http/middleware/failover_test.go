package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/domus-hub/domus/internal/application/failover"
	domusmw "github.com/domus-hub/domus/internal/interfaces/http/middleware"
	"github.com/stretchr/testify/require"
)

func TestFailoverFenceBlocksStandbyWrites(t *testing.T) {
	svc := failover.NewService("hub_b", failover.RoleStandby, "", nil).WithHAConfig(failover.HAConfig{PeerURL: "http://127.0.0.1:1", Token: "test-token-123456", LeasePath: filepath.Join(t.TempDir(), "lease.json")})
	h := domusmw.FailoverFence(svc)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, tc := range []struct {
		method, path string
		want         int
	}{{"GET", "/api/v1/entities", 204}, {"POST", "/api/v1/entities", 503}, {"POST", "/api/v1/system/failover/promote", 204}, {"POST", "/api/v1/system/failover/heartbeat", 204}} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		require.Equal(t, tc.want, rec.Code, tc.method+" "+tc.path)
	}
	require.NoError(t, svc.PromoteToLeader("test"))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "/api/v1/entities", nil))
	require.Equal(t, 204, rec.Code)
}

// Consensus mode: a standby (no majority lease) is fenced on writes, but
// peer RPCs must still reach it so it can vote and catch up.
func TestFailoverFenceConsensusStandby(t *testing.T) {
	svc := failover.NewService("n1", failover.RoleStandby, "", nil).WithClusterConfig(failover.ClusterConfig{
		NodeID: "n1", Token: "tok", StatePath: filepath.Join(t.TempDir(), "state.json"),
		Members: []failover.Member{{ID: "n1", URL: "http://127.0.0.1:1"}, {ID: "n2", URL: "http://127.0.0.1:2"}, {ID: "n3", URL: "http://127.0.0.1:3"}},
	})
	h := domusmw.FailoverFence(svc)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/api/v1/entities", 204},
		{"POST", "/api/v1/entities", 503},
		{"DELETE", "/api/v1/entities/1", 503},
		{"POST", "/api/v1/system/failover/vote", 204},
		{"POST", "/api/v1/system/failover/append", 204},
		{"POST", "/api/v1/system/failover/snapshot", 204},
		{"POST", "/api/v1/system/failover/promote", 204},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
		require.Equal(t, tc.want, rec.Code, tc.method+" "+tc.path)
	}
	require.False(t, svc.LeaderHealthy())
}
