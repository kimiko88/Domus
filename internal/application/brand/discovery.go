package brand

import (
	"context"
	"encoding/binary"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Real LAN discovery (audit C09): DNS-SD/mDNS queries for the service types
// supported brands advertise, plus SSDP M-SEARCH (Hue bridges and many
// UPnP devices answer it). Candidates are then identified with the existing
// HTTP signature probes; discovery alone never invents a brand.
//
// This finds devices on the local link only. mDNS/SSDP do not cross VLANs
// or Wi-Fi client isolation, and brands that advertise neither (Kasa/Tapo,
// Nanoleaf, Yeelight) are NOT discovered here and are not claimed to be.

type discoveryCandidate struct {
	IP     string
	Source string // "mdns" | "ssdp"
	Detail string // service type or ST header
}

var mdnsServiceTypes = []string{
	"_shelly._tcp.local",     // Shelly Gen2/Gen3
	"_hue._tcp.local",        // Philips Hue bridge
	"_wled._tcp.local",       // WLED
	"_http._tcp.local",       // generic: Tasmota/Sonoff often advertise http
	"_hap._tcp.local",        // HomeKit accessories (identified by probe only if supported)
	"_googlecast._tcp.local", // probed, usually unidentified and dropped
}

// discoverCandidates runs mDNS and SSDP in parallel and merges candidates.
// Errors from one protocol do not fail the other; both failing is reported
// by returning no candidates (Scan then returns just the cache).
func discoverCandidates(ctx context.Context, timeout time.Duration) []discoveryCandidate {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var mu sync.Mutex
	byIP := map[string]discoveryCandidate{}
	add := func(cands []discoveryCandidate) {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range cands {
			if c.IP == "" {
				continue
			}
			if _, exists := byIP[c.IP]; !exists {
				byIP[c.IP] = c
			}
		}
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		cands, err := mdnsDiscover(ctx, mdnsServiceTypes)
		if err != nil {
			slog.Debug("brand: mDNS discovery unavailable", "error", err)
		}
		add(cands)
	}()
	go func() {
		defer wg.Done()
		cands, err := ssdpDiscover(ctx)
		if err != nil {
			slog.Debug("brand: SSDP discovery unavailable", "error", err)
		}
		add(cands)
	}()
	wg.Wait()

	out := make([]discoveryCandidate, 0, len(byIP))
	for _, c := range byIP {
		out = append(out, c)
	}
	return out
}

// --- SSDP ---

const ssdpMulticastAddr = "239.255.255.250:1900"

func ssdpDiscover(ctx context.Context) ([]discoveryCandidate, error) {
	raddr, err := net.ResolveUDPAddr("udp4", ssdpMulticastAddr)
	if err != nil {
		return nil, err
	}
	conn, err := net.DialUDP("udp4", nil, raddr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	for _, st := range []string{"ssdp:all", "urn:schemas-upnp-org:device:basic:1"} {
		req := "M-SEARCH * HTTP/1.1\r\n" +
			"HOST: " + ssdpMulticastAddr + "\r\n" +
			"MAN: \"ssdp:discover\"\r\n" +
			"MX: 1\r\n" +
			"ST: " + st + "\r\n\r\n"
		if _, err := conn.Write([]byte(req)); err != nil {
			return nil, err
		}
	}

	var out []discoveryCandidate
	buf := make([]byte, 4096)
	for {
		deadline, ok := ctx.Deadline()
		if !ok {
			deadline = time.Now().Add(2 * time.Second)
		}
		_ = conn.SetReadDeadline(deadline)
		n, err := conn.Read(buf)
		if err != nil {
			break // timeout: discovery window closed
		}
		if cand, ok := parseSSDPResponse(buf[:n]); ok {
			out = append(out, cand)
		}
	}
	return out, nil
}

// parseSSDPResponse extracts the device IP from the LOCATION header of an
// SSDP response. Only private LAN addresses are accepted.
func parseSSDPResponse(data []byte) (discoveryCandidate, bool) {
	var location, st string
	for _, line := range strings.Split(string(data), "\r\n") {
		key, value, found := strings.Cut(line, ":")
		if !found {
			continue
		}
		switch strings.ToUpper(strings.TrimSpace(key)) {
		case "LOCATION":
			location = strings.TrimSpace(value)
		case "ST":
			st = strings.TrimSpace(value)
		}
	}
	if location == "" {
		return discoveryCandidate{}, false
	}
	u, err := url.Parse(location)
	if err != nil {
		return discoveryCandidate{}, false
	}
	ip := net.ParseIP(u.Hostname())
	if ip == nil || !ip.IsPrivate() {
		return discoveryCandidate{}, false
	}
	return discoveryCandidate{IP: ip.String(), Source: "ssdp", Detail: st}, true
}

// --- mDNS / DNS-SD ---

const mdnsMulticastAddr = "224.0.0.251:5353"

func mdnsDiscover(ctx context.Context, serviceTypes []string) ([]discoveryCandidate, error) {
	raddr, err := net.ResolveUDPAddr("udp4", mdnsMulticastAddr)
	if err != nil {
		return nil, err
	}
	conn, err := net.DialUDP("udp4", nil, raddr)
	if err != nil {
		return nil, err
	}
	defer conn.Close()

	for _, svc := range serviceTypes {
		if _, err := conn.Write(buildMDNSQuery(svc)); err != nil {
			return nil, err
		}
	}

	var out []discoveryCandidate
	buf := make([]byte, 8192)
	for {
		deadline, ok := ctx.Deadline()
		if !ok {
			deadline = time.Now().Add(2 * time.Second)
		}
		_ = conn.SetReadDeadline(deadline)
		n, err := conn.Read(buf)
		if err != nil {
			break
		}
		out = append(out, parseMDNSResponse(buf[:n])...)
	}
	return out, nil
}

// buildMDNSQuery encodes a DNS PTR question with the unicast-response (QU)
// bit set, so responders reply directly to our ephemeral port.
func buildMDNSQuery(service string) []byte {
	var b []byte
	b = append(b, 0, 0)             // ID 0 for mDNS
	b = append(b, 0, 0)             // flags: standard query
	b = append(b, 0, 1)             // QDCOUNT
	b = append(b, 0, 0, 0, 0, 0, 0) // AN/NS/AR counts
	for _, label := range strings.Split(strings.TrimSuffix(service, "."), ".") {
		b = append(b, byte(len(label)))
		b = append(b, label...)
	}
	b = append(b, 0)
	b = append(b, 0, 12)      // QTYPE PTR
	b = append(b, 0x80, 0x01) // QCLASS IN + QU bit
	return b
}

// parseMDNSResponse extracts A records (device IPs) from a DNS-SD response,
// following name compression pointers. Malformed packets yield nothing.
func parseMDNSResponse(data []byte) []discoveryCandidate {
	if len(data) < 12 {
		return nil
	}
	qd := int(binary.BigEndian.Uint16(data[4:6]))
	an := int(binary.BigEndian.Uint16(data[6:8]))
	ns := int(binary.BigEndian.Uint16(data[8:10]))
	ar := int(binary.BigEndian.Uint16(data[10:12]))

	offset := 12
	for i := 0; i < qd; i++ {
		_, next, err := readDNSName(data, offset)
		if err != nil || next+4 > len(data) {
			return nil
		}
		offset = next + 4
	}

	var out []discoveryCandidate
	for i := 0; i < an+ns+ar; i++ {
		name, next, err := readDNSName(data, offset)
		if err != nil || next+10 > len(data) {
			return out
		}
		rrType := binary.BigEndian.Uint16(data[next : next+2])
		rdLen := int(binary.BigEndian.Uint16(data[next+8 : next+10]))
		rdata := next + 10
		if rdata+rdLen > len(data) {
			return out
		}
		if rrType == 1 && rdLen == 4 { // A record
			ip := net.IPv4(data[rdata], data[rdata+1], data[rdata+2], data[rdata+3])
			if ip.IsPrivate() {
				out = append(out, discoveryCandidate{IP: ip.String(), Source: "mdns", Detail: name})
			}
		}
		offset = rdata + rdLen
	}
	return out
}

// readDNSName decodes a possibly-compressed DNS name at offset and returns
// the offset just past it in the original stream.
func readDNSName(data []byte, offset int) (string, int, error) {
	var labels []string
	next := -1
	jumps := 0
	for {
		if offset >= len(data) {
			return "", 0, fmt.Errorf("dns name out of bounds")
		}
		length := int(data[offset])
		switch {
		case length == 0:
			if next == -1 {
				next = offset + 1
			}
			return strings.Join(labels, "."), next, nil
		case length&0xC0 == 0xC0: // compression pointer
			if offset+1 >= len(data) {
				return "", 0, fmt.Errorf("truncated compression pointer")
			}
			if next == -1 {
				next = offset + 2
			}
			offset = int(binary.BigEndian.Uint16(data[offset:offset+2]) & 0x3FFF)
			jumps++
			if jumps > 16 {
				return "", 0, fmt.Errorf("compression pointer loop")
			}
		case length&0xC0 == 0:
			if offset+1+length > len(data) {
				return "", 0, fmt.Errorf("truncated label")
			}
			labels = append(labels, string(data[offset+1:offset+1+length]))
			offset += 1 + length
		default:
			return "", 0, fmt.Errorf("invalid label type")
		}
	}
}
