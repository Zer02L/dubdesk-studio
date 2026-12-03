//go:build windows

package mpv

import (
	"context"
	"fmt"
	"net"
	"os"
	"time"

	"github.com/Microsoft/go-winio"
)

func defaultIPCPath(sessionID string) string {
	return fmt.Sprintf(`\\.\pipe\dubdesk-mpv-%d-%s`, os.Getpid(), sanitizeID(sessionID))
}

func cleanupIPCPath(_ string) {}

func dialIPC(ctx context.Context, ipcPath string) (net.Conn, error) {
	dialCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	return winio.DialPipeContext(dialCtx, ipcPath)
}
