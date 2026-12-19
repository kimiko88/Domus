//go:build !linux

package supervisor

import "net"

// peerAuthorized is unavailable off Linux; token authentication is required.
func peerAuthorized(conn net.Conn) bool { return false }
