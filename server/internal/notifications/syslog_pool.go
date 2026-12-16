package notifications

import (
	"context"
	"net"
	"sync"
	"time"

	"github.com/fclairamb/solidping/server/internal/auditstream"
)

// syslogPool keeps one connection per stream (per integration) in this
// process, between delivery runs. The engine's lease guarantees one writer
// per stream at a time; the entry lock covers the idle closer and shutdown.
type syslogPool struct {
	idle time.Duration

	mu      sync.Mutex
	entries map[string]*syslogEntry
	// dials counts the connections opened, for the tests.
	dials int
}

type syslogEntry struct {
	mu          sync.Mutex
	conn        net.Conn
	fingerprint string
	timer       *time.Timer
	// uses counts the arms of the idle closer: a closer that fires after a
	// newer use leaves the connection alone.
	uses int
}

func newSyslogPool(idle time.Duration) *syslogPool {
	return &syslogPool{idle: idle, entries: map[string]*syslogEntry{}}
}

//nolint:gochecknoglobals // the process-wide syslog connections
var defaultSyslogPool = newSyslogPool(syslogIdleTimeout)

// CloseSyslogConnections closes every kept syslog connection (shutdown).
func CloseSyslogConnections() {
	defaultSyslogPool.closeAll()
}

func (p *syslogPool) entry(key string) *syslogEntry {
	p.mu.Lock()
	defer p.mu.Unlock()

	entry, ok := p.entries[key]
	if !ok {
		entry = &syslogEntry{}
		p.entries[key] = entry
	}

	return entry
}

func (p *syslogPool) dial(ctx context.Context, target *auditstream.Target, cfg *syslogConfig) (net.Conn, error) {
	conn, err := dialSyslog(ctx, target.Guard, cfg)
	if err != nil {
		return nil, err
	}

	p.mu.Lock()
	p.dials++
	p.mu.Unlock()

	return conn, nil
}

func (p *syslogPool) dialCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.dials
}

// send writes frames on the stream's connection: the kept one when its
// settings did not change, else a new one. A batch that fails on a kept
// connection (dropped by a firewall while idle) is retried once, at once, on
// a fresh connection before it counts as a failed attempt. A failed
// connection is always closed.
func (p *syslogPool) send(ctx context.Context, target *auditstream.Target, cfg *syslogConfig, frames []byte) error {
	entry := p.entry(target.Integration.UID)

	entry.mu.Lock()
	defer entry.mu.Unlock()

	if entry.conn != nil && entry.fingerprint != cfg.fingerprint {
		entry.closeLocked()
	}

	reused := entry.conn != nil
	if !reused {
		conn, err := p.dial(ctx, target, cfg)
		if err != nil {
			return err
		}

		entry.conn, entry.fingerprint = conn, cfg.fingerprint
	}

	err := writeSyslogBatch(entry.conn, frames)
	if err != nil {
		entry.closeLocked()

		if !reused {
			return err
		}

		conn, dialErr := p.dial(ctx, target, cfg)
		if dialErr != nil {
			return dialErr
		}

		entry.conn, entry.fingerprint = conn, cfg.fingerprint

		if err = writeSyslogBatch(conn, frames); err != nil {
			entry.closeLocked()

			return err
		}
	}

	entry.armIdleLocked(p.idle)

	return nil
}

// armIdleLocked (re)starts the idle closer of a used connection.
func (e *syslogEntry) armIdleLocked(idle time.Duration) {
	if e.timer != nil {
		e.timer.Stop()
	}

	e.uses++
	use := e.uses
	e.timer = time.AfterFunc(idle, func() {
		e.mu.Lock()
		defer e.mu.Unlock()

		if e.uses == use {
			e.closeLocked()
		}
	})
}

func (e *syslogEntry) closeLocked() {
	if e.conn != nil {
		_ = e.conn.Close()
		e.conn = nil
	}

	if e.timer != nil {
		e.timer.Stop()
		e.timer = nil
	}
}

func (p *syslogPool) closeAll() {
	p.mu.Lock()
	entries := make([]*syslogEntry, 0, len(p.entries))

	for _, entry := range p.entries {
		entries = append(entries, entry)
	}
	p.mu.Unlock()

	for _, entry := range entries {
		entry.mu.Lock()
		entry.closeLocked()
		entry.mu.Unlock()
	}
}
