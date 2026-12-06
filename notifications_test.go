package main

import (
	"strings"
	"testing"
	"time"
)

func TestNotificationClassification(t *testing.T) {
	base := Notification{ID: "1", Title: "[FIRING] TargetDown", Priority: 5}
	if base.IsResolved() {
		t.Fatal("firing notification classified resolved")
	}
	if !base.IsCritical() {
		t.Fatal("priority 5 firing notification not critical")
	}
	resolved := Notification{ID: "2", Title: "[RESOLVED] TargetDown", Priority: 2}
	if !resolved.IsResolved() {
		t.Fatal("resolved notification not classified resolved")
	}
	if resolved.IsCritical() {
		t.Fatal("resolved notification classified critical")
	}
	if got := (Notification{Category: "mallard"}).CategoryLabel(); got != "MALLARD" {
		t.Fatalf("category label = %q", got)
	}
	if got := (Notification{Timestamp: time.Date(2026, 12, 5, 1, 2, 3, 0, time.UTC)}).TimeLabel(); got != "01:02" {
		t.Fatalf("time label = %q", got)
	}
}

func TestNotificationStoreDedupesAndLimits(t *testing.T) {
	store := NewNotificationStore(2)
	now := time.Date(2026, 12, 5, 1, 0, 0, 0, time.UTC)
	first, ok := store.Add(Notification{ID: "a", Title: "one", Timestamp: now})
	if !ok || first.ID != "a" {
		t.Fatalf("first add = %+v, %v", first, ok)
	}
	if _, ok := store.Add(Notification{ID: "a", Title: "one again", Timestamp: now}); ok {
		t.Fatal("duplicate notification accepted")
	}
	store.Add(Notification{ID: "b", Title: "two", Timestamp: now.Add(time.Second)})
	store.Add(Notification{ID: "c", Title: "three", Timestamp: now.Add(2 * time.Second)})
	items := store.List(10)
	if len(items) != 2 {
		t.Fatalf("history len = %d, want 2", len(items))
	}
	if items[0].ID != "c" || items[1].ID != "b" {
		t.Fatalf("history order = %+v", items)
	}
}

func TestNotificationStoreUpdatesAudio(t *testing.T) {
	store := NewNotificationStore(10)
	store.Add(Notification{ID: "a", Title: "one"})
	store.Add(Notification{ID: "b", Title: "two"})
	updated := store.UpdateAudio([]string{"a", "b"}, "/audio/burst.wav")
	if len(updated) != 2 {
		t.Fatalf("updated = %d, want 2", len(updated))
	}
	for _, n := range store.List(10) {
		if n.AudioURL != "/audio/burst.wav" {
			t.Fatalf("%s audio = %q", n.ID, n.AudioURL)
		}
	}
}

func TestNormalizeNotificationDefaults(t *testing.T) {
	now := time.Date(2026, 12, 5, 1, 2, 3, 0, time.UTC)
	n := NormalizeNotification(Notification{Title: "hi"}, now)
	if n.ID == "" || n.Category != string(CategoryCustom) || n.Priority != 3 {
		t.Fatalf("normalized = %+v", n)
	}
	if !n.Timestamp.Equal(now) {
		t.Fatalf("timestamp = %v", n.Timestamp)
	}
}

func TestNormalizeNotificationEnforcesCategories(t *testing.T) {
	now := time.Now()
	for _, c := range []NotificationCategory{CategorySystem, CategoryMonitoring, CategoryMallard, CategoryCustom} {
		n := NormalizeNotification(Notification{Title: "x", Category: strings.ToUpper(string(c))}, now)
		if n.Category != string(c) {
			t.Fatalf("category %q normalized to %q, want %q", c, n.Category, c)
		}
	}
	n := NormalizeNotification(Notification{Title: "x", Category: "security"}, now)
	if n.Category != string(CategoryCustom) {
		t.Fatalf("unknown category = %q, want custom", n.Category)
	}
}

func TestEventHubBroadcast(t *testing.T) {
	hub := NewEventHub()
	ch, cancel := hub.Subscribe()
	defer cancel()
	hub.Broadcast(Event{Type: "notification", Data: "hello"})
	select {
	case ev := <-ch:
		if ev.Type != "notification" || ev.Data != "hello" {
			t.Fatalf("event = %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("no event broadcast")
	}
}
