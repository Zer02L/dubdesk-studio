package mpv

import "context"

// MpvEvent represents an external user action or playback state update coming from mpv.
type MpvEvent struct {
	Type   string  `json:"type"` // "seek" | "pause" | "rate" | "time_pos" | "closed"
	PosSec float64 `json:"pos_sec,omitempty"`
	Paused bool    `json:"paused,omitempty"`
	Rate   float64 `json:"rate,omitempty"`
}

// MpvBridge defines the contract for an external mpv video monitor connected over JSON IPC.
type MpvBridge interface {
	Start(ctx context.Context, mediaPath string, subPath string) error
	Seek(ctx context.Context, posSec float64) error
	SetPaused(ctx context.Context, paused bool) error
	SetRate(ctx context.Context, rate float64) error
	ReloadSubtitles(ctx context.Context, subPath string) error
	Events() <-chan MpvEvent
	Close() error
}
