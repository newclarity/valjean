package exthost

import (
	"context"
	"os"
	"os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// stopWait is how long a running call gets to finish after an interrupt.
const stopWait = 3 * time.Second

// guard makes sure no extension outlives Valjean. While any program runs, an
// interrupt first cancels the running call, then stops the programs, then ends
// Valjean.
type guard struct {
	exit func(int)
	// calling is held while a call runs, and forever after an interrupt.
	calling     sync.Mutex
	interrupted atomic.Bool
	// foreground is set while a program has the terminal; it gets the user's
	// Ctrl-C itself.
	foreground atomic.Bool

	mu       sync.Mutex
	sessions map[session]struct{}
	signals  chan os.Signal
	cancel   context.CancelFunc
	stopped  chan struct{}
}

func newGuard(exit func(int)) *guard {
	if exit == nil {
		exit = os.Exit
	}
	return &guard{exit: exit, sessions: map[session]struct{}{}}
}

// call runs one call to an extension, with a context an interrupt cancels.
// After an interrupt it doesn't return, because the process is ending.
func (g *guard) call(ctx context.Context, f func(context.Context) error) (err error) {
	var cancel context.CancelFunc

	ctx, cancel = context.WithCancel(ctx)
	g.calling.Lock()
	g.mu.Lock()
	g.cancel = cancel
	g.mu.Unlock()
	err = f(ctx)
	cancel()
	g.calling.Unlock()
	if g.interrupted.Load() {
		select {}
	}
	return err
}

// watch adds a session that has a program running.
func (g *guard) watch(s session) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.sessions[s] = struct{}{}
	if g.signals != nil {
		return
	}
	g.signals = make(chan os.Signal, 2)
	g.stopped = make(chan struct{})
	signal.Notify(g.signals, os.Interrupt, syscall.SIGTERM)
	go g.wait(g.signals, g.stopped)
}

// unwatch forgets a session that has ended, and with the last one gives
// interrupts back their usual meaning.
func (g *guard) unwatch(s session) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.sessions, s)
	if len(g.sessions) > 0 || g.signals == nil || g.interrupted.Load() {
		return
	}
	signal.Stop(g.signals)
	close(g.stopped)
	g.signals = nil
}

func (g *guard) wait(signals chan os.Signal, stopped chan struct{}) {
	var sig os.Signal
	var idle chan struct{}
	var code int

	for {
		select {
		case <-stopped:
			return
		case sig = <-signals:
		}
		if sig != os.Interrupt || !g.foreground.Load() {
			break
		}
	}
	g.interrupted.Store(true)
	g.mu.Lock()
	if g.cancel != nil {
		g.cancel()
	}
	g.mu.Unlock()
	idle = make(chan struct{})
	go func() {
		g.calling.Lock()
		close(idle)
	}()
	select {
	case <-idle:
	case <-time.After(stopWait):
	case <-signals:
	}
	g.close()
	code = 130
	if sig == syscall.SIGTERM {
		code = 143
	}
	g.exit(code)
}

// close stops every session.
func (g *guard) close() {
	var sessions []session

	g.mu.Lock()
	for s := range g.sessions {
		sessions = append(sessions, s)
	}
	g.mu.Unlock()
	for _, s := range sessions {
		s.close()
	}
}
