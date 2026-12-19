package events

import "testing"

func TestSubscribe(t *testing.T) {
	var b Bus
	b.Emit(Event{Kind: Started}) // no subscribers: dropped, nothing kept
	ch, stop := b.Subscribe(4)
	b.Emit(Event{Kind: Progress, Bytes: 10})
	if e := <-ch; e.Kind != Progress || e.Bytes != 10 || e.Time.IsZero() {
		t.Fatalf("%+v", e)
	}
	stop()
	b.Emit(Event{Kind: Completed}) // must not panic after stop
	var nilBus *Bus
	nilBus.Emit(Event{})
}

func TestFullSubscriberDoesNotBlock(t *testing.T) {
	var b Bus
	_, stop := b.Subscribe(1)
	defer stop()
	for i := 0; i < 100; i++ {
		b.Emit(Event{Kind: Progress})
	}
}
