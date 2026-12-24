package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// monitoredTarget is the HTTP server every monitor probes, one path per
// monitor. It is also the referee: what a tool executed is counted here, from
// the requests that really arrived, never from what the tool says about itself.
type monitoredTarget struct {
	server  *http.Server
	port    int
	latency time.Duration
	conns   atomic.Int64

	mu   sync.Mutex
	hits map[int][]time.Time
}

const targetPathPrefix = "/monitor/"

func startTarget(ctx context.Context, latency time.Duration) (*monitoredTarget, error) {
	// All interfaces: the containers reach it through the host gateway.
	listener, err := new(net.ListenConfig).Listen(ctx, "tcp", ":0")
	if err != nil {
		return nil, fmt.Errorf("listen: %w", err)
	}

	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return nil, fmt.Errorf("%w: %s", errUnexpectedAddr, listener.Addr())
	}

	target := &monitoredTarget{port: addr.Port, latency: latency, hits: map[int][]time.Time{}}

	mux := http.NewServeMux()
	mux.HandleFunc(targetPathPrefix+"{id}", target.serve)

	target.server = &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		ConnState: func(_ net.Conn, state http.ConnState) {
			if state == http.StateNew {
				target.conns.Add(1)
			}
		},
	}

	go func() {
		if err := target.server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.ErrorContext(ctx, "target server stopped", "error", err)
		}
	}()

	return target, nil
}

var errUnexpectedAddr = errors.New("unexpected listener address")

func (t *monitoredTarget) serve(writer http.ResponseWriter, r *http.Request) {
	now := time.Now()

	id, err := strconv.Atoi(r.PathValue("id"))
	if err != nil {
		http.NotFound(writer, r)

		return
	}

	t.mu.Lock()
	t.hits[id] = append(t.hits[id], now)
	t.mu.Unlock()

	time.Sleep(t.latency)

	writer.Header().Set("Content-Type", "text/plain")
	_, _ = writer.Write([]byte("200 ok"))
}

// url is the address of a monitor, seen from the containers.
func (t *monitoredTarget) url(monitor int) string {
	return "http://" + net.JoinHostPort(targetHost, strconv.Itoa(t.port)) + targetPathPrefix + strconv.Itoa(monitor)
}

func (t *monitoredTarget) close() { _ = t.server.Close() }

func (t *monitoredTarget) connections() int64 { return t.conns.Load() }

// totalHits is every probe received since the target started.
func (t *monitoredTarget) totalHits() int {
	t.mu.Lock()
	defer t.mu.Unlock()

	total := 0
	for _, hits := range t.hits {
		total += len(hits)
	}

	return total
}

// snapshot copies the probes received so far.
func (t *monitoredTarget) snapshot() map[int][]time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()

	out := make(map[int][]time.Time, len(t.hits))
	for id, hits := range t.hits {
		out[id] = slices.Clone(hits)
	}

	return out
}
