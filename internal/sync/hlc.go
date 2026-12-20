// Package sync implements the client side of the op-log sync protocol:
// push pending outbox ops, pull remote ops, merge by HLC last-writer-wins.
package sync

import (
	"fmt"
	"sync"
	"time"
)

// HLC is a hybrid logical clock: physical milliseconds + a logical counter.
// The serialized form sorts lexicographically in time order.
type HLC struct {
	Physical int64  `json:"p"`
	Logical  uint32 `json:"c"`
}

func (h HLC) String() string { return fmt.Sprintf("%016x-%08x", h.Physical, h.Logical) }

type Clock struct {
	mu   sync.Mutex
	last HLC
	dev  string // device ID, tiebreaker appended as @dev
}

func NewClock(device string) *Clock { return &Clock{dev: device} }

// Now stamps a local event.
func (c *Clock) Now() HLC {
	c.mu.Lock()
	defer c.mu.Unlock()
	phys := time.Now().UnixMilli()
	if phys > c.last.Physical {
		c.last = HLC{Physical: phys}
	} else {
		c.last.Logical++
	}
	return c.last
}

// Observe absorbs a remote timestamp so future local stamps sort after it.
func (c *Clock) Observe(remote HLC) {
	c.mu.Lock()
	defer c.mu.Unlock()
	phys := time.Now().UnixMilli()
	switch {
	case phys > c.last.Physical && phys > remote.Physical:
		c.last = HLC{Physical: phys}
	case remote.Physical > c.last.Physical:
		c.last = HLC{Physical: remote.Physical, Logical: remote.Logical + 1}
	case remote.Physical == c.last.Physical && remote.Logical >= c.last.Logical:
		c.last.Logical = remote.Logical + 1
	default:
		c.last.Logical++
	}
}
