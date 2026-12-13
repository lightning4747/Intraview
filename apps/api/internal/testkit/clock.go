package testkit

import (
	"fmt"
	"sync"
	"time"
)

// FixedClock provides a thread-safe, controllable deterministic clock for tests.
type FixedClock struct {
	mu  sync.Mutex
	now time.Time
}

func NewFixedClock(initial time.Time) *FixedClock {
	return &FixedClock{now: initial.UTC()}
}

func (c *FixedClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *FixedClock) Advance(d time.Duration) time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
	return c.now
}

// SeqID produces deterministic UUID-formatted identifiers for tests.
type SeqID struct {
	mu  sync.Mutex
	seq uint64
}

func NewSeqID() *SeqID {
	return &SeqID{}
}

func (g *SeqID) Next() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.seq++
	return fmt.Sprintf("00000000-0000-4000-8000-%012d", g.seq)
}
