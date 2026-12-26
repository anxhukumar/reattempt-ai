package realtime

import (
	"encoding/json"
	"sync"
)

// Topic identifies a pub/sub channel on the in-process broker.
type Topic string

const (
	TopicGlobal Topic = "global"
)

// ConvTopic returns the pub/sub topic for a specific conversation stream.
func ConvTopic(convID string) Topic {
	return Topic("conv:" + convID)
}

// EventType identifies the kind of SSE event pushed to connected clients.
type EventType string

const (
	EventMessageCreated  EventType = "message.created"
	EventTimelineCreated EventType = "timeline.created"
	EventShipmentUpdated EventType = "shipment.updated"
	EventTakeoverChanged EventType = "takeover.changed"
)

type Event struct {
	Type    EventType `json:"type"`
	Payload any       `json:"payload"`
}

type Broker struct {
	mu   sync.RWMutex
	subs map[Topic]map[chan []byte]struct{}
}

func NewBroker() *Broker {
	return &Broker{
		subs: make(map[Topic]map[chan []byte]struct{}),
	}
}

func (b *Broker) Subscribe(topic Topic) (<-chan []byte, func()) {
	ch := make(chan []byte, 32)
	b.mu.Lock()
	if b.subs[topic] == nil {
		b.subs[topic] = make(map[chan []byte]struct{})
	}
	b.subs[topic][ch] = struct{}{}
	b.mu.Unlock()

	cancel := func() {
		b.mu.Lock()
		closed := false
		if m, ok := b.subs[topic]; ok {
			if _, exists := m[ch]; exists {
				delete(m, ch)
				closed = true
			}
			if len(m) == 0 {
				delete(b.subs, topic)
			}
		}
		b.mu.Unlock()
		if closed {
			close(ch)
		}
	}
	return ch, cancel
}

func (b *Broker) Publish(topic Topic, evt Event) {
	if b == nil {
		return
	}
	data, err := json.Marshal(evt)
	if err != nil {
		return
	}

	b.mu.RLock()
	defer b.mu.RUnlock()
	for ch := range b.subs[topic] {
		select {
		case ch <- data:
		default:
			// Drop slow listener frame instead of blocking agent/HTTP handlers.
		}
	}
}
