package main

import (
	"strings"
	"testing"
	"time"
)

func TestParseNtfyLine(t *testing.T) {
	line := `{"id":"ng8KkqsJd0DC","time":1796372852,"expires":1796416052,"event":"message","topic":"mallard-alerts","title":"[FIRING] TestAlert","message":"!! test: Test from curl","priority":4,"tags":["warning"]}`
	msg, err := parseNtfyLine([]byte(line))
	if err != nil {
		t.Fatal(err)
	}
	if msg.ID != "ng8KkqsJd0DC" || msg.Event != "message" || msg.Priority != 4 {
		t.Fatalf("message = %+v", msg)
	}
	n := notificationFromNtfy(msg, time.Unix(0, 0))
	if n.ID != msg.ID {
		t.Fatalf("id = %q", n.ID)
	}
	if !n.IsCritical() || n.IsResolved() {
		t.Fatalf("classification = %+v", n)
	}
	if n.Category != string(CategoryMallard) {
		t.Fatalf("category = %q", n.Category)
	}
	if !n.Timestamp.Equal(time.Unix(1796372852, 0)) {
		t.Fatalf("timestamp = %v", n.Timestamp)
	}
}

func TestParseNtfyKeepalive(t *testing.T) {
	msg, err := parseNtfyLine([]byte(`{"event":"keepalive","topic":"mallard-alerts"}`))
	if err != nil {
		t.Fatal(err)
	}
	if msg.Event != "keepalive" {
		t.Fatalf("event = %q", msg.Event)
	}
}

func TestNtfyJSONURL(t *testing.T) {
	cases := []struct {
		base  string
		since string
		poll  bool
		want  string
	}{
		{"http://192.168.1.121:8091/mallard-alerts", "24h", true, "http://192.168.1.121:8091/mallard-alerts/json?poll=1&since=24h"},
		{"http://192.168.1.121:8091/mallard-alerts/", "24h", false, "http://192.168.1.121:8091/mallard-alerts/json?since=24h"},
		{"http://192.168.1.121:8091/mallard-alerts/json", "1796400000", false, "http://192.168.1.121:8091/mallard-alerts/json?since=1796400000"},
	}
	for _, c := range cases {
		got, err := ntfyJSONURL(c.base, c.since, c.poll)
		if err != nil {
			t.Fatal(err)
		}
		if got != c.want {
			t.Errorf("ntfyJSONURL(%q) = %q, want %q", c.base, got, c.want)
		}
	}
}

func TestNotificationCategory(t *testing.T) {
	cases := []struct {
		topic string
		title string
		want  NotificationCategory
	}{
		{"mallard-alerts", "[FIRING] TestAlert", CategoryMallard},
		{"system-events", "Reboot", CategorySystem},
		{"alertmanager", "[FIRING] TargetDown", CategoryMonitoring},
		{"random", "hello", CategoryCustom},
	}
	for _, c := range cases {
		got := categoryForNtfy(NtfyMessage{Topic: c.topic, Title: c.title})
		if got != c.want {
			t.Errorf("categoryForNtfy(%q, %q) = %q, want %q", c.topic, c.title, got, c.want)
		}
	}
}

func TestResolvedNtfyNotification(t *testing.T) {
	n := notificationFromNtfy(NtfyMessage{
		ID: "x", Event: "message", Topic: "mallard-alerts",
		Title: "[RESOLVED] TestAlert", Message: "OK", Priority: 2,
	}, time.Unix(0, 0))
	if !n.IsResolved() || n.IsCritical() {
		t.Fatalf("classification = %+v", n)
	}
	if strings.Contains(strings.ToLower(n.Title), "opening bracket") {
		t.Fatal("bracket text leaked into title")
	}
}
