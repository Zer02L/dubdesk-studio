package mpv

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/dubdesk/dubdesk-studio/backend/internal/proc"
)

const (
	maxIPCScannerBuffer = 2 * 1024 * 1024 // 2 MiB buffer avoids ErrTooLong on large track-list replies
	echoWindow          = 150 * time.Millisecond
)

// Client implements MpvBridge over cross-platform JSON IPC with echo suppression.
type Client struct {
	sup       *proc.Supervisor
	mpvPath   string
	sessionID string
	ipcPath   string
	extraArgs []string

	mu            sync.Mutex
	conn          net.Conn
	procCmd       *proc.GroupCmd
	cancelProc    context.CancelFunc
	events        chan MpvEvent
	lastCmdAt     time.Time
	lastCmdPos    float64
	hasLastCmdPos bool
	lastPausedSet *bool
	lastRateSet   *float64
	nextReqID     int
	closed        bool
}

// NewClient constructs an mpv IPC client. If mpvPath is empty, "mpv" is resolved via PATH at Start.
func NewClient(sup *proc.Supervisor, mpvPath, sessionID string, extraArgs ...string) *Client {
	return &Client{
		sup:       sup,
		mpvPath:   mpvPath,
		sessionID: sessionID,
		ipcPath:   defaultIPCPath(sessionID),
		extraArgs: extraArgs,
		events:    make(chan MpvEvent, 64),
	}
}

// AttachConn attaches an existing IPC connection (useful for testing or externally started mpv).
func AttachConn(conn net.Conn) *Client {
	c := &Client{
		conn:   conn,
		events: make(chan MpvEvent, 64),
	}
	c.startReader(conn)
	_ = c.observeDefaultProperties()
	return c
}

// Start launches mpv with JSON IPC enabled and connects to its socket/pipe.
func (c *Client) Start(ctx context.Context, mediaPath string, subPath string) error {
	bin := c.mpvPath
	if bin == "" {
		resolved, err := exec.LookPath("mpv")
		if err != nil {
			return fmt.Errorf("mpv: binary not found in PATH: %w", err)
		}
		bin = resolved
	}

	cleanupIPCPath(c.ipcPath)

	args := []string{
		"--idle=yes",
		"--keep-open=yes",
		"--force-window=yes",
		"--input-ipc-server=" + c.ipcPath,
	}
	if subPath != "" {
		args = append(args, "--sub-file="+subPath)
	}
	args = append(args, c.extraArgs...)
	if mediaPath != "" {
		args = append(args, mediaPath)
	}

	procCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	gc, err := c.sup.Start(procCtx, bin, args, proc.Options{})
	if err != nil {
		cancel()
		return err
	}

	c.mu.Lock()
	c.procCmd = gc
	c.cancelProc = cancel
	c.mu.Unlock()

	var conn net.Conn
	var dialErr error
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		conn, dialErr = dialIPC(ctx, c.ipcPath)
		if dialErr == nil {
			break
		}
		select {
		case <-ctx.Done():
			_ = c.Close()
			return ctx.Err()
		case <-gc.Done():
			_ = c.Close()
			return errors.New("mpv: exited before IPC socket became ready")
		case <-time.After(75 * time.Millisecond):
		}
	}
	if conn == nil {
		_ = c.Close()
		return fmt.Errorf("mpv: dial IPC %s: %w", c.ipcPath, dialErr)
	}

	c.mu.Lock()
	c.conn = conn
	c.mu.Unlock()

	c.startReader(conn)
	return c.observeDefaultProperties()
}

func (c *Client) observeDefaultProperties() error {
	for idx, prop := range []string{"time-pos", "pause", "speed"} {
		if err := c.sendCommand([]any{"observe_property", idx + 1, prop}); err != nil {
			return err
		}
	}
	return nil
}

// Seek sends an absolute seek command to mpv and records echo suppression state.
func (c *Client) Seek(_ context.Context, posSec float64) error {
	c.mu.Lock()
	c.lastCmdAt = time.Now()
	c.lastCmdPos = posSec
	c.hasLastCmdPos = true
	c.mu.Unlock()
	return c.sendCommand([]any{"set_property", "time-pos", posSec})
}

// SetPaused updates mpv pause state and records echo suppression state.
func (c *Client) SetPaused(_ context.Context, paused bool) error {
	c.mu.Lock()
	c.lastCmdAt = time.Now()
	p := paused
	c.lastPausedSet = &p
	c.mu.Unlock()
	return c.sendCommand([]any{"set_property", "pause", paused})
}

// SetRate updates mpv playback speed and records echo suppression state.
func (c *Client) SetRate(_ context.Context, rate float64) error {
	c.mu.Lock()
	c.lastCmdAt = time.Now()
	r := rate
	c.lastRateSet = &r
	c.mu.Unlock()
	return c.sendCommand([]any{"set_property", "speed", rate})
}

// ReloadSubtitles replaces or adds the active subtitle file inside mpv.
func (c *Client) ReloadSubtitles(_ context.Context, subPath string) error {
	if subPath == "" {
		return nil
	}
	return c.sendCommand([]any{"sub-add", subPath, "select"})
}

// Events returns the channel of filtered mpv playback events (without command echo).
func (c *Client) Events() <-chan MpvEvent {
	return c.events
}

// Close sends quit over IPC, closes the socket/pipe, terminates mpv if still alive, and cleans up sockets.
func (c *Client) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	conn := c.conn
	c.conn = nil
	cancel := c.cancelProc
	gc := c.procCmd
	ipcPath := c.ipcPath
	c.mu.Unlock()

	if conn != nil {
		payload, _ := json.Marshal(map[string]any{"command": []any{"quit"}})
		_ = conn.SetWriteDeadline(time.Now().Add(300 * time.Millisecond))
		_, _ = conn.Write(append(payload, '\n'))
		_ = conn.Close()
	}
	if cancel != nil {
		cancel()
	}
	if gc != nil {
		_ = gc.GracefulStop(300 * time.Millisecond)
	}
	cleanupIPCPath(ipcPath)
	return nil
}

func (c *Client) sendCommand(cmd []any) error {
	c.mu.Lock()
	conn := c.conn
	c.nextReqID++
	reqID := c.nextReqID
	c.mu.Unlock()

	if conn == nil {
		return errors.New("mpv: not connected")
	}
	msg, err := json.Marshal(map[string]any{
		"command":    cmd,
		"request_id": reqID,
	})
	if err != nil {
		return err
	}
	msg = append(msg, '\n')
	_ = conn.SetWriteDeadline(time.Now().Add(2 * time.Second))
	_, err = conn.Write(msg)
	return err
}

func (c *Client) startReader(conn net.Conn) {
	go func() {
		defer func() {
			c.emitEvent(MpvEvent{Type: "closed"})
		}()

		scanner := bufio.NewScanner(conn)
		scanner.Buffer(make([]byte, 64*1024), maxIPCScannerBuffer)
		for scanner.Scan() {
			line := scanner.Bytes()
			if len(line) == 0 {
				continue
			}
			var msg struct {
				Event string          `json:"event"`
				Name  string          `json:"name"`
				Data  json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(line, &msg); err != nil {
				continue
			}

			switch msg.Event {
			case "seek":
				// Seek event triggers after property change; wait for property-change or rely on echo window
			case "property-change":
				c.handlePropertyChange(msg.Name, msg.Data)
			}
		}
	}()
}

func (c *Client) handlePropertyChange(name string, raw json.RawMessage) {
	if len(raw) == 0 || string(raw) == "null" {
		return
	}
	switch name {
	case "time-pos":
		var pos float64
		if err := json.Unmarshal(raw, &pos); err != nil {
			return
		}
		if c.shouldSuppressSeekEcho(pos) {
			return
		}
		c.emitEvent(MpvEvent{Type: "seek", PosSec: pos})
	case "pause":
		var paused bool
		if err := json.Unmarshal(raw, &paused); err != nil {
			return
		}
		if c.shouldSuppressPauseEcho(paused) {
			return
		}
		c.emitEvent(MpvEvent{Type: "pause", Paused: paused})
	case "speed":
		var rate float64
		if err := json.Unmarshal(raw, &rate); err != nil {
			return
		}
		if c.shouldSuppressRateEcho(rate) {
			return
		}
		c.emitEvent(MpvEvent{Type: "rate", Rate: rate})
	}
}

func (c *Client) shouldSuppressSeekEcho(pos float64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.hasLastCmdPos {
		return false
	}
	if time.Since(c.lastCmdAt) <= echoWindow && math.Abs(pos-c.lastCmdPos) < 0.08 {
		return true
	}
	return false
}

func (c *Client) shouldSuppressPauseEcho(paused bool) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lastPausedSet == nil {
		return false
	}
	if time.Since(c.lastCmdAt) <= echoWindow && *c.lastPausedSet == paused {
		return true
	}
	return false
}

func (c *Client) shouldSuppressRateEcho(rate float64) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.lastRateSet == nil {
		return false
	}
	if time.Since(c.lastCmdAt) <= echoWindow && math.Abs(*c.lastRateSet-rate) < 0.01 {
		return true
	}
	return false
}

func (c *Client) emitEvent(ev MpvEvent) {
	select {
	case c.events <- ev:
	default:
	}
}

func sanitizeID(s string) string {
	out := strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, s)
	if out == "" {
		return "default"
	}
	return out
}
