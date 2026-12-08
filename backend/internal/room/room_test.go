package room

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func dialTestClient(t *testing.T, ctx context.Context, srvURL string, query string) *websocket.Conn {
	t.Helper()
	wsURL := "ws" + strings.TrimPrefix(srvURL, "http") + query
	conn, resp, err := websocket.Dial(ctx, wsURL, nil)
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		t.Fatal(err)
	}
	return conn
}

func readEnvelopeOfType(t *testing.T, ctx context.Context, conn *websocket.Conn, wantType string) Envelope {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		rctx, cancel := context.WithTimeout(ctx, time.Until(deadline))
		_, data, err := conn.Read(rctx)
		cancel()
		if err != nil {
			t.Fatalf("read error waiting for %s: %v", wantType, err)
		}
		var env Envelope
		if err := json.Unmarshal(data, &env); err == nil && env.Type == wantType {
			return env
		}
	}
	t.Fatalf("timed out waiting for %s", wantType)
	return Envelope{}
}

func sendEnvelope(t *testing.T, ctx context.Context, conn *websocket.Conn, msgType string, payload any) {
	t.Helper()
	raw, err := encodeEnvelope(msgType, payload)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.Write(ctx, websocket.MessageText, raw); err != nil {
		t.Fatal(err)
	}
}

func TestRoomNTPTransportBarrierAndStrictSync(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := NewHub(ctx)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.ServeWS(w, r, "proj-test")
	}))
	defer srv.Close()

	host := dialTestClient(t, ctx, srv.URL, "?name=Director&role=host")
	defer func() { _ = host.CloseNow() }()
	actor := dialTestClient(t, ctx, srv.URL, "?name=Spike&role=actor&actorId=actor-1")
	defer func() { _ = actor.CloseNow() }()

	// Consume initial anchor_state
	_ = readEnvelopeOfType(t, ctx, host, "anchor_state")
	_ = readEnvelopeOfType(t, ctx, actor, "anchor_state")

	// 1. NTP ping/pong
	sendEnvelope(t, ctx, actor, "ping", PingPayload{Seq: 1, T0: 12345.6})
	pongEnv := readEnvelopeOfType(t, ctx, actor, "pong")
	var pong PongPayload
	if err := json.Unmarshal(pongEnv.Payload, &pong); err != nil {
		t.Fatal(err)
	}
	if pong.Seq != 1 || pong.T1 <= 0 || pong.T2 < pong.T1 {
		t.Fatalf("unexpected pong payload: %+v", pong)
	}

	// 2. Host sends Play at 12.5s -> both receive anchor_state playing
	pos := 12.5
	sendEnvelope(t, ctx, host, "transport_cmd", TransportCmdPayload{Action: "play", MediaSec: &pos})
	_ = readEnvelopeOfType(t, ctx, host, "anchor_state")
	playEnv := readEnvelopeOfType(t, ctx, actor, "anchor_state")
	var anchor AnchorState
	_ = json.Unmarshal(playEnv.Payload, &anchor)
	if anchor.State != "playing" || anchor.AnchorMediaSec != 12.5 {
		t.Fatalf("unexpected play anchor: %+v", anchor)
	}

	// 3. Strict Sync buffering pauses room -> clearing buffering resumes play
	sendEnvelope(t, ctx, actor, "buffering", BufferingPayload{Buffering: true})
	waitEnv := readEnvelopeOfType(t, ctx, host, "anchor_state")
	_ = json.Unmarshal(waitEnv.Payload, &anchor)
	if anchor.State != "waiting_for" || len(anchor.WaitingFor) != 1 {
		t.Fatalf("expected waiting_for state, got %+v", anchor)
	}

	sendEnvelope(t, ctx, actor, "buffering", BufferingPayload{Buffering: false})
	resumedEnv := readEnvelopeOfType(t, ctx, host, "anchor_state")
	_ = json.Unmarshal(resumedEnv.Payload, &anchor)
	if anchor.State != "playing" {
		t.Fatalf("expected resumed playing state, got %+v", anchor)
	}

	// 4. Ready-Barrier: prepare_record -> actor sends ready_ack -> start_countdown emitted immediately
	sendEnvelope(t, ctx, host, "prepare_record", PrepareRecordPayload{
		SessionID:      "sess-1",
		TargetMediaSec: 30.0,
		ArmedActorIDs:  []string{"actor-1"},
	})
	_ = readEnvelopeOfType(t, ctx, actor, "prepare_record")
	sendEnvelope(t, ctx, actor, "ready_ack", ReadyAckPayload{
		SessionID: "sess-1",
		ActorID:   "actor-1",
		Ready:     true,
	})
	cdEnv := readEnvelopeOfType(t, ctx, host, "start_countdown")
	var cd StartCountdownPayload
	_ = json.Unmarshal(cdEnv.Payload, &cd)
	if cd.SessionID != "sess-1" || cd.PreRollMs != 2400 || cd.RecordStartMediaSec != 30.0 {
		t.Fatalf("unexpected countdown payload: %+v", cd)
	}
}

func TestSlowClientDoesNotBlockRoom(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	rm := newRoom("proj-slow")
	go rm.run(ctx)

	fast := newClient("fast", rm, nil, Participant{ClientID: "fast", DisplayName: "Fast"})
	slow := newClient("slow", rm, nil, Participant{ClientID: "slow", DisplayName: "Slow"})
	// Fill slow's outbound channel completely before broadcasting
	for range clientSendCap {
		slow.send <- []byte(`{"type":"noop"}`)
	}

	rm.clients[fast] = struct{}{}
	rm.clients[slow] = struct{}{}

	rm.broadcastTyped("anchor_state", rm.anchor)

	// Fast client must receive the broadcast immediately, while slow client is evicted
	select {
	case <-fast.send:
	case <-time.After(500 * time.Millisecond):
		t.Fatal("fast client blocked by slow client")
	}
	if _, stillPresent := rm.clients[slow]; stillPresent {
		t.Fatal("expected slow client to be dropped on full channel")
	}
}

func TestBufferingWhilePausedDoesNotFreezeRoom(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hub := NewHub(ctx)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hub.ServeWS(w, r, "proj-buf")
	}))
	defer srv.Close()

	host := dialTestClient(t, ctx, srv.URL, "?name=Director&role=host")
	defer func() { _ = host.CloseNow() }()
	actor := dialTestClient(t, ctx, srv.URL, "?name=Spike&role=actor&actorId=actor-1")
	defer func() { _ = actor.CloseNow() }()

	// Consume initial anchor_state
	_ = readEnvelopeOfType(t, ctx, host, "anchor_state")
	_ = readEnvelopeOfType(t, ctx, actor, "anchor_state")

	// 1. Buffering while paused must NOT move room into waiting_for
	sendEnvelope(t, ctx, actor, "buffering", BufferingPayload{Buffering: true})
	// Duplicate buffering:false / buffering:false must not break subsequent buffering cycles
	sendEnvelope(t, ctx, actor, "buffering", BufferingPayload{Buffering: false})
	sendEnvelope(t, ctx, actor, "buffering", BufferingPayload{Buffering: false})

	// 2. Host sends Play -> actor buffers -> waiting_for -> actor clears -> playing
	pos := 1.0
	sendEnvelope(t, ctx, host, "transport_cmd", TransportCmdPayload{Action: "play", MediaSec: &pos})
	env := readEnvelopeOfType(t, ctx, host, "anchor_state")
	var anchor AnchorState
	_ = json.Unmarshal(env.Payload, &anchor)
	if anchor.State != "playing" {
		t.Fatalf("expected playing state (paused buffering must not freeze room), got %+v", anchor)
	}

	sendEnvelope(t, ctx, actor, "buffering", BufferingPayload{Buffering: true})
	waitEnv := readEnvelopeOfType(t, ctx, host, "anchor_state")
	_ = json.Unmarshal(waitEnv.Payload, &anchor)
	if anchor.State != "waiting_for" || len(anchor.WaitingFor) != 1 {
		t.Fatalf("expected waiting_for state, got %+v", anchor)
	}

	sendEnvelope(t, ctx, actor, "buffering", BufferingPayload{Buffering: false})
	resumedEnv := readEnvelopeOfType(t, ctx, host, "anchor_state")
	_ = json.Unmarshal(resumedEnv.Payload, &anchor)
	if anchor.State != "playing" {
		t.Fatalf("expected resumed playing state, got %+v", anchor)
	}
}
