package engine

import (
	"context"
	"net"
	"time"

	"github.com/AnoRebel/halyard/core/pkg/discovery"
	"github.com/AnoRebel/halyard/core/pkg/events"
)

// Visibility says whether other devices on the user's networks see this one:
// a visible device announces itself on the local network (mDNS) and answers
// every identity probe; a hidden one does neither, except that it answers
// probes from paired devices.
type Visibility struct {
	Hidden  bool      `json:"hidden"`         // the setting, or Config.Hidden
	Visible bool      `json:"visible"`        // announced and answering everyone now
	Until   time.Time `json:"until,omitzero"` // while hidden: visible until then
}

// Visibility reports this device's visibility now.
func (e *Engine) Visibility() Visibility {
	e.mu.Lock()
	until := e.visUntil
	e.mu.Unlock()
	h := e.cfg.Hidden || e.ReceiveSettings().Hidden
	v := Visibility{Hidden: h, Visible: !h}
	if h && time.Now().Before(until) {
		v.Visible, v.Until = true, until
	}
	return v
}

// ShowFor makes a hidden device visible for d; 0 hides it again at once.
func (e *Engine) ShowFor(d time.Duration) Visibility {
	e.mu.Lock()
	e.visUntil = time.Time{}
	if d > 0 {
		e.visUntil = time.Now().Add(d)
	}
	e.mu.Unlock()
	e.visibilityChanged()
	return e.Visibility()
}

func (e *Engine) visibilityChanged() {
	e.mu.Lock()
	close(e.visCh)
	e.visCh = make(chan struct{})
	e.mu.Unlock()
	e.events.Emit(events.Event{Kind: events.Visibility}) // the tray and Settings follow it
}

func (e *Engine) visibilityWatch() <-chan struct{} {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.visCh
}

// Announce announces this device on the local network for a LAN listener
// (a no-op for others) while it is visible, following changes until stop.
// The error is the first announcement's, when visible at the start.
func (e *Engine) Announce(ln *Listener) (stop func(), err error) {
	ua, ok := ln.Addr().(*net.UDPAddr)
	if ln.Transport.Name() != discovery.TransportLAN || !ok || ua.IP.IsLoopback() {
		return func() {}, nil
	}
	a := discovery.Announcement{DeviceID: e.id.ID(), Port: ua.Port}
	announce := e.announce
	if announce == nil {
		var lan discovery.LAN
		announce = lan.Announce
	}
	var unannounce func()
	watch := e.visibilityWatch()
	v := e.Visibility()
	if v.Visible {
		if unannounce, err = announce(a); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			var expire <-chan time.Time
			var t *time.Timer
			if !v.Until.IsZero() {
				t = time.NewTimer(time.Until(v.Until))
				expire = t.C
			}
			select {
			case <-ctx.Done():
			case <-watch:
			case <-expire:
			}
			if t != nil {
				t.Stop()
			}
			if ctx.Err() != nil {
				if unannounce != nil {
					unannounce()
				}
				return
			}
			watch = e.visibilityWatch()
			v = e.Visibility()
			switch {
			case v.Visible && unannounce == nil:
				unannounce, _ = announce(a) // ponytail: a failure here stays silent until the next change
			case !v.Visible && unannounce != nil:
				unannounce()
				unannounce = nil
			}
		}
	}()
	return func() { cancel(); <-done }, nil
}
