package room

import (
	"context"
	"encoding/json"
	"math"
	"slices"
	"time"

	"github.com/coder/websocket"
)

const readyBarrierTimeout = 3000 * time.Millisecond

type inboundEvent struct {
	client *Client
	env    Envelope
}

type broadcastMsg struct {
	data []byte
}

type barrierState struct {
	sessionID      string
	targetMediaSec float64
	expectedActors map[string]bool // actorID -> ready
	timer          *time.Timer
}

// Room coordinates playback anchor synchronization, Ready-Barrier recording,
// buffering policies, and non-blocking WebSocket broadcasts for one project.
type Room struct {
	projectID string

	register   chan *Client
	unregister chan *Client
	dropSlow   chan *Client
	inbound    chan inboundEvent
	broadcast  chan broadcastMsg
	barrierExp chan string

	clients     map[*Client]struct{}
	anchor      AnchorState
	resumeState string // "playing" | "paused" while waiting_for
	barrier     *barrierState
}

func newRoom(projectID string) *Room {
	return &Room{
		projectID:  projectID,
		register:   make(chan *Client, 16),
		unregister: make(chan *Client, 16),
		dropSlow:   make(chan *Client, 16),
		inbound:    make(chan inboundEvent, 128),
		broadcast:  make(chan broadcastMsg, 64),
		barrierExp: make(chan string, 8),
		clients:    make(map[*Client]struct{}),
		anchor: AnchorState{
			Revision:          1,
			State:             "paused",
			AnchorMediaSec:    0,
			AnchorServerUtcMs: time.Now().UnixMilli(),
			Rate:              1.0,
			BufferingPolicy:   "strict",
			VideoDeliveryMode: "hub_hls",
		},
	}
}

func (r *Room) run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			if r.barrier != nil && r.barrier.timer != nil {
				r.barrier.timer.Stop()
			}
			for c := range r.clients {
				c.Close(websocket.StatusGoingAway, "server shutdown")
			}
			return

		case c := <-r.register:
			r.clients[c] = struct{}{}
			c.sendTyped("anchor_state", r.anchor)
			r.broadcastPresence()

		case c := <-r.unregister:
			r.removeClient(c, websocket.StatusNormalClosure, "disconnected")

		case c := <-r.dropSlow:
			r.removeClient(c, websocket.StatusPolicyViolation, "slow consumer")

		case msg := <-r.broadcast:
			r.broadcastRaw(msg.data)

		case ev := <-r.inbound:
			r.handleInbound(ev)

		case sessID := <-r.barrierExp:
			if r.barrier != nil && r.barrier.sessionID == sessID {
				r.finishBarrier(true)
			}
		}
	}
}

func (r *Room) removeClient(c *Client, code websocket.StatusCode, reason string) {
	if _, ok := r.clients[c]; !ok {
		return
	}
	delete(r.clients, c)
	c.Close(code, reason)
	r.recomputeBufferingState()
	r.broadcastPresence()
}

func (r *Room) broadcastRaw(data []byte) {
	var slow []*Client
	for c := range r.clients {
		if !c.SendRaw(data) {
			slow = append(slow, c)
		}
	}
	for _, sc := range slow {
		delete(r.clients, sc)
		sc.Close(websocket.StatusPolicyViolation, "slow consumer")
	}
	if len(slow) > 0 {
		r.recomputeBufferingState()
		r.broadcastPresence()
	}
}

func (r *Room) broadcastTyped(msgType string, payload any) {
	data, err := encodeEnvelope(msgType, payload)
	if err != nil {
		return
	}
	r.broadcastRaw(data)
}

func (r *Room) broadcastPresence() {
	parts := make([]Participant, 0, len(r.clients))
	for c := range r.clients {
		parts = append(parts, c.snapshotParticipant())
	}
	r.broadcastTyped("room_presence", map[string]any{
		"participants": parts,
	})
}

func (r *Room) handleInbound(ev inboundEvent) {
	switch ev.env.Type {
	case "join":
		var p JoinPayload
		if err := json.Unmarshal(ev.env.Payload, &p); err != nil {
			return
		}
		ev.client.updateParticipant(func(pt *Participant) {
			if p.DisplayName != "" {
				pt.DisplayName = p.DisplayName
			}
			if p.Role != "" {
				pt.Role = p.Role
			}
			pt.ActorID = p.ActorID
		})
		r.broadcastPresence()

	case "transport_cmd":
		var cmd TransportCmdPayload
		if err := json.Unmarshal(ev.env.Payload, &cmd); err != nil {
			return
		}
		r.applyTransportCmd(cmd)

	case "buffering":
		var b BufferingPayload
		if err := json.Unmarshal(ev.env.Payload, &b); err != nil {
			return
		}
		changed := false
		ev.client.updateParticipant(func(pt *Participant) {
			if pt.Buffering != b.Buffering {
				pt.Buffering = b.Buffering
				changed = true
			}
		})
		if !changed {
			return
		}
		r.recomputeBufferingState()
		r.broadcastPresence()

	case "syncplay_fingerprint":
		var fp SyncplayFingerprintPayload
		if err := json.Unmarshal(ev.env.Payload, &fp); err != nil {
			return
		}
		part := ev.client.snapshotParticipant()
		mismatch := false
		if part.Role == "host" {
			r.anchor.HostFileFingerprint = fp.Fingerprint
			r.anchor.Revision++
			r.broadcastTyped("anchor_state", r.anchor)
			// Re-check all participants against the updated host fingerprint.
			for c := range r.clients {
				cp := c.snapshotParticipant()
				if cp.FileFingerprint != "" && r.anchor.HostFileFingerprint != "" {
					m := cp.FileFingerprint != r.anchor.HostFileFingerprint
					c.updateParticipant(func(pt *Participant) { pt.FileMismatch = m })
				}
			}
		} else if r.anchor.HostFileFingerprint != "" && fp.Fingerprint != "" {
			mismatch = fp.Fingerprint != r.anchor.HostFileFingerprint
		}
		ev.client.updateParticipant(func(pt *Participant) {
			pt.FileFingerprint = fp.Fingerprint
			pt.FileMismatch = mismatch
		})
		if mismatch {
			ev.client.sendTyped("syncplay_mismatch", map[string]any{
				"expected": r.anchor.HostFileFingerprint,
				"actual":   fp.Fingerprint,
			})
		}
		r.broadcastPresence()

	case "prepare_record":
		var prep PrepareRecordPayload
		if err := json.Unmarshal(ev.env.Payload, &prep); err != nil {
			return
		}
		r.startBarrier(prep)

	case "ready_ack":
		var ack ReadyAckPayload
		if err := json.Unmarshal(ev.env.Payload, &ack); err != nil {
			return
		}
		r.handleReadyAck(ack)
	}
}

func (r *Room) applyTransportCmd(cmd TransportCmdPayload) {
	nowMs := time.Now().UnixMilli()
	curPos := r.expectedMediaSecAt(nowMs)

	switch cmd.Action {
	case "play":
		pos := curPos
		if cmd.MediaSec != nil {
			pos = *cmd.MediaSec
		}
		r.anchor.State = "playing"
		r.anchor.AnchorMediaSec = pos
		r.anchor.AnchorServerUtcMs = nowMs
		r.anchor.WaitingFor = nil
		r.resumeState = ""

	case "pause":
		pos := curPos
		if cmd.MediaSec != nil {
			pos = *cmd.MediaSec
		}
		r.anchor.State = "paused"
		r.anchor.AnchorMediaSec = pos
		r.anchor.AnchorServerUtcMs = nowMs
		r.anchor.WaitingFor = nil
		r.resumeState = ""

	case "seek":
		if cmd.MediaSec == nil {
			return
		}
		r.anchor.AnchorMediaSec = math.Max(0, *cmd.MediaSec)
		r.anchor.AnchorServerUtcMs = nowMs

	case "rate":
		if cmd.Rate == nil || *cmd.Rate <= 0 {
			return
		}
		r.anchor.AnchorMediaSec = curPos
		r.anchor.AnchorServerUtcMs = nowMs
		r.anchor.Rate = *cmd.Rate

	case "policy":
		if cmd.BufferingPolicy == "strict" || cmd.BufferingPolicy == "free_run" {
			r.anchor.BufferingPolicy = cmd.BufferingPolicy
		}

	case "delivery_mode":
		switch cmd.VideoDeliveryMode {
		case "hub_hls", "direct_cdn", "syncplay":
			r.anchor.VideoDeliveryMode = cmd.VideoDeliveryMode
			if cmd.Fingerprint != "" {
				r.anchor.HostFileFingerprint = cmd.Fingerprint
			}
		default:
			return
		}
	default:
		return
	}

	r.anchor.Revision++
	r.broadcastTyped("anchor_state", r.anchor)
}

func (r *Room) recomputeBufferingState() {
	if r.anchor.BufferingPolicy != "strict" {
		return
	}
	var waiting []string
	for c := range r.clients {
		p := c.snapshotParticipant()
		if p.Buffering {
			name := p.DisplayName
			if name == "" {
				name = p.ClientID
			}
			waiting = append(waiting, name)
		}
	}

	nowMs := time.Now().UnixMilli()
	if len(waiting) > 0 {
		if r.anchor.State == "playing" {
			r.resumeState = "playing"
			r.anchor.AnchorMediaSec = r.expectedMediaSecAt(nowMs)
			r.anchor.AnchorServerUtcMs = nowMs
		} else if r.anchor.State != "waiting_for" {
			return
		}
		slices.Sort(waiting)
		if r.anchor.State == "waiting_for" && slices.Equal(r.anchor.WaitingFor, waiting) {
			return
		}
		r.anchor.State = "waiting_for"
		r.anchor.WaitingFor = waiting
		r.anchor.Revision++
		r.broadcastTyped("anchor_state", r.anchor)
		return
	}

	if r.anchor.State == "waiting_for" {
		nextState := r.resumeState
		if nextState == "" {
			nextState = "paused"
		}
		r.resumeState = ""
		r.anchor.State = nextState
		r.anchor.AnchorServerUtcMs = nowMs
		r.anchor.WaitingFor = nil
		r.anchor.Revision++
		r.broadcastTyped("anchor_state", r.anchor)
	}
}

func (r *Room) startBarrier(prep PrepareRecordPayload) {
	if r.barrier != nil && r.barrier.timer != nil {
		r.barrier.timer.Stop()
	}

	expected := make(map[string]bool)
	for _, aid := range prep.ArmedActorIDs {
		if aid != "" {
			expected[aid] = false
		}
	}
	if len(expected) == 0 {
		for c := range r.clients {
			p := c.snapshotParticipant()
			if p.ActorID != "" {
				expected[p.ActorID] = false
			}
		}
	}

	nowMs := time.Now().UnixMilli()
	r.anchor.State = "arming"
	r.anchor.AnchorMediaSec = prep.TargetMediaSec
	r.anchor.AnchorServerUtcMs = nowMs
	r.anchor.Revision++
	r.broadcastTyped("anchor_state", r.anchor)

	r.broadcastTyped("prepare_record", prep)

	if len(expected) == 0 {
		r.finishBarrier(false)
		return
	}

	sessID := prep.SessionID
	timer := time.AfterFunc(readyBarrierTimeout, func() {
		select {
		case r.barrierExp <- sessID:
		default:
		}
	})
	r.barrier = &barrierState{
		sessionID:      sessID,
		targetMediaSec: prep.TargetMediaSec,
		expectedActors: expected,
		timer:          timer,
	}
}

func (r *Room) handleReadyAck(ack ReadyAckPayload) {
	if r.barrier == nil || r.barrier.sessionID != ack.SessionID || !ack.Ready {
		return
	}
	if _, tracked := r.barrier.expectedActors[ack.ActorID]; tracked {
		r.barrier.expectedActors[ack.ActorID] = true
	}
	for _, ready := range r.barrier.expectedActors {
		if !ready {
			return
		}
	}
	r.finishBarrier(false)
}

func (r *Room) finishBarrier(timedOut bool) {
	var sessionID string
	var targetSec float64
	var missing []string

	if r.barrier != nil {
		sessionID = r.barrier.sessionID
		targetSec = r.barrier.targetMediaSec
		if r.barrier.timer != nil {
			r.barrier.timer.Stop()
		}
		if timedOut {
			for actorID, ready := range r.barrier.expectedActors {
				if !ready {
					missing = append(missing, actorID)
				}
			}
		}
		r.barrier = nil
	} else {
		targetSec = r.anchor.AnchorMediaSec
	}

	const preRollMs int64 = 2400
	nowMs := time.Now().UnixMilli()
	recordStartServerMs := nowMs + preRollMs

	r.anchor.State = "playing"
	r.anchor.AnchorMediaSec = targetSec
	r.anchor.AnchorServerUtcMs = recordStartServerMs
	r.anchor.Revision++

	r.broadcastTyped("start_countdown", StartCountdownPayload{
		SessionID:              sessionID,
		CountdownStartServerMs: nowMs,
		PreRollMs:              preRollMs,
		RecordStartMediaSec:    targetSec,
		TimedOutActors:         missing,
	})
	r.broadcastTyped("anchor_state", r.anchor)
}

func (r *Room) expectedMediaSecAt(serverMs int64) float64 {
	if r.anchor.State != "playing" {
		return r.anchor.AnchorMediaSec
	}
	elapsed := float64(serverMs-r.anchor.AnchorServerUtcMs) / 1000.0
	return math.Max(0, r.anchor.AnchorMediaSec+elapsed*r.anchor.Rate)
}
