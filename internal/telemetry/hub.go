package telemetry

import (
	"sync"
	"time"
)

type Event struct {
	Type    string `json:"type"`
	At      int64  `json:"atUnixMs"`
	Payload any    `json:"payload"`
}

type Hub struct {
	mu   sync.RWMutex
	subs map[string]map[chan Event]struct{}
}

func NewHub() *Hub {
	return &Hub{
		subs: make(map[string]map[chan Event]struct{}),
	}
}

func (h *Hub) Subscribe(userID string) (<-chan Event, func()) {
	ch := make(chan Event, 64)
	h.mu.Lock()
	if h.subs[userID] == nil {
		h.subs[userID] = make(map[chan Event]struct{})
	}
	h.subs[userID][ch] = struct{}{}
	h.mu.Unlock()

	unsubscribe := func() {
		h.mu.Lock()
		if m := h.subs[userID]; m != nil {
			delete(m, ch)
			if len(m) == 0 {
				delete(h.subs, userID)
			}
		}
		h.mu.Unlock()
		close(ch)
	}
	return ch, unsubscribe
}

func (h *Hub) Publish(userID, eventType string, payload any) {
	evt := Event{
		Type:    eventType,
		At:      time.Now().UnixMilli(),
		Payload: payload,
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.subs[userID] {
		select {
		case ch <- evt:
		default:
		}
	}
}
