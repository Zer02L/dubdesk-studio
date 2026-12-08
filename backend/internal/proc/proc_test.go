package proc

import (
	"bytes"
	"context"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestSupervisorStartAndGracefulShutdown(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX sh for test subprocess")
	}

	sup := NewSupervisor()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var stdout syncBuffer
	gc, err := sup.Start(ctx, "sh", []string{"-c", "echo ready; sleep 10"}, Options{
		Stdout:    &stdout,
		PipeStdin: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if strings.Contains(stdout.String(), "ready") {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(stdout.String(), "ready") {
		t.Fatalf("expected child process stdout 'ready', got %q", stdout.String())
	}

	if sup.ActiveCount() != 1 {
		t.Fatalf("expected 1 active process, got %d", sup.ActiveCount())
	}

	shutCtx, shutCancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer shutCancel()
	if err := sup.Shutdown(shutCtx); err != nil {
		t.Fatal(err)
	}

	select {
	case <-gc.Done():
	case <-time.After(2 * time.Second):
		t.Fatal("process did not exit after Shutdown")
	}
}
