package eventbus

import (
	"sync"
	"testing"
	"time"
)

func TestBusSubscribePublishAndUnsubscribe(t *testing.T) {
	bus := New()
	defer bus.Close()

	ch, unsub := bus.Subscribe("logs", 4)
	if got := bus.SubscriberCount("logs"); got != 1 {
		t.Fatalf("expected 1 subscriber, got %d", got)
	}

	bus.Publish(Event{Topic: "logs", Type: "http", Payload: "GET /api/health 200"})
	bus.Publish(Event{Topic: "metrics", Type: "tick", Payload: 1})

	select {
	case ev := <-ch:
		if ev.Type != "http" || ev.Topic != "logs" {
			t.Fatalf("unexpected event: %+v", ev)
		}
		if ev.Timestamp.IsZero() {
			t.Fatal("expected timestamp to be auto-populated")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event")
	}

	unsub()
	unsub() // idempotent

	if got := bus.SubscriberCount("logs"); got != 0 {
		t.Fatalf("expected 0 subscribers after unsub, got %d", got)
	}
}

func TestBusNonBlockingSlowConsumer(t *testing.T) {
	bus := New()
	defer bus.Close()

	ch, unsub := bus.Subscribe("logs", 2)
	defer unsub()

	for i := 0; i < 50; i++ {
		bus.Publish(Event{Topic: "logs", Type: "burst", Payload: i})
	}

	if len(ch) != 2 {
		t.Fatalf("expected bounded buffer of 2, got %d", len(ch))
	}
}

func TestBusConcurrentPublishAndClose(t *testing.T) {
	bus := New()
	var wg sync.WaitGroup

	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			ch, unsub := bus.Subscribe("logs", 8)
			defer unsub()

			for j := 0; j < 50; j++ {
				bus.Publish(Event{Topic: "logs", Type: "worker", Payload: id})
				select {
				case <-ch:
				default:
				}
			}
		}(i)
	}

	wg.Wait()
	bus.Close()
	bus.Close() // idempotent

	ch, unsub := bus.Subscribe("logs", 1)
	defer unsub()
	if _, ok := <-ch; ok {
		t.Fatal("expected closed channel after bus.Close()")
	}
}
