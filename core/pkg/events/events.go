// Package events is the engine's in-process session event stream. Emitting
// costs nothing and stores nothing unless a consumer subscribes (later
// changes attach stats or UIs as consumers).
package events

import (
	"sync"
	"time"
)

// Kinds of events.
const (
	Started   = "started"
	Progress  = "progress"
	Completed = "completed"
	Partial   = "partial" // ended with some files left out, by choice
	Failed    = "failed"
	Declined  = "declined"
	Paused    = "paused"
	Queued    = "queued"    // a transfer waits for its turn (Engine.TransferLimits)
	Held      = "held"      // sending: the recipient hasn't answered the offer yet
	Canceled  = "canceled"  // stopped and its saved state deleted (Engine.Cancel)
	Requested = "requested" // a received transfer waits for the user (Engine.Requests)
	Paired    = "paired"    // a device paired with a ticket this device issued; Peer is its ID, no Session
	// Audit records one remote file operation on this device (Peer, Op,
	// Grant, File, Error). It stays on this device: nothing sends events
	// anywhere unless a consumer the user turned on does.
	Audit = "audit"
	// Synced ends a folder sync run (Grant is the pair, Error its failure).
	Synced = "synced"
	// Themes: this device's synced themes changed (another device's edit).
	Themes = "themes"
	// Visibility: this device was hidden, shown or shown for a while (read
	// Engine.Visibility); no Session.
	Visibility = "visibility"
)

// Event describes something that happened in a session.
type Event struct {
	Time       time.Time `json:"time"`
	Kind       string    `json:"kind"`
	Session    string    `json:"session"`
	Direction  string    `json:"direction"` // "send" | "receive"
	Peer       string    `json:"peer,omitempty"`
	Path       string    `json:"path,omitempty"` // transport path, e.g. "loopback"
	Bytes      int64     `json:"bytes"`
	TotalBytes int64     `json:"total_bytes"`
	Chunks     int       `json:"chunks"`
	Recipients int       `json:"recipients,omitempty"`
	// BytesPerSecond is the rolling speed (last 5 s), AverageBytesPerSecond
	// the average since this run started; both are absent before 2 s of data
	// and when not running. ETASeconds is the time left at the rolling speed.
	BytesPerSecond        float64 `json:"bytes_per_second,omitempty"`
	AverageBytesPerSecond float64 `json:"average_bytes_per_second,omitempty"`
	ETASeconds            int64   `json:"eta_seconds,omitempty"`
	Error                 string  `json:"error,omitempty"`
	Op                    string  `json:"op,omitempty"`    // audit: list, stat, read, write, mkdir, remove, rename
	Grant                 string  `json:"grant,omitempty"` // audit: the grant (or sync pair) used
	File                  string  `json:"file,omitempty"`  // audit: the path asked for, as sent
}

// Bus fans events out to subscribers. The zero value is ready to use.
type Bus struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
	// Handle, when set, sees every event before subscribers do, on the
	// emitting goroutine: what it records is in place when Emit returns.
	// It must not emit on this bus.
	Handle func(Event)
}

// Emit hands e to Handle, then delivers it to every subscriber without
// blocking; a subscriber whose buffer is full misses the event.
func (b *Bus) Emit(e Event) {
	if b == nil {
		return
	}
	if e.Time.IsZero() {
		e.Time = time.Now()
	}
	if b.Handle != nil {
		b.Handle(e)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- e:
		default:
		}
	}
}

// Subscribe returns a channel of events and a function to stop.
func (b *Bus) Subscribe(buffer int) (<-chan Event, func()) {
	ch := make(chan Event, buffer)
	b.mu.Lock()
	if b.subs == nil {
		b.subs = map[chan Event]struct{}{}
	}
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		if _, ok := b.subs[ch]; ok {
			delete(b.subs, ch)
			close(ch)
		}
		b.mu.Unlock()
	}
}
