package ipc

import (
	"errors"
	"sync"
	"time"
)

// Back-pressure for an attached client's output (ARCHITECTURE.md §5, §7).

// Default queue limits.
const (
	DefaultQueueCap   = 4 << 20
	DefaultQueueGrace = time.Second
)

// ErrTooSlow means the client stayed over its queue's cap for longer than the grace period;
// the server detaches it with the reason "too slow".
var ErrTooSlow = errors.New("too slow")

// ErrQueueClosed is returned once the queue is closed.
var ErrQueueClosed = errors.New("ipc: queue closed")

// Queue holds frames for a client's writer goroutine.
type Queue struct {
	mu     sync.Mutex
	cond   *sync.Cond
	frames []Frame
	bytes  int
	cap    int
	grace  time.Duration
	over   time.Time // when the queue went over the cap; zero while under it
	closed bool
	done   chan struct{} // closed with the queue
	now    func() time.Time
	// below and belowFn: belowFn is called once the queue holds at most below bytes (WhenBelow).
	below   int
	belowFn func()
}

// NewQueue returns a queue with a byte cap and a grace period (zero values: the defaults).
func NewQueue(cap int, grace time.Duration) *Queue {
	if cap <= 0 {
		cap = DefaultQueueCap
	}
	if grace <= 0 {
		grace = DefaultQueueGrace
	}
	q := &Queue{cap: cap, grace: grace, now: time.Now, done: make(chan struct{})}
	q.cond = sync.NewCond(&q.mu)
	return q
}

// Push adds a frame. It fails with ErrTooSlow when the queue has been over its cap for longer
// than the grace period; the frame is then dropped.
func (q *Queue) Push(f Frame) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return ErrQueueClosed
	}
	if q.bytes > q.cap {
		if q.over.IsZero() {
			q.over = q.now()
		} else if q.now().Sub(q.over) > q.grace {
			return ErrTooSlow
		}
	}
	q.frames = append(q.frames, f)
	q.bytes += len(f.Payload)
	q.cond.Signal()
	return nil
}

// Final queues a client's last frames past the cap, even when the queue would refuse them, and
// closes it (C12.21): the client is always told it is done. With drop (a client too slow for
// them), the frames still queued are dropped first; each is a whole write, so the terminal is
// left between two of them.
func (q *Queue) Final(drop bool, frames ...Frame) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed {
		return
	}
	if drop {
		clear(q.frames)
		q.frames, q.bytes = q.frames[:0], 0
	}
	for _, f := range frames {
		q.frames = append(q.frames, f)
		q.bytes += len(f.Payload)
	}
	q.close()
}

// Pop waits for the next frame. It returns false once the queue is closed and empty.
func (q *Queue) Pop() (Frame, bool) {
	q.mu.Lock()
	for len(q.frames) == 0 && !q.closed {
		q.cond.Wait()
	}
	if len(q.frames) == 0 {
		q.mu.Unlock()
		return Frame{}, false
	}
	f := q.frames[0]
	q.frames[0] = Frame{}
	q.frames = q.frames[1:]
	q.bytes -= len(f.Payload)
	if q.bytes <= q.cap {
		q.over = time.Time{}
	}
	var fn func()
	if q.belowFn != nil && q.bytes <= q.below {
		fn, q.belowFn = q.belowFn, nil
	}
	q.mu.Unlock()
	if fn != nil {
		fn()
	}
	return f, true
}

// WhenBelow calls fn once the queue holds at most n bytes: now, or from the writer's Pop
// (fn must not wait). A later call replaces fn; a queue that closes first never calls it.
func (q *Queue) WhenBelow(n int, fn func()) {
	q.mu.Lock()
	if q.closed {
		q.mu.Unlock()
		return
	}
	if q.bytes > n {
		q.below, q.belowFn = n, fn
		q.mu.Unlock()
		return
	}
	q.belowFn = nil
	q.mu.Unlock()
	fn()
}

// Stuck reports whether the queue has been over its cap for longer than the grace period: its
// client stopped reading.
func (q *Queue) Stuck() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.bytes > q.cap && !q.over.IsZero() && q.now().Sub(q.over) > q.grace
}

// Done is closed once the queue is closed.
func (q *Queue) Done() <-chan struct{} { return q.done }

// Len returns the bytes queued.
func (q *Queue) Len() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.bytes
}

// Close ends the queue: Pop returns what is left, then false.
func (q *Queue) Close() {
	q.mu.Lock()
	q.close()
	q.mu.Unlock()
}

func (q *Queue) close() {
	if q.closed {
		return
	}
	q.closed = true
	q.belowFn = nil
	close(q.done)
	q.cond.Broadcast()
}
