package room

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	clientSendCap   = 64
	writeMsgTimeout = 3 * time.Second
)

// Client represents a single WebSocket participant with a dedicated writer goroutine.
type Client struct {
	id   string
	room *Room
	conn *websocket.Conn
	send chan []byte

	mu          sync.Mutex
	participant Participant
	closed      bool
}

func newClient(id string, r *Room, conn *websocket.Conn, initial Participant) *Client {
	return &Client{
		id:          id,
		room:        r,
		conn:        conn,
		send:        make(chan []byte, clientSendCap),
		participant: initial,
	}
}

// SendRaw enqueues bytes non-blockingly; returns false if the outbound channel is full (slow client).
func (c *Client) SendRaw(data []byte) bool {
	c.mu.Lock()
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return false
	}
	select {
	case c.send <- data:
		return true
	default:
		return false
	}
}

// Close marks the client closed and closes its send channel and WebSocket connection.
func (c *Client) Close(code websocket.StatusCode, reason string) {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return
	}
	c.closed = true
	close(c.send)
	c.mu.Unlock()

	if c.conn != nil {
		_ = c.conn.Close(code, reason)
	}
}

func (c *Client) snapshotParticipant() Participant {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.participant
}

func (c *Client) updateParticipant(fn func(*Participant)) Participant {
	c.mu.Lock()
	defer c.mu.Unlock()
	fn(&c.participant)
	return c.participant
}

func (c *Client) runWriter(ctx context.Context) {
	defer func() {
		if c.conn != nil {
			_ = c.conn.CloseNow()
		}
	}()
	for {
		select {
		case <-ctx.Done():
			return
		case msg, ok := <-c.send:
			if !ok {
				return
			}
			wctx, cancel := context.WithTimeout(ctx, writeMsgTimeout)
			err := c.conn.Write(wctx, websocket.MessageText, msg)
			cancel()
			if err != nil {
				return
			}
		}
	}
}

func (c *Client) runReader(ctx context.Context) {
	defer func() {
		c.room.unregister <- c
	}()

	for {
		msgType, data, err := c.conn.Read(ctx)
		if err != nil {
			return
		}
		if msgType != websocket.MessageText {
			continue
		}
		var env Envelope
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}
		// Handle ping immediately on read path so NTP timestamps have minimal jitter.
		if env.Type == "ping" {
			var p PingPayload
			if err := json.Unmarshal(env.Payload, &p); err == nil {
				nowMs := time.Now().UnixMilli()
				c.sendTyped("pong", PongPayload{
					Seq: p.Seq,
					T0:  p.T0,
					T1:  nowMs,
					T2:  time.Now().UnixMilli(),
				})
			}
			continue
		}
		c.room.inbound <- inboundEvent{client: c, env: env}
	}
}

func (c *Client) sendTyped(msgType string, payload any) {
	raw, err := encodeEnvelope(msgType, payload)
	if err != nil {
		return
	}
	if !c.SendRaw(raw) {
		c.room.dropSlow <- c
	}
}

func encodeEnvelope(msgType string, payload any) ([]byte, error) {
	var rawPayload json.RawMessage
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		rawPayload = b
	}
	return json.Marshal(Envelope{
		Type:    msgType,
		Payload: rawPayload,
	})
}
