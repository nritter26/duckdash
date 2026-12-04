package main

import (
	"context"
	"errors"
	"io"
	"log"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSanitizeSpeech(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"[FIRING] ContainerRestartLoop", "FIRING Container Restart Loop"},
		{"[warning]", "warning"},
		{"!! test: Test from curl", "test Test from curl"},
		{"Disk 83.69% full", "Disk 83.69 percent full"},
		{"restarted 15 times in 15m", "restarted 15 times in 15 minutes"},
		{"ContainerRestartLoop x2", "Container Restart Loop times 2"},
		{"<b>bold</b>", "bold"},
		{"🚨 urgent", "urgent"},
		{"see https://example.com/path now", "see now"},
		{"A   B", "A B"},
		{"", ""},
	}
	for _, c := range cases {
		if got := sanitizeSpeech(c.in); got != c.want {
			t.Errorf("sanitizeSpeech(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSummarizeBurst(t *testing.T) {
	cases := map[int]string{
		1:  "One alert firing.",
		2:  "Two alerts firing.",
		5:  "Five alerts firing.",
		12: "Twelve alerts firing.",
		25: "25 alerts firing.",
	}
	for n, want := range cases {
		if got := summarizeBurst(n); got != want {
			t.Errorf("summarizeBurst(%d) = %q, want %q", n, got, want)
		}
	}
}

type fakeEngine struct {
	mu    sync.Mutex
	texts []string
	wav   []byte
	err   error
}

func (f *fakeEngine) Generate(ctx context.Context, text string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.texts = append(f.texts, text)
	if f.err != nil {
		return nil, f.err
	}
	if f.wav != nil {
		return f.wav, nil
	}
	return []byte("RIFFfakewav"), nil
}

func (f *fakeEngine) Text() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.texts) == 0 {
		return ""
	}
	return f.texts[0]
}

func newTestWorker(t *testing.T, engine SpeechEngine) (*NotificationStore, *EventHub, *SpeechWorker, <-chan Event, func()) {
	t.Helper()
	store := NewNotificationStore(20)
	hub := NewEventHub()
	ch, cancel := hub.Subscribe()
	audio, err := NewAudioStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	worker := NewSpeechWorker(store, hub, engine, audio, 20*time.Millisecond, log.New(io.Discard, "", 0))
	ctx, stop := context.WithCancel(context.Background())
	worker.Start(ctx)
	return store, hub, worker, ch, func() {
		stop()
		cancel()
	}
}

func TestSpeechWorkerCollapsesBurst(t *testing.T) {
	engine := &fakeEngine{}
	store, _, worker, events, stop := newTestWorker(t, engine)
	defer stop()

	now := time.Now()
	for i := 0; i < 5; i++ {
		n, ok := store.Add(NormalizeNotification(Notification{
			ID:        "burst-" + string(rune('a'+i)),
			Title:     "[FIRING] TargetDown",
			Message:   "!! mallard-android-01 is down",
			Priority:  5,
			Timestamp: now,
		}, now))
		if !ok {
			t.Fatal("notification not stored")
		}
		worker.Enqueue(n)
	}

	var audioURL string
	deadline := time.After(3 * time.Second)
	for audioURL == "" {
		select {
		case ev := <-events:
			if ev.Type == "audio" {
				audioURL = ev.Data.(AudioEvent).AudioURL
			}
		case <-deadline:
			t.Fatal("timed out waiting for speech audio")
		}
	}
	if got := engine.Text(); got != "Five alerts firing." {
		t.Fatalf("spoken text = %q", got)
	}
	for _, n := range store.List(20) {
		if n.AudioURL != audioURL {
			t.Fatalf("%s audio = %q, want %q", n.ID, n.AudioURL, audioURL)
		}
	}
}

func TestSpeechWorkerFailureLeavesNotification(t *testing.T) {
	engine := &fakeEngine{err: errors.New("piper missing")}
	store, _, worker, events, stop := newTestWorker(t, engine)
	defer stop()

	n, _ := store.Add(NormalizeNotification(Notification{ID: "fail", Title: "[FIRING] TargetDown", Priority: 5}, time.Now()))
	worker.Enqueue(n)
	time.Sleep(150 * time.Millisecond)
	items := store.List(1)
	if len(items) != 1 || items[0].AudioURL != "" {
		t.Fatalf("notification changed after TTS failure: %+v", items)
	}
	select {
	case ev := <-events:
		if ev.Type == "audio" {
			t.Fatal("audio event sent despite TTS failure")
		}
	default:
	}
}

func TestNotifierResolvedUsesChime(t *testing.T) {
	store := NewNotificationStore(10)
	hub := NewEventHub()
	notifier := NewNotifier(store, hub, nil, "/audio/chime.wav", log.New(io.Discard, "", 0))
	n, ok := notifier.Ingest(Notification{ID: "r1", Title: "[RESOLVED] TargetDown", Priority: 2}, false)
	if !ok {
		t.Fatal("resolved notification not ingested")
	}
	if n.AudioURL != "/audio/chime.wav" {
		t.Fatalf("audio url = %q", n.AudioURL)
	}
	if !n.IsResolved() {
		t.Fatal("notification not resolved")
	}
}

func TestNotifierHistoryStaysSilent(t *testing.T) {
	store := NewNotificationStore(10)
	hub := NewEventHub()
	notifier := NewNotifier(store, hub, nil, "/audio/chime.wav", log.New(io.Discard, "", 0))
	n, ok := notifier.Ingest(Notification{ID: "h1", Title: "[FIRING] Old", Priority: 5}, true)
	if !ok {
		t.Fatal("history notification not ingested")
	}
	if n.AudioURL != "" {
		t.Fatalf("history audio url = %q", n.AudioURL)
	}
}

func TestSpeechLimit(t *testing.T) {
	long := strings.Repeat("word ", 500)
	got := sanitizeSpeech(long)
	if len([]rune(got)) > 600 {
		t.Fatalf("sanitized speech length = %d", len([]rune(got)))
	}
}
