package webui

import (
	"context"
	"sync"
	"time"

	"ghostwire/internal/domain"
	"ghostwire/internal/port"
)

type managedServer struct {
	svc    port.ServerPort
	cancel context.CancelFunc
	done   chan struct{}

	mu     sync.Mutex
	stop   bool
	start  error
	finish error
}

func StartManagedServer(svc port.ServerPort, opts port.ServeOptions) (ServerControl, error) {
	m := newManagedServer(svc, opts)
	select {
	case <-m.done:
		m.mu.Lock()
		err := m.finish
		m.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return nil, domain.NewError(domain.ErrInternal, "server stopped unexpectedly")
	case <-time.After(250 * time.Millisecond):
		return m, nil
	}
}

func newManagedServer(svc port.ServerPort, opts port.ServeOptions) *managedServer {
	ctx, cancel := context.WithCancel(context.Background())
	m := &managedServer{
		svc:    svc,
		cancel: cancel,
		done:   make(chan struct{}),
	}
	go func() {
		defer close(m.done)
		err := svc.Serve(opts, ctx)
		m.mu.Lock()
		m.finish = err
		m.mu.Unlock()
	}()
	return m
}

func (m *managedServer) Stats() port.ServerStats {
	return m.svc.Stats()
}

func (m *managedServer) Stop() {
	m.mu.Lock()
	if m.stop {
		m.mu.Unlock()
		return
	}
	m.stop = true
	m.mu.Unlock()
	m.cancel()
	<-m.done
}

