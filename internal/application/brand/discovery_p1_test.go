package brand

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/domus-hub/domus/internal/domain/device"
	"github.com/domus-hub/domus/internal/domain/entity"
	"github.com/domus-hub/domus/internal/domain/integration"
)

// Regression tests for audit C09.

func TestParseSSDPResponse(t *testing.T) {
	resp := "HTTP/1.1 200 OK\r\n" +
		"CACHE-CONTROL: max-age=100\r\n" +
		"LOCATION: http://192.168.1.50:80/description.xml\r\n" +
		"ST: urn:schemas-upnp-org:device:basic:1\r\n\r\n"
	cand, ok := parseSSDPResponse([]byte(resp))
	if !ok || cand.IP != "192.168.1.50" || cand.Source != "ssdp" {
		t.Fatalf("cand=%+v ok=%v", cand, ok)
	}
	// Public IPs and missing LOCATION are rejected.
	if _, ok := parseSSDPResponse([]byte("HTTP/1.1 200 OK\r\nLOCATION: http://8.8.8.8/x\r\n\r\n")); ok {
		t.Fatal("public LOCATION must be rejected")
	}
	if _, ok := parseSSDPResponse([]byte("HTTP/1.1 200 OK\r\nST: ssdp:all\r\n\r\n")); ok {
		t.Fatal("missing LOCATION must be rejected")
	}
}

func buildMDNSResponse() []byte {
	// Header: response, QD=0 AN=1 AR=1
	var b []byte
	b = append(b, 0, 0, 0x84, 0x00, 0, 0, 0, 1, 0, 0, 0, 1)
	name := func(labels ...string) []byte {
		var out []byte
		for _, l := range labels {
			out = append(out, byte(len(l)))
			out = append(out, l...)
		}
		return append(out, 0)
	}
	// PTR answer: _shelly._tcp.local -> ShellyPlus._shelly._tcp.local
	ptrTarget := name("ShellyPlus", "_shelly", "_tcp", "local")
	b = append(b, name("_shelly", "_tcp", "local")...)
	b = append(b, 0, 12, 0x80, 0x01, 0, 0, 0, 120)
	b = append(b, byte(len(ptrTarget)>>8), byte(len(ptrTarget)))
	b = append(b, ptrTarget...)
	// A record in additional, name via compression pointer to offset 12
	b = append(b, 0xC0, 0x0C)
	b = append(b, 0, 1, 0x80, 0x01, 0, 0, 0, 120, 0, 4)
	b = append(b, 192, 168, 1, 60)
	_ = binary.BigEndian
	return b
}

func TestParseMDNSResponse(t *testing.T) {
	cands := parseMDNSResponse(buildMDNSResponse())
	if len(cands) != 1 || cands[0].IP != "192.168.1.60" || cands[0].Source != "mdns" {
		t.Fatalf("cands=%+v", cands)
	}
	if got := parseMDNSResponse([]byte{0xFF, 0xFF}); got != nil {
		t.Fatalf("malformed packet must yield nil, got %v", got)
	}
	// Query encoding sanity: PTR + QU bit.
	q := buildMDNSQuery("_shelly._tcp.local")
	if q[len(q)-4] != 0 || q[len(q)-3] != 12 || q[len(q)-2] != 0x80 || q[len(q)-1] != 1 {
		t.Fatalf("query tail wrong: %v", q[len(q)-4:])
	}
}

func shellyServer(t *testing.T, switchStatus int) (*httptest.Server, *bool) {
	t.Helper()
	called := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rpc/Shelly.GetDeviceInfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": "shellyplus1pm-aabbcc", "model": "SNSW-001P16EU",
				"mac": "AABBCCDDEEFF", "gen": 2, "ver": "1.4.2", "app": "Plus1PM",
			})
		case "/rpc/Switch.Set":
			called = true
			w.WriteHeader(switchStatus)
			_, _ = w.Write([]byte(`{"was_on":false}`))
		default:
			// Gen1 fallback also fails in the error test.
			w.WriteHeader(switchStatus)
		}
	}))
	t.Cleanup(ts.Close)
	return ts, &called
}

func TestPairDevice_IdempotentAndSurvivesRestart(t *testing.T) {
	ts, called := shellyServer(t, http.StatusOK)
	u, _ := url.Parse(ts.URL)
	devRepo := &mockDeviceRepo{devices: map[string]*device.Device{}}
	entRepo := &mockEntityRepo{entities: map[string]*entity.Entity{}}
	intRepo := &mockIntegrationRepo{integrations: map[string]*integration.Integration{}}

	svc := NewService(devRepo, entRepo, intRepo, &mockBus{}, ts.Client())
	req := PairRequest{Brand: BrandShelly, IP: u.Host, Name: "Shelly Cucina"}
	d1, ents1, err := svc.PairDevice(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	d2, ents2, err := svc.PairDevice(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if d1.ID != d2.ID {
		t.Fatalf("re-pair duplicated device: %s vs %s", d1.ID, d2.ID)
	}
	if len(devRepo.devices) != 1 || len(entRepo.entities) != len(ents1) || len(ents1) != len(ents2) {
		t.Fatalf("duplicates: devices=%d entities=%d", len(devRepo.devices), len(entRepo.entities))
	}
	var switchKey string
	for _, e := range ents1 {
		if e.Domain == "switch" {
			switchKey = e.EntityKey
		}
	}

	// Restart: a brand-new Service over the same repos must route commands
	// (lazy restore) without re-pairing.
	svc2 := NewService(devRepo, entRepo, intRepo, &mockBus{}, ts.Client())
	if err := svc2.SendCommand(context.Background(), switchKey, "turn_on", nil); err != nil {
		t.Fatalf("command after restart failed: %v", err)
	}
	if !*called {
		t.Fatal("device never received command after restart")
	}

	// Unknown service must not turn the device off.
	*called = false
	if err := svc2.SendCommand(context.Background(), switchKey, "set_temperature", nil); err == nil {
		t.Fatal("unknown service must be rejected")
	}
	if *called {
		t.Fatal("unknown service reached the device")
	}
}

func TestSendCommand_DeviceErrorIsNotSuccess(t *testing.T) {
	ts, _ := shellyServer(t, http.StatusInternalServerError)
	u, _ := url.Parse(ts.URL)
	svc := NewService(
		&mockDeviceRepo{devices: map[string]*device.Device{}},
		&mockEntityRepo{entities: map[string]*entity.Entity{}},
		&mockIntegrationRepo{integrations: map[string]*integration.Integration{}},
		&mockBus{}, ts.Client())
	_, ents, err := svc.PairDevice(context.Background(), PairRequest{Brand: BrandShelly, IP: u.Host, Name: "Shelly Err"})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ents {
		if e.Domain == "switch" {
			if err := svc.SendCommand(context.Background(), e.EntityKey, "turn_on", nil); err == nil {
				t.Fatal("HTTP 500 from device must surface as error, not success")
			}
		}
	}
}

func TestScan_UsesDiscoveryCandidates(t *testing.T) {
	ts, _ := shellyServer(t, http.StatusOK)
	u, _ := url.Parse(ts.URL)
	svc := NewService(
		&mockDeviceRepo{devices: map[string]*device.Device{}},
		&mockEntityRepo{entities: map[string]*entity.Entity{}},
		&mockIntegrationRepo{integrations: map[string]*integration.Integration{}},
		&mockBus{}, ts.Client())
	// Inject a candidate pointing at the fake Shelly (host:port form is
	// accepted by the probe for loopback tests).
	svc.discoverFn = func(ctx context.Context, timeout time.Duration) []discoveryCandidate {
		return []discoveryCandidate{{IP: u.Host, Source: "mdns", Detail: "_shelly._tcp.local"}}
	}
	devs, err := svc.Scan(context.Background(), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(devs) != 1 || devs[0].Brand != BrandShelly {
		t.Fatalf("scan devs=%+v", devs)
	}
}
