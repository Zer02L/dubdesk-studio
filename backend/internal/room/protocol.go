package room

import "encoding/json"

// Envelope wraps every WebSocket JSON frame sent or received by the room hub.
type Envelope struct {
	Type    string          `json:"type"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// AnchorState represents the authoritative room playback clock anchor.
type AnchorState struct {
	Revision            int64    `json:"revision"`
	State               string   `json:"state"` // "paused" | "playing" | "arming" | "recording" | "waiting_for"
	AnchorMediaSec      float64  `json:"anchorMediaSec"`
	AnchorServerUtcMs   int64    `json:"anchorServerUtcMs"`
	Rate                float64  `json:"rate"`
	BufferingPolicy     string   `json:"bufferingPolicy"` // "strict" | "free_run"
	WaitingFor          []string `json:"waitingFor,omitempty"`
	VideoDeliveryMode   string   `json:"videoDeliveryMode"` // "hub_hls" | "direct_cdn" | "syncplay"
	HostFileFingerprint string   `json:"hostFileFingerprint,omitempty"`
}

// Participant describes a connected member of a studio room.
type Participant struct {
	ClientID        string `json:"clientId"`
	DisplayName     string `json:"displayName"`
	Role            string `json:"role"` // "host" | "actor" | "viewer"
	ActorID         string `json:"actorId,omitempty"`
	Buffering       bool   `json:"buffering"`
	FileFingerprint string `json:"fileFingerprint,omitempty"`
	FileMismatch    bool   `json:"fileMismatch,omitempty"`
}

// PingPayload is sent by clients during 5-step NTP offset estimation.
type PingPayload struct {
	Seq int     `json:"seq"`
	T0  float64 `json:"t0"`
}

// PongPayload returns exact server timestamps for client RTT & offset math.
type PongPayload struct {
	Seq int     `json:"seq"`
	T0  float64 `json:"t0"`
	T1  int64   `json:"t1"`
	T2  int64   `json:"t2"`
}

// JoinPayload updates a client's display name, actor assignment, and role.
type JoinPayload struct {
	DisplayName string `json:"displayName"`
	Role        string `json:"role"`
	ActorID     string `json:"actorId,omitempty"`
}

// TransportCmdPayload updates play/pause/seek/rate/policy/delivery mode.
type TransportCmdPayload struct {
	Action            string   `json:"action"` // "play" | "pause" | "seek" | "rate" | "policy" | "delivery_mode"
	MediaSec          *float64 `json:"mediaSec,omitempty"`
	Rate              *float64 `json:"rate,omitempty"`
	BufferingPolicy   string   `json:"bufferingPolicy,omitempty"`
	VideoDeliveryMode string   `json:"videoDeliveryMode,omitempty"`
	Fingerprint       string   `json:"fingerprint,omitempty"`
}

// BufferingPayload reports a client's buffering state.
type BufferingPayload struct {
	Buffering bool `json:"buffering"`
}

// SyncplayFingerprintPayload reports local file fingerprint for Syncplay release verification.
type SyncplayFingerprintPayload struct {
	Fingerprint string `json:"fingerprint"`
}

// PrepareRecordPayload initiates the Ready-Barrier before group Double-Ender recording.
type PrepareRecordPayload struct {
	SessionID      string   `json:"sessionId"`
	TargetMediaSec float64  `json:"targetMediaSec"`
	ArmedActorIDs  []string `json:"armedActorIds,omitempty"`
}

// ReadyAckPayload acknowledges client video seek >= HAVE_FUTURE_DATA + AudioWorklet warmup.
type ReadyAckPayload struct {
	SessionID string `json:"sessionId"`
	ActorID   string `json:"actorId"`
	Ready     bool   `json:"ready"`
}

// StartCountdownPayload instructs all clients to start synchronized 3-2-1 countdown & worklet capture.
type StartCountdownPayload struct {
	SessionID              string   `json:"sessionId"`
	CountdownStartServerMs int64    `json:"countdownStartServerMs"`
	PreRollMs              int64    `json:"preRollMs"`
	RecordStartMediaSec    float64  `json:"recordStartMediaSec"`
	TimedOutActors         []string `json:"timedOutActors,omitempty"`
}
