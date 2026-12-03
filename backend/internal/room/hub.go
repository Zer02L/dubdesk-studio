package room

import (
	"context"
	"net/http"
	"sync"

	"github.com/coder/websocket"
	"github.com/google/uuid"
)

// Hub manages active WebSocket studio rooms keyed by projectID.
type Hub struct {
	ctx   context.Context
	mu    sync.Mutex
	rooms map[string]*Room
}

// NewHub creates a room Hub bound to the server lifecycle context.
func NewHub(ctx context.Context) *Hub {
	return &Hub{
		ctx:   ctx,
		rooms: make(map[string]*Room),
	}
}

func (h *Hub) getOrCreateRoom(projectID string) *Room {
	h.mu.Lock()
	defer h.mu.Unlock()
	if r, ok := h.rooms[projectID]; ok {
		return r
	}
	r := newRoom(projectID)
	h.rooms[projectID] = r
	go r.run(h.ctx)
	return r
}

// BroadcastEvent sends a server-originated event (render_progress, master_detected, take_added)
// to every participant currently connected to projectID's room without blocking.
func (h *Hub) BroadcastEvent(projectID, msgType string, payload any) {
	h.mu.Lock()
	r, ok := h.rooms[projectID]
	h.mu.Unlock()
	if !ok {
		return
	}
	data, err := encodeEnvelope(msgType, payload)
	if err != nil {
		return
	}
	select {
	case r.broadcast <- broadcastMsg{data: data}:
	default:
	}
}

// ServeWS upgrades an HTTP connection to WebSocket and joins projectID's room.
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request, projectID string) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		InsecureSkipVerify: true, // LAN & dev-proxy friendly
	})
	if err != nil {
		return
	}

	q := r.URL.Query()
	displayName := q.Get("name")
	if displayName == "" {
		displayName = "Участник"
	}
	role := q.Get("role")
	if role == "" {
		role = "actor"
	}
	actorID := q.Get("actorId")

	clientID := "cli-" + uuid.NewString()[:8]
	rm := h.getOrCreateRoom(projectID)
	cl := newClient(clientID, rm, conn, Participant{
		ClientID:    clientID,
		DisplayName: displayName,
		Role:        role,
		ActorID:     actorID,
	})

	rm.register <- cl
	go cl.runWriter(h.ctx)
	cl.runReader(h.ctx)
}
