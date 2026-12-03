package mesh

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/domus-hub/domus/internal/domain/device"
)

type NodeType string

const (
	NodeCoordinator NodeType = "coordinator"
	NodeRouter      NodeType = "router"
	NodeEndDevice   NodeType = "end_device"
)

type MeshNode struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Protocol string   `json:"protocol"` // "zigbee", "zwave", "thread"
	Type     NodeType `json:"type"`
	LQI      int      `json:"lqi"`
	LQIAvailable bool  `json:"lqi_available"`
	Battery  *int     `json:"battery,omitempty"`
	ParentID *string  `json:"parent_id,omitempty"`
}

type LinkQuality string

const (
	QualityExcellent LinkQuality = "excellent" // LQI >= 180
	QualityGood      LinkQuality = "good"      // 100 <= LQI < 180
	QualityWeak      LinkQuality = "weak"      // 30 <= LQI < 100
	QualityCritical  LinkQuality = "critical"  // LQI < 30
)

type MeshLink struct {
	Source  string      `json:"source"`
	Target  string      `json:"target"`
	LQI     int         `json:"lqi"`
	Quality LinkQuality `json:"quality"`
}

type MeshTopology struct {
	Protocol string     `json:"protocol"`
	Nodes    []MeshNode `json:"nodes"`
	Links    []MeshLink `json:"links"`
}

var ErrDeviceRepositoryUnavailable = errors.New("mesh: device repository is not configured")

type Service struct {
	devRepo device.Repository
}

func NewService(devRepo ...device.Repository) *Service {
	var r device.Repository
	if len(devRepo) > 0 {
		r = devRepo[0]
	}
	return &Service{devRepo: r}
}

// GetTopology returns the RF mesh topology for Zigbee, Z-Wave, or Thread based on database devices.
func metadataValue(metadata string) map[string]any {
	var value map[string]any
	if strings.TrimSpace(metadata) == "" { return value }
	_ = json.Unmarshal([]byte(metadata), &value)
	return value
}

func firstNumber(metadata map[string]any, keys ...string) (int, bool) {
	for _, key := range keys {
		value, ok := metadata[key]
		if !ok { continue }
		switch v := value.(type) {
		case float64:
			return int(v), true
		case string:
			n, err := strconv.Atoi(strings.TrimSpace(v))
			if err == nil { return n, true }
		}
	}
	return 0, false
}

func firstString(metadata map[string]any, keys ...string) string {
	for _, key := range keys {
		if value, ok := metadata[key].(string); ok && strings.TrimSpace(value) != "" {
			return strings.TrimSpace(value)
		}
	}
	return ""
}

func meshQuality(lqi int) LinkQuality {
	switch {
	case lqi >= 180: return QualityExcellent
	case lqi >= 100: return QualityGood
	case lqi >= 30: return QualityWeak
	default: return QualityCritical
	}
}

// GetTopology returns devices known to the integration and only adds RF
// metrics or parent links when those values are present in real metadata.
func (s *Service) GetTopology(ctx context.Context, protocol string) (*MeshTopology, error) {
	proto := strings.ToLower(strings.TrimSpace(protocol))
	if proto == "" { proto = "zigbee" }
	if proto != "zigbee" && proto != "zwave" && proto != "thread" {
		return nil, fmt.Errorf("mesh: unsupported protocol %q", protocol)
	}
	topo := &MeshTopology{Protocol: proto, Nodes: []MeshNode{}, Links: []MeshLink{}}
	if s.devRepo == nil { return nil, ErrDeviceRepositoryUnavailable }

	devices, err := s.devRepo.List(ctx, device.ListFilter{})
	if err != nil { return nil, fmt.Errorf("mesh: failed to list devices: %w", err) }
	matched := make([]*device.Device, 0)
	for _, d := range devices {
		intID, model, meta := strings.ToLower(d.IntegrationID), strings.ToLower(d.Model), strings.ToLower(d.Metadata)
		if strings.Contains(intID, proto) || strings.Contains(model, proto) || strings.Contains(meta, proto) {
			matched = append(matched, d)
		}
	}
	if len(matched) == 0 { return topo, nil }

	ids := make(map[string]bool, len(matched))
	for _, d := range matched { ids[d.ID] = true }
	parentByID := make(map[string]string)
	for _, d := range matched {
		meta := metadataValue(d.Metadata)
		lqi, hasLQI := firstNumber(meta, "lqi", "linkquality", "link_quality", "link_quality_in", "rssi_lqi")
		if hasLQI && (lqi < 0 || lqi > 255) { hasLQI = false }
		battery, hasBattery := firstNumber(meta, "battery", "battery_percent", "battery_percentage")
		if hasBattery && (battery < 0 || battery > 100) { hasBattery = false }

		nodeType := NodeEndDevice
		switch strings.ToLower(firstString(meta, "node_type", "device_role", "role")) {
		case "coordinator":
			nodeType = NodeCoordinator
		case "router":
			nodeType = NodeRouter
		case "end_device", "end-device", "child":
			nodeType = NodeEndDevice
		}

		node := MeshNode{
			ID: d.ID, Name: d.Name, Protocol: proto, Type: nodeType,
			LQIAvailable: hasLQI,
		}
		if hasLQI { node.LQI = lqi }
		if hasBattery { node.Battery = &battery }
		if parent := firstString(meta, "parent_id", "parent", "parent_device_id", "router_id"); parent != "" {
			parentByID[d.ID] = parent
			if ids[parent] { parentCopy := parent; node.ParentID = &parentCopy }
		}
		topo.Nodes = append(topo.Nodes, node)
	}
	for _, node := range topo.Nodes {
		parent, ok := parentByID[node.ID]
		if !ok || !ids[parent] || !node.LQIAvailable { continue }
		topo.Links = append(topo.Links, MeshLink{
			Source: parent, Target: node.ID, LQI: node.LQI, Quality: meshQuality(node.LQI),
		})
	}
	return topo, nil
}
