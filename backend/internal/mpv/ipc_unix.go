//go:build !windows

package mpv

import (
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"time"
)

func defaultIPCPath(sessionID string) string {
	return filepath.Join(os.TempDir(), fmt.Sprintf("dubdesk-mpv-%d-%s.sock", os.Getpid(), sanitizeID(sessionID)))
}

func cleanupIPCPath(ipcPath string) {
	if ipcPath != "" {
		_ = os.Remove(ipcPath)
	}
}

func dialIPC(ctx context.Context, ipcPath string) (net.Conn, error) {
	var d net.Dialer
	d.Timeout = 2 * time.Second
	return d.DialContext(ctx, "unix", ipcPath)
}
