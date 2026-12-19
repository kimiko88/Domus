//go:build linux

package supervisor

import (
	"net"
	"os"
	"os/user"
	"strconv"
	"syscall"
)

// peerAuthorized reports whether the Unix-socket peer is root, the supervisor's
// own uid, or the domus service user (SEC-05 peer credentials via SO_PEERCRED).
func peerAuthorized(conn net.Conn) bool {
	unixConn, ok := conn.(*net.UnixConn)
	if !ok {
		return false
	}
	raw, err := unixConn.SyscallConn()
	if err != nil {
		return false
	}
	var cred *syscall.Ucred
	var credErr error
	ctrlErr := raw.Control(func(fd uintptr) {
		cred, credErr = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	})
	if ctrlErr != nil || credErr != nil || cred == nil {
		return false
	}
	if cred.Uid == 0 || int(cred.Uid) == os.Getuid() {
		return true
	}
	if domusUser, err := user.Lookup("domus"); err == nil {
		if uid, err := strconv.Atoi(domusUser.Uid); err == nil && int(cred.Uid) == uid {
			return true
		}
	}
	return false
}
