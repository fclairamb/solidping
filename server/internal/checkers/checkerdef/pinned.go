package checkerdef

import (
	"strings"
	"time"
)

// Pinned connections (spec 2026-12-13-07).
//
// A broker check (an `mqtt` check with `shareConnection`) keeps its connection
// between runs so that the checks that listen through it miss no message. That
// connection lives in the same registry as the HTTP keep-alive transports, as a
// pinned entry: the registry never closes it for its age, and only closes it
// when its check has not run for idleLimit (the check was deleted, paused, or
// its job moved to another worker).

// PinnedConn is a connection a checker keeps between the runs of one check.
type PinnedConn interface {
	// Alive reports whether the connection can still be used.
	Alive() bool
	// Close closes the connection and everything it owns. It must not block
	// for long: the registry calls it from its sweep.
	Close()
}

const pinnedKeyPrefix = "pinned|"

// PinnedKey is the registry key of the connection owner (a worker) keeps for
// a check. Two workers of one process, in two regions, each keep their own.
func PinnedKey(owner, checkUID string) string {
	return pinnedKeyPrefix + owner + "|" + checkUID
}

// UnpinOwner closes every connection owner keeps, and returns how many: a
// worker that stops listens for nobody.
func UnpinOwner(owner string) int {
	return defaultKeepAlivePool.unpinPrefix(pinnedKeyPrefix + owner + "|")
}

// PinnedConnFor returns the kept connection of key and marks it used, so the
// sweep leaves it alone for another idleLimit.
func PinnedConnFor(key string) (PinnedConn, bool) {
	return defaultKeepAlivePool.pinnedGet(key, true)
}

// PinnedConnAlive reports whether key has a kept connection that is alive,
// without marking it used.
func PinnedConnAlive(key string) bool {
	conn, ok := defaultKeepAlivePool.pinnedGet(key, false)

	return ok && conn.Alive()
}

// PinnedConnUsable reports whether key has a kept connection that is alive
// and was pinned with this tag, without marking it used. The tag stands for
// the settings the connection was opened with: a check whose settings changed
// must not ride a connection opened with the old ones.
func PinnedConnUsable(key, tag string) bool {
	return defaultKeepAlivePool.pinnedUsable(key, tag)
}

// PinConn keeps conn under key until its check has not used it for idleLimit.
// A connection already kept under key is closed. See PinnedConnUsable for tag.
func PinConn(key string, conn PinnedConn, tag string, idleLimit time.Duration) {
	defaultKeepAlivePool.pin(key, conn, tag, idleLimit)
}

// UnpinConn closes the connection kept under key, if any.
func UnpinConn(key string) {
	defaultKeepAlivePool.unpin(key)
}

// PinnedConnCount returns how many pinned connections the process keeps, and
// how many of them are alive.
func PinnedConnCount() (int, int) {
	return defaultKeepAlivePool.pinnedCount()
}

func (p *keepAlivePool) pinnedGet(key string, touch bool) (PinnedConn, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	entry, exists := p.entries[key]
	if !exists || !entry.pinned {
		return nil, false
	}

	if touch {
		entry.mu.Lock()
		entry.lastUsed = p.now()
		entry.mu.Unlock()
	}

	return entry.conn, true
}

func (p *keepAlivePool) pinnedUsable(key, tag string) bool {
	p.mu.Lock()
	entry, exists := p.entries[key]
	p.mu.Unlock()

	return exists && entry.pinned && entry.tag == tag && entry.conn.Alive()
}

func (p *keepAlivePool) pin(key string, conn PinnedConn, tag string, idleLimit time.Duration) {
	now := p.now()
	entry := &keepAliveEntry{
		created:   now,
		lastUsed:  now,
		pinned:    true,
		idleLimit: idleLimit,
		conn:      conn,
		tag:       tag,
		close:     conn.Close,
	}

	p.mu.Lock()
	previous := p.entries[key]
	p.entries[key] = entry

	// The HTTP entries are swept by the probes themselves. A pinned entry
	// whose check stopped running has no probe left to sweep it, so pinned
	// entries bring their own sweep, which stops with the last of them.
	if p.sweepStop == nil {
		p.sweepStop = make(chan struct{})

		go p.sweepPinned(p.sweepStop)
	}

	p.mu.Unlock()

	if previous != nil {
		previous.close()
	}
}

// stopSweepIfUnpinnedLocked stops the sweep of pinned entries when none is
// left. The caller holds p.mu.
func (p *keepAlivePool) stopSweepIfUnpinnedLocked() {
	if p.sweepStop == nil {
		return
	}

	for _, entry := range p.entries {
		if entry.pinned {
			return
		}
	}

	close(p.sweepStop)
	p.sweepStop = nil
}

func (p *keepAlivePool) unpin(key string) {
	p.mu.Lock()
	entry, exists := p.entries[key]
	if exists && entry.pinned {
		delete(p.entries, key)
		p.stopSweepIfUnpinnedLocked()
	}
	p.mu.Unlock()

	if exists && entry.pinned {
		entry.close()
	}
}

func (p *keepAlivePool) unpinPrefix(prefix string) int {
	var closing []*keepAliveEntry

	p.mu.Lock()

	for key, entry := range p.entries {
		if entry.pinned && strings.HasPrefix(key, prefix) {
			delete(p.entries, key)

			closing = append(closing, entry)
		}
	}

	p.stopSweepIfUnpinnedLocked()
	p.mu.Unlock()

	for _, entry := range closing {
		entry.close()
	}

	return len(closing)
}

func (p *keepAlivePool) pinnedCount() (int, int) {
	p.mu.Lock()
	defer p.mu.Unlock()

	total, alive := 0, 0

	for _, entry := range p.entries {
		if !entry.pinned {
			continue
		}

		total++

		if entry.conn.Alive() {
			alive++
		}
	}

	return total, alive
}

// sweepPinned runs the sweep every keepAliveSweepEvery until stop is closed,
// which happens when the registry holds no pinned entry any more.
func (p *keepAlivePool) sweepPinned(stop <-chan struct{}) {
	ticker := time.NewTicker(keepAliveSweepEvery)
	defer ticker.Stop()

	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			p.sweepPinnedOnce()
		}
	}
}

// sweepPinnedOnce sweeps, and stops the sweep when no pinned entry is left.
func (p *keepAlivePool) sweepPinnedOnce() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.sweepNowLocked(p.now())
	p.stopSweepIfUnpinnedLocked()
}
