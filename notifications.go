package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"
)

type NotificationCategory string

const (
	CategorySystem     NotificationCategory = "system"
	CategoryMonitoring NotificationCategory = "monitoring"
	CategoryMallard    NotificationCategory = "mallard"
	CategoryCustom     NotificationCategory = "custom"
)

type Notification struct {
	ID        string    `json:"id"`
	Title     string    `json:"title"`
	Message   string    `json:"message"`
	Category  string    `json:"category"`
	Priority  int       `json:"priority"`
	Timestamp time.Time `json:"timestamp"`
	AudioURL  string    `json:"audio_url,omitempty"`
}

func (n Notification) IsResolved() bool {
	return strings.Contains(strings.ToUpper(n.Title), "RESOLVED")
}

func (n Notification) IsCritical() bool {
	return !n.IsResolved() && n.Priority >= 4
}

func (n Notification) CategoryLabel() string {
	if n.Category == "" {
		return "CUSTOM"
	}
	return strings.ToUpper(n.Category)
}

func (n Notification) TimeLabel() string {
	if n.Timestamp.IsZero() {
		return "--:--"
	}
	return n.Timestamp.Format("15:04")
}

func (n Notification) AlertClass() string {
	class := "alert"
	if n.IsResolved() {
		class += " resolved"
	} else if n.IsCritical() {
		class += " critical"
	}
	if n.Priority >= 5 {
		class += " prio-5"
	} else if n.Priority == 4 {
		class += " prio-4"
	}
	return class
}

func NormalizeNotification(n Notification, now time.Time) Notification {
	if n.ID == "" {
		n.ID = newNotificationID()
	}
	n.Title = strings.TrimSpace(n.Title)
	if n.Title == "" {
		n.Title = "Notification"
	}
	n.Message = strings.TrimSpace(n.Message)
	n.Category = strings.ToLower(strings.TrimSpace(n.Category))
	switch NotificationCategory(n.Category) {
	case CategorySystem, CategoryMonitoring, CategoryMallard, CategoryCustom:
	default:
		n.Category = string(CategoryCustom)
	}
	if n.Priority == 0 {
		n.Priority = 3
	}
	if n.Priority < 1 {
		n.Priority = 1
	}
	if n.Priority > 5 {
		n.Priority = 5
	}
	if n.Timestamp.IsZero() {
		n.Timestamp = now
	}
	return n
}

func newNotificationID() string {
	var buf [8]byte
	if _, err := rand.Read(buf[:]); err == nil {
		return hex.EncodeToString(buf[:])
	}
	return fmt.Sprintf("n-%d", time.Now().UnixNano())
}

type NotificationStore struct {
	mu    sync.RWMutex
	limit int
	items []Notification
	seen  map[string]struct{}
}

func NewNotificationStore(limit int) *NotificationStore {
	if limit <= 0 {
		limit = 100
	}
	return &NotificationStore{limit: limit, seen: make(map[string]struct{})}
}

func (s *NotificationStore) Add(n Notification) (Notification, bool) {
	n = NormalizeNotification(n, time.Now())
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.seen[n.ID]; ok {
		return Notification{}, false
	}
	s.seen[n.ID] = struct{}{}
	s.items = append([]Notification{n}, s.items...)
	if len(s.items) > s.limit {
		for _, old := range s.items[s.limit:] {
			delete(s.seen, old.ID)
		}
		s.items = s.items[:s.limit]
	}
	return n, true
}

func (s *NotificationStore) List(limit int) []Notification {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if limit <= 0 || limit > len(s.items) {
		limit = len(s.items)
	}
	out := make([]Notification, limit)
	copy(out, s.items[:limit])
	return out
}

func (s *NotificationStore) UpdateAudio(ids []string, audioURL string) []Notification {
	want := make(map[string]struct{}, len(ids))
	for _, id := range ids {
		want[id] = struct{}{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	updated := make([]Notification, 0, len(ids))
	for i := range s.items {
		if _, ok := want[s.items[i].ID]; !ok {
			continue
		}
		s.items[i].AudioURL = audioURL
		updated = append(updated, s.items[i])
	}
	return updated
}

type Event struct {
	Type string
	Data interface{}
}

type EventHub struct {
	mu   sync.Mutex
	subs map[chan Event]struct{}
}

func NewEventHub() *EventHub {
	return &EventHub{subs: make(map[chan Event]struct{})}
}

func (h *EventHub) Subscribe() (<-chan Event, func()) {
	ch := make(chan Event, 64)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	var once sync.Once
	cancel := func() {
		once.Do(func() {
			h.mu.Lock()
			delete(h.subs, ch)
			close(ch)
			h.mu.Unlock()
		})
	}
	return ch, cancel
}

func (h *EventHub) Broadcast(ev Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

type Notifier struct {
	Store    *NotificationStore
	Hub      *EventHub
	Speech   *SpeechWorker
	ChimeURL string
	Logger   *log.Logger
}

func NewNotifier(store *NotificationStore, hub *EventHub, speech *SpeechWorker, chimeURL string, logger *log.Logger) *Notifier {
	if logger == nil {
		logger = log.Default()
	}
	return &Notifier{Store: store, Hub: hub, Speech: speech, ChimeURL: chimeURL, Logger: logger}
}

func (n *Notifier) Ingest(notification Notification, historical bool) (Notification, bool) {
	notification = NormalizeNotification(notification, time.Now())
	if !historical && notification.IsResolved() && n.ChimeURL != "" {
		notification.AudioURL = n.ChimeURL
	}
	stored, ok := n.Store.Add(notification)
	if !ok {
		return Notification{}, false
	}
	n.Hub.Broadcast(Event{Type: "notification", Data: stored})
	if !historical && stored.IsCritical() && n.Speech != nil {
		n.Speech.Enqueue(stored)
	}
	return stored, true
}
