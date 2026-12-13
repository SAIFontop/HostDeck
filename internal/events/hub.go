// Package events is an in-process pub/sub hub feeding the WebSockets.
package events

import "sync"

// Event kinds.
const (
	KindConsole = "console"
	KindStatus  = "status"
	KindStats   = "stats"
	KindInstall = "install"
	KindSystem  = "system"
)

// Event is one message. ServerID is empty for global events (system).
type Event struct {
	Kind     string
	ServerID string
	Data     map[string]any // already in wire shape, minus "type"/"id"
}

// Sub is a subscription. Read from C; call Close when done.
type Sub struct {
	C      chan Event
	filter func(Event) bool
	hub    *Hub
}

func (s *Sub) Close() { s.hub.remove(s) }

// Hub fans events out to subscribers. Slow subscribers drop events rather than block.
type Hub struct {
	mu   sync.RWMutex
	subs map[*Sub]struct{}
}

func NewHub() *Hub { return &Hub{subs: map[*Sub]struct{}{}} }

// Subscribe returns a subscription receiving events for which filter returns true (nil = all).
func (h *Hub) Subscribe(filter func(Event) bool) *Sub {
	s := &Sub{C: make(chan Event, 512), filter: filter, hub: h}
	h.mu.Lock()
	h.subs[s] = struct{}{}
	h.mu.Unlock()
	return s
}

func (h *Hub) remove(s *Sub) {
	h.mu.Lock()
	if _, ok := h.subs[s]; ok {
		delete(h.subs, s)
		close(s.C)
	}
	h.mu.Unlock()
}

// Publish delivers e to all matching subscribers without blocking.
func (h *Hub) Publish(e Event) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for s := range h.subs {
		if s.filter != nil && !s.filter(e) {
			continue
		}
		select {
		case s.C <- e:
		default:
		}
	}
}

// Subscribers returns the current subscriber count.
func (h *Hub) Subscribers() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.subs)
}
