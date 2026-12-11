package core

import (
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestEventBusPublishAndReplay(t *testing.T) {
	b := NewEventBus(4)
	if b.LastID() != 0 {
		t.Fatalf("empty LastID = %d", b.LastID())
	}
	b.Publish("a", json.RawMessage(`1`))
	b.Publish("b", json.RawMessage(`2`))
	if b.LastID() != 2 {
		t.Fatalf("LastID = %d, want 2", b.LastID())
	}
	sub, err := b.Subscribe(0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	got := <-sub.Events()
	if got.ID != 1 || got.Type != "a" {
		t.Fatalf("replay[0] = %+v", got)
	}
	got = <-sub.Events()
	if got.ID != 2 || got.Type != "b" {
		t.Fatalf("replay[1] = %+v", got)
	}
}

func TestEventBusLiveDelivery(t *testing.T) {
	b := NewEventBus(4)
	sub, err := b.Subscribe(0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	e := b.Publish("live", nil)
	select {
	case got := <-sub.Events():
		if got.ID != e.ID || got.Type != "live" {
			t.Fatalf("live = %+v, want %+v", got, e)
		}
	case <-time.After(time.Second):
		t.Fatal("live event not delivered")
	}
}

func TestEventBusReplayGap(t *testing.T) {
	b := NewEventBus(2)
	for i := 0; i < 5; i++ { // ids 1..5, buffer keeps 4,5
		b.Publish("x", nil)
	}
	if _, err := b.Subscribe(1); !errors.Is(err, ErrReplayGap) {
		t.Fatalf("err = %v, want ErrReplayGap", err)
	}
	// since=4 is still within the window (oldest=4 -> oldest-1=3, 4>=3).
	sub, err := b.Subscribe(4)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	got := <-sub.Events()
	if got.ID != 5 {
		t.Fatalf("replay = %+v, want id 5", got)
	}
}

func TestEventBusSlowSubscriberDrops(t *testing.T) {
	b := NewEventBus(1) // sub buffer = 2
	sub, err := b.Subscribe(0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	for i := 0; i < 10; i++ {
		b.Publish("x", nil)
	}
	if sub.Dropped() == 0 {
		t.Fatal("expected dropped events for a slow subscriber")
	}
}

func TestSubscribeFilteredBySession(t *testing.T) {
	b := NewEventBus(4)
	sub, err := b.SubscribeFiltered("a", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	b.PublishSession("a", "x", nil)
	b.PublishSession("b", "y", nil)
	b.PublishSession("a", "z", nil)

	got := []string{}
	for i := 0; i < 2; i++ {
		select {
		case e := <-sub.Events():
			got = append(got, e.Session+":"+e.Type)
		case <-time.After(time.Second):
			t.Fatalf("only received %v", got)
		}
	}
	if len(got) != 2 || got[0] != "a:x" || got[1] != "a:z" {
		t.Fatalf("filtered = %v", got)
	}
}

func TestEventBusCloseIsIdempotentAndUnsubscribes(t *testing.T) {
	b := NewEventBus(2)
	sub, err := b.Subscribe(0)
	if err != nil {
		t.Fatal(err)
	}
	sub.Close()
	sub.Close() // must not panic on double close
	b.Publish("after", nil)
	if sub.Dropped() != 0 {
		t.Fatalf("closed subscription received events: dropped=%d", sub.Dropped())
	}
}
