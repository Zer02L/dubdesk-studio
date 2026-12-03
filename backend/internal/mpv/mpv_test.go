package mpv

import (
	"context"
	"encoding/json"
	"net"
	"strings"
	"testing"
	"time"
)

func TestMpvIPCLargeBufferAndEchoSuppression(t *testing.T) {
	clientConn, serverConn := net.Pipe()
	defer func() { _ = serverConn.Close() }()

	// Drain client commands on the mock mpv server side
	cmdCh := make(chan string, 16)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := serverConn.Read(buf)
			if err != nil {
				return
			}
			cmdCh <- string(buf[:n])
		}
	}()

	c := AttachConn(clientConn)
	defer func() { _ = c.Close() }()

	// Consume initial observe_property commands
	time.Sleep(30 * time.Millisecond)

	// Send a >128KB JSON line (would fail default 64KB bufio.Scanner)
	hugeData := strings.Repeat("x", 130*1024)
	hugeReply, _ := json.Marshal(map[string]any{
		"event": "property-change",
		"name":  "track-list",
		"data":  hugeData,
	})
	if _, err := serverConn.Write(append(hugeReply, '\n')); err != nil {
		t.Fatal(err)
	}

	// Send Seek(12.5) -> then simulate immediate echo from mpv within 150ms -> must be suppressed
	if err := c.Seek(context.Background(), 12.5); err != nil {
		t.Fatal(err)
	}
	echoMsg, _ := json.Marshal(map[string]any{
		"event": "property-change",
		"name":  "time-pos",
		"data":  12.52,
	})
	if _, err := serverConn.Write(append(echoMsg, '\n')); err != nil {
		t.Fatal(err)
	}

	select {
	case ev := <-c.Events():
		if ev.Type == "seek" {
			t.Fatalf("expected seek echo to be suppressed, got %+v", ev)
		}
	case <-time.After(80 * time.Millisecond):
	}

	// Now send an external seek to 45.0s -> must be emitted
	extMsg, _ := json.Marshal(map[string]any{
		"event": "property-change",
		"name":  "time-pos",
		"data":  45.0,
	})
	if _, err := serverConn.Write(append(extMsg, '\n')); err != nil {
		t.Fatal(err)
	}

	select {
	case ev := <-c.Events():
		if ev.Type != "seek" || ev.PosSec != 45.0 {
			t.Fatalf("expected external seek to 45.0, got %+v", ev)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for external seek event")
	}
}
