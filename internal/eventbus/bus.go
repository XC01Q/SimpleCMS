package eventbus

import (
	"sync"
	"time"
)

// Event represents a domain or telemetry notification broadcast over SSE.
type Event struct {
	Topic     string    `json:"topic"`
	Type      string    `json:"type"`
	Payload   any       `json:"payload"`
	Timestamp time.Time `json:"timestamp"`
}

type subscriber struct {
	ch chan Event
}

// Bus is a thread-safe, non-blocking pub/sub event bus for SSE streams.
type Bus struct {
	mu     sync.RWMutex
	subs   map[string]map[uint64]*subscriber
	nextID uint64
	closed bool
}

// New creates an initialized EventBus.
func New() *Bus {
	return &Bus{
		subs: make(map[string]map[uint64]*subscriber),
	}
}

// Subscribe registers a listener on topic with a bounded buffer and returns an unsubscribe func.
func (b *Bus) Subscribe(topic string, bufSize int) (<-chan Event, func()) {
	if bufSize <= 0 {
		bufSize = 32
	}

	ch := make(chan Event, bufSize)

	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		close(ch)
		return ch, func() {}
	}

	b.nextID++
	id := b.nextID
	if _, ok := b.subs[topic]; !ok {
		b.subs[topic] = make(map[uint64]*subscriber)
	}
	b.subs[topic][id] = &subscriber{ch: ch}

	var once sync.Once
	unsub := func() {
		once.Do(func() {
			b.mu.Lock()
			defer b.mu.Unlock()
			if topicSubs, ok := b.subs[topic]; ok {
				if sub, exists := topicSubs[id]; exists {
					delete(topicSubs, id)
					close(sub.ch)
					if len(topicSubs) == 0 {
						delete(b.subs, topic)
					}
				}
			}
		})
	}

	return ch, unsub
}

// Publish sends an event to all subscribers of ev.Topic without blocking slow consumers.
func (b *Bus) Publish(ev Event) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}

	b.mu.RLock()
	defer b.mu.RUnlock()

	if b.closed {
		return
	}

	topicSubs, ok := b.subs[ev.Topic]
	if !ok {
		return
	}

	for _, sub := range topicSubs {
		select {
		case sub.ch <- ev:
		default:
			// Drop when subscriber buffer is full so HTTP handlers never block.
		}
	}
}

// SubscriberCount returns the active number of subscribers for a topic.
func (b *Bus) SubscriberCount(topic string) int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subs[topic])
}

// Close closes all subscriber channels and marks the bus closed. Safe to call multiple times.
func (b *Bus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()

	if b.closed {
		return
	}
	b.closed = true

	for topic, topicSubs := range b.subs {
		for id, sub := range topicSubs {
			close(sub.ch)
			delete(topicSubs, id)
		}
		delete(b.subs, topic)
	}
}
