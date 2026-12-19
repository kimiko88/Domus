// Package mdnsannouncer announces the hub as _domus._tcp for mobile
// discovery. It is only started when the LAN HTTPS listener is enabled:
// the announcement carries the TLS port and the leaf fingerprint
// (TXT fp=<sha256 hex>) so apps can compare it during TOFU pairing.
// mDNS itself is unauthenticated — a pairing hint, never trust.
package mdnsannouncer

import (
	"fmt"
	"net"
	"os"
	"strings"

	"github.com/hashicorp/mdns"
)

// Announcer is a running mDNS announcement.
type Announcer struct {
	server *mdns.Server
}

// Start announces _domus._tcp on port with TXT records fp=<fingerprint>
// and tls=1. Instance name defaults to the hostname.
func Start(port int, fingerprint string) (*Announcer, error) {
	hostname, _ := os.Hostname()
	instance := "Domus Hub"
	if hostname != "" {
		instance = "Domus Hub (" + hostname + ")"
	}
	var ips []net.IP
	if addrs, err := net.InterfaceAddrs(); err == nil {
		for _, addr := range addrs {
			if ipnet, ok := addr.(*net.IPNet); ok && ipnet.IP.IsPrivate() {
				ips = append(ips, ipnet.IP)
			}
		}
	}
	if len(ips) == 0 {
		return nil, fmt.Errorf("mdnsannouncer: no private LAN address to announce")
	}
	host := hostname
	if host == "" {
		host = "domus"
	}
	if !strings.HasSuffix(host, ".") {
		host += ".local."
	}
	txt := []string{"tls=1", "fp=" + strings.ToLower(fingerprint)}
	service, err := mdns.NewMDNSService(instance, "_domus._tcp", "local.", host, port, ips, txt)
	if err != nil {
		return nil, fmt.Errorf("mdnsannouncer: %w", err)
	}
	server, err := mdns.NewServer(&mdns.Config{Zone: service})
	if err != nil {
		return nil, fmt.Errorf("mdnsannouncer: %w", err)
	}
	return &Announcer{server: server}, nil
}

// Stop withdraws the announcement.
func (a *Announcer) Stop() {
	if a != nil && a.server != nil {
		_ = a.server.Shutdown()
	}
}
