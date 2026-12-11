package core

import (
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// ErrReplayGap is returned by Subscribe when the requested id predates the
// retained replay buffer, so the caller must resync (snapshot) instead.
var ErrReplayGap = errors.New("event replay gap: requested id is older than the retained buffer")

// Event is one bus message. IDs are monotonic and start at 1.
type Event struct {
	ID      int64           `json:"id"`
	Session string          `json:"session,omitempty"`
	Type    string          `json:"type"`
	Data    json.RawMessage `json:"data,omitempty"`
	Time    int64           `json:"time"`
}

// EventBus fans out events to subscribers and retains the most recent events so
// a reconnecting subscriber can replay from the last id it saw.
type EventBus struct {
	mu      sync.Mutex
	next    int64
	nextSub int64
	buf     []Event
	cap     int
	subs    map[int64]*Subscription
}

// NewEventBus creates a bus retaining up to capacity recent events (min 1).
func NewEventBus(capacity int) *EventBus {
	if capacity < 1 {
		capacity = 1
	}
	return &EventBus{cap: capacity, subs: map[int64]*Subscription{}}
}

// Publish assigns the next id, appends to the replay buffer and delivers to all
// subscribers (dropping for a subscriber whose buffer is full).
func (b *EventBus) Publish(typ string, data json.RawMessage) Event {
	return b.PublishSession("", typ, data)
}

// PublishSession is Publish with a session tag, so subscribers can filter.
func (b *EventBus) PublishSession(session, typ string, data json.RawMessage) Event {
	b.mu.Lock()
	b.next++
	e := Event{ID: b.next, Session: session, Type: typ, Data: data, Time: time.Now().UnixMilli()}
	bufAppend(b, e)
	subs := b.snapshotSubs()
	b.mu.Unlock()
	for _, s := range subs {
		s.push(e)
	}
	return e
}

func (b *EventBus) snapshotSubs() []*Subscription {
	subs := make([]*Subscription, 0, len(b.subs))
	for _, s := range b.subs {
		subs = append(subs, s)
	}
	return subs
}

func bufAppend(b *EventBus, e Event) {
	b.buf = append(b.buf, e)
	if len(b.buf) > b.cap {
		b.buf = append([]Event(nil), b.buf[len(b.buf)-b.cap:]...)
	}
}

// PublishAt publishes an event with an explicit id (e.g. the persisted event
// id) so the in-memory bus and the durable log share ids. next advances to at
// least id.
func (b *EventBus) PublishAt(id int64, typ string, data json.RawMessage) Event {
	return b.PublishAtS(id, "", typ, data)
}

// PublishAtS is PublishAt with a session tag.
func (b *EventBus) PublishAtS(id int64, session, typ string, data json.RawMessage) Event {
	b.mu.Lock()
	if id > b.next {
		b.next = id
	}
	e := Event{ID: id, Session: session, Type: typ, Data: data, Time: time.Now().UnixMilli()}
	bufAppend(b, e)
	subs := b.snapshotSubs()
	b.mu.Unlock()
	for _, s := range subs {
		s.push(e)
	}
	return e
}

// LastID returns the id of the most recently published event (0 before any).
func (b *EventBus) LastID() int64 {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.next
}

// Subscribe replays retained events with ID > since, then streams new ones. It
// returns ErrReplayGap when since is older than the retained window.
func (b *EventBus) Subscribe(since int64) (*Subscription, error) {
	return b.SubscribeFiltered("", since)
}

// SubscribeFiltered replays retained events with ID > since whose session
// matches filter (empty filter = all), then streams matching new ones.
func (b *EventBus) SubscribeFiltered(session string, since int64) (*Subscription, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.buf) > 0 {
		if oldest := b.buf[0].ID; since < oldest-1 && since < b.next {
			return nil, ErrReplayGap
		}
	}
	b.nextSub++
	s := &Subscription{ch: make(chan Event, b.cap+1), bus: b, id: b.nextSub, filter: session}
	for _, e := range b.buf {
		if e.ID > since && s.matches(e) {
			s.ch <- e
		}
	}
	b.subs[s.id] = s
	return s, nil
}

// Subscription is one subscriber's stream.
type Subscription struct {
	ch      chan Event
	bus     *EventBus
	id      int64
	filter  string
	dropped int64
	mu      sync.Mutex
	closed  bool
}

// matches reports whether an event passes this subscription's session filter.
func (s *Subscription) matches(e Event) bool {
	return s.filter == "" || e.Session == s.filter
}

// Events returns the receive-only event stream.
func (s *Subscription) Events() <-chan Event { return s.ch }

// Dropped returns how many events were dropped for this subscriber because its
// buffer was full (the subscriber is too slow).
func (s *Subscription) Dropped() int64 { return atomic.LoadInt64(&s.dropped) }

func (s *Subscription) push(e Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || !s.matches(e) {
		return
	}
	select {
	case s.ch <- e:
	default:
		atomic.AddInt64(&s.dropped, 1)
	}
}

// Close unsubscribes and closes the stream. It is safe to call twice.
func (s *Subscription) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	close(s.ch)
	s.mu.Unlock()

	s.bus.mu.Lock()
	delete(s.bus.subs, s.id)
	s.bus.mu.Unlock()
}
