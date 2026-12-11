package mesh

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// ThreadRole represents the OpenThread operational role.
type ThreadRole string

const (
	ThreadRoleLeader   ThreadRole = "leader"
	ThreadRoleRouter   ThreadRole = "router"
	ThreadRoleChild    ThreadRole = "child"
	ThreadRoleDetached ThreadRole = "detached"
	ThreadRoleDisabled ThreadRole = "disabled"
)

// ThreadNeighbor represents a direct RF neighbor in the OpenThread mesh.
type ThreadNeighbor struct {
	ExtAddress    string     `json:"ext_address"`
	Rloc16        string     `json:"rloc16"`
	LinkQualityIn int        `json:"link_quality_in"` // 0 - 3 (Thread LQI)
	AverageRssi   int        `json:"average_rssi"`    // dBm, e.g. -65
	Age           int        `json:"age_seconds"`
	RxOnWhenIdle  bool       `json:"rx_on_when_idle"` // true for mains powered router
	IsChild       bool       `json:"is_child"`
	Role          ThreadRole `json:"role"`
}

// ThreadLeaderData holds partition and leader metadata.
type ThreadLeaderData struct {
	PartitionID       uint32 `json:"partition_id"`
	Weighting         int    `json:"weighting"`
	DataVersion       int    `json:"data_version"`
	StableDataVersion int    `json:"stable_data_version"`
	LeaderRouterID    int    `json:"leader_router_id"`
}

// ThreadTopology represents the complete Thread mesh topology map.
type ThreadTopology struct {
	NetworkName   string           `json:"network_name"`
	PANID         string           `json:"pan_id"`
	ExtPANID      string           `json:"ext_pan_id"`
	Channel       int              `json:"channel"`
	LocalRole     ThreadRole       `json:"local_role"`
	LocalRloc16   string           `json:"local_rloc16"`
	LocalExtAddr  string           `json:"local_ext_addr"`
	LeaderData    ThreadLeaderData `json:"leader_data"`
	Neighbors     []ThreadNeighbor `json:"neighbors"`
	NodesCount    int              `json:"nodes_count"`
	RoutersCount  int              `json:"routers_count"`
	ChildrenCount int              `json:"children_count"`
	UpdatedAt     time.Time        `json:"updated_at"`
}

// OTBRClient communicates with the OpenThread Border Router REST server (otbr-agent).
type OTBRClient struct {
	endpoint   string
	httpClient *http.Client
}

// NewOTBRClient constructs a client for OpenThread Border Router.
func NewOTBRClient(endpoint string) *OTBRClient {
	if endpoint == "" {
		endpoint = "http://127.0.0.1:8081"
	}
	return &OTBRClient{
		endpoint: strings.TrimRight(endpoint, "/"),
		httpClient: &http.Client{
			Timeout: 4 * time.Second,
		},
	}
}

// GetState queries the node's current Thread state (leader, router, child).
func (c *OTBRClient) GetState(ctx context.Context) (ThreadRole, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint+"/node/state", nil)
	if err != nil {
		return ThreadRoleDisabled, err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return ThreadRoleDisabled, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return ThreadRoleDisabled, fmt.Errorf("otbr: /node/state returned %d", resp.StatusCode)
	}

	var state string
	if err := json.NewDecoder(resp.Body).Decode(&state); err != nil {
		return ThreadRoleDisabled, err
	}

	return ThreadRole(strings.ToLower(strings.Trim(state, `"`))), nil
}

// GetTopology retrieves the full Thread topology including neighbors and leader data.
func (c *OTBRClient) GetTopology(ctx context.Context) (*ThreadTopology, error) {
	state, err := c.GetState(ctx)
	if err != nil {
		return nil, fmt.Errorf("otbr: Thread state unavailable: %w", err)
	}

	rloc16, err := c.getStringEndpoint(ctx, "/node/rloc16")
	if err != nil { return nil, fmt.Errorf("otbr: local RLOC16 unavailable: %w", err) }
	extAddr, err := c.getStringEndpoint(ctx, "/node/ext-address")
	if err != nil { return nil, fmt.Errorf("otbr: local extended address unavailable: %w", err) }
	networkName, err := c.getStringEndpoint(ctx, "/node/network-name")
	if err != nil { return nil, fmt.Errorf("otbr: network name unavailable: %w", err) }
	neighbors, err := c.getNeighbors(ctx)
	if err != nil { return nil, fmt.Errorf("otbr: neighbor table unavailable: %w", err) }

	// Radio topology and quality are sourced only from OTBR. Optional PAN/channel
	// details remain blank when the deployed OTBR version does not expose them.
	panID, _ := c.getStringEndpoint(ctx, "/node/panid")
	extPANID, _ := c.getStringEndpoint(ctx, "/node/ext-panid")
	channelText, _ := c.getStringEndpoint(ctx, "/node/channel")
	var channel int
	if channelText != "" { _, _ = fmt.Sscanf(channelText, "%d", &channel) }

	var routersCount, childrenCount int
	for _, n := range neighbors {
		if n.IsChild { childrenCount++ } else { routersCount++ }
	}

	return &ThreadTopology{
		NetworkName: networkName,
		PANID: panID,
		ExtPANID: extPANID,
		Channel: channel,
		LocalRole: state,
		LocalRloc16: rloc16,
		LocalExtAddr: extAddr,
		Neighbors: neighbors,
		NodesCount: len(neighbors) + 1,
		RoutersCount: routersCount,
		ChildrenCount: childrenCount,
		UpdatedAt: time.Now().UTC(),
	}, nil
}

func (c *OTBRClient) getStringEndpoint(ctx context.Context, path string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint+path, nil)
	if err != nil { return "", err }
	resp, err := c.httpClient.Do(req)
	if err != nil { return "", err }
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("%s returned %d", path, resp.StatusCode)
	}
	var value string
	if err := json.NewDecoder(resp.Body).Decode(&value); err != nil { return "", err }
	value = strings.Trim(value, "\"")
	if value == "" { return "", fmt.Errorf("%s returned an empty value", path) }
	return value, nil
}

func (c *OTBRClient) getNeighbors(ctx context.Context) ([]ThreadNeighbor, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint+"/node/neighbor-table", nil)
	if err != nil { return nil, err }
	resp, err := c.httpClient.Do(req)
	if err != nil { return nil, err }
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("/node/neighbor-table returned %d", resp.StatusCode)
	}
	var neighbors []ThreadNeighbor
	if err := json.NewDecoder(resp.Body).Decode(&neighbors); err != nil { return nil, err }
	return neighbors, nil
}

