package proc

import (
	"context"
	"io"
	"os/exec"
	"sync"
	"time"
)

// Options configures child process group startup.
type Options struct {
	Dir       string
	Env       []string
	Stdout    io.Writer
	Stderr    io.Writer
	PipeStdin bool
}

// GroupCmd wraps an os/exec.Cmd bound to an OS process group / Windows Job Object
// so cancelling or shutting down kills the entire process tree cleanly.
type GroupCmd struct {
	Cmd   *exec.Cmd
	Stdin io.WriteCloser

	mu      sync.Mutex
	closed  bool
	cleanup func()
	doneCh  chan struct{}
	waitErr error
}

// Supervisor tracks active child process groups for centralized graceful shutdown.
type Supervisor struct {
	mu     sync.Mutex
	active map[*GroupCmd]struct{}
}

// NewSupervisor creates a process group supervisor.
func NewSupervisor() *Supervisor {
	return &Supervisor{
		active: make(map[*GroupCmd]struct{}),
	}
}

// Start launches name with args inside a process group / Job Object and tracks it in the supervisor.
func (s *Supervisor) Start(ctx context.Context, name string, args []string, opts Options) (*GroupCmd, error) {
	//nolint:noctx // context cancellation triggers GracefulStop (stdin "q\n" + process-group kill) below rather than immediate single-PID SIGKILL
	cmd := exec.Command(name, args...)
	cmd.Dir = opts.Dir
	if len(opts.Env) > 0 {
		cmd.Env = opts.Env
	}
	cmd.Stdout = opts.Stdout
	cmd.Stderr = opts.Stderr

	var stdin io.WriteCloser
	var err error
	if opts.PipeStdin {
		stdin, err = cmd.StdinPipe()
		if err != nil {
			return nil, err
		}
	}

	prepareCmd(cmd)
	if err := cmd.Start(); err != nil {
		if stdin != nil {
			_ = stdin.Close()
		}
		return nil, err
	}

	cleanup, err := attachProcessGroup(cmd)
	if err != nil {
		_ = killProcessGroup(cmd)
		_ = cmd.Wait()
		if stdin != nil {
			_ = stdin.Close()
		}
		return nil, err
	}

	gc := &GroupCmd{
		Cmd:     cmd,
		Stdin:   stdin,
		cleanup: cleanup,
		doneCh:  make(chan struct{}),
	}

	s.mu.Lock()
	s.active[gc] = struct{}{}
	s.mu.Unlock()

	go func() {
		gc.waitErr = cmd.Wait()
		close(gc.doneCh)

		gc.mu.Lock()
		if gc.cleanup != nil {
			gc.cleanup()
			gc.cleanup = nil
		}
		gc.closed = true
		gc.mu.Unlock()

		s.mu.Lock()
		delete(s.active, gc)
		s.mu.Unlock()
	}()

	// Watch context cancellation to trigger graceful stop then tree kill.
	go func() {
		select {
		case <-ctx.Done():
			_ = gc.GracefulStop(500 * time.Millisecond)
		case <-gc.doneCh:
		}
	}()

	return gc, nil
}

// Wait blocks until the command exits and returns its Wait error.
func (g *GroupCmd) Wait() error {
	<-g.doneCh
	return g.waitErr
}

// Done returns a channel closed when the process exits.
func (g *GroupCmd) Done() <-chan struct{} {
	return g.doneCh
}

// GracefulStop writes "q\n" to stdin if piped (allowing FFmpeg to finalize headers),
// waits up to timeout, and then forcibly kills the whole process tree.
func (g *GroupCmd) GracefulStop(timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 300 * time.Millisecond
	}
	g.mu.Lock()
	if g.closed {
		g.mu.Unlock()
		return nil
	}
	stdin := g.Stdin
	g.Stdin = nil
	g.mu.Unlock()

	if stdin != nil {
		_, _ = io.WriteString(stdin, "q\n")
		_ = stdin.Close()
	}

	select {
	case <-g.doneCh:
		return nil
	case <-time.After(timeout):
	}

	return killProcessGroup(g.Cmd)
}

// Kill immediately terminates the process tree.
func (g *GroupCmd) Kill() error {
	return killProcessGroup(g.Cmd)
}

// ActiveCount returns the number of currently running supervised child processes.
func (s *Supervisor) ActiveCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.active)
}

// Shutdown stops all active child process groups and waits up to ctx deadline.
func (s *Supervisor) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	list := make([]*GroupCmd, 0, len(s.active))
	for gc := range s.active {
		list = append(list, gc)
	}
	s.mu.Unlock()

	var wg sync.WaitGroup
	for _, gc := range list {
		wg.Add(1)
		go func(c *GroupCmd) {
			defer wg.Done()
			_ = c.GracefulStop(300 * time.Millisecond)
		}(gc)
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		for _, gc := range list {
			_ = gc.Kill()
		}
		return ctx.Err()
	}
}
