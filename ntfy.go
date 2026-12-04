package main

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

type NtfyMessage struct {
	ID       string   `json:"id"`
	Time     int64    `json:"time"`
	Event    string   `json:"event"`
	Topic    string   `json:"topic"`
	Title    string   `json:"title"`
	Message  string   `json:"message"`
	Priority int      `json:"priority"`
	Tags     []string `json:"tags"`
}

func parseNtfyLine(line []byte) (NtfyMessage, error) {
	var msg NtfyMessage
	if err := json.Unmarshal(line, &msg); err != nil {
		return NtfyMessage{}, fmt.Errorf("ntfy: %w", err)
	}
	return msg, nil
}

func notificationFromNtfy(msg NtfyMessage, now time.Time) Notification {
	ts := now
	if msg.Time > 0 {
		ts = time.Unix(msg.Time, 0)
	}
	id := strings.TrimSpace(msg.ID)
	if id == "" {
		sum := sha1.Sum([]byte(msg.Topic + "\x00" + msg.Title + "\x00" + msg.Message + "\x00" + strconv.FormatInt(msg.Time, 10)))
		id = "ntfy-" + hex.EncodeToString(sum[:8])
	}
	return NormalizeNotification(Notification{
		ID:        id,
		Title:     msg.Title,
		Message:   msg.Message,
		Category:  string(categoryForNtfy(msg)),
		Priority:  msg.Priority,
		Timestamp: ts,
	}, now)
}

func categoryForNtfy(msg NtfyMessage) NotificationCategory {
	topic := strings.ToLower(msg.Topic)
	title := strings.ToLower(msg.Title)
	if strings.Contains(topic, "mallard") {
		return CategoryMallard
	}
	if strings.Contains(topic, "system") {
		return CategorySystem
	}
	if strings.Contains(topic, "alert") || strings.Contains(topic, "monitor") ||
		strings.Contains(topic, "prometheus") || strings.Contains(title, "firing") ||
		strings.Contains(title, "resolved") {
		return CategoryMonitoring
	}
	for _, tag := range msg.Tags {
		tag = strings.ToLower(tag)
		if tag == "warning" || tag == "rotating_light" || tag == "white_check_mark" {
			return CategoryMonitoring
		}
	}
	return CategoryCustom
}

func ntfyJSONURL(base, since string, poll bool) (string, error) {
	u, err := url.Parse(strings.TrimSpace(base))
	if err != nil {
		return "", err
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("ntfy: unsupported scheme %q", u.Scheme)
	}
	u.Path = strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(u.Path, "/json") {
		u.Path += "/json"
	}
	q := u.Query()
	if poll {
		q.Set("poll", "1")
	} else {
		q.Del("poll")
	}
	if since != "" {
		q.Set("since", since)
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

type NtfySubscriber struct {
	BaseURL      string
	SinceHistory string
	Client       *http.Client
	OnMessage    func(NtfyMessage, bool)
	Logger       *log.Logger
}

func (s *NtfySubscriber) Run(ctx context.Context) {
	if s.Logger == nil {
		s.Logger = log.Default()
	}
	if s.SinceHistory == "" {
		s.SinceHistory = "24h"
	}
	client := s.Client
	if client == nil {
		client = &http.Client{Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			ResponseHeaderTimeout: 20 * time.Second,
		}}
	}
	historyStart := time.Now().Unix()
	s.loadHistory(ctx, client)
	lastTime := int64(0)
	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		since := strconv.FormatInt(historyStart, 10)
		if lastTime > 0 {
			since = strconv.FormatInt(lastTime, 10)
		}
		started := time.Now()
		err := s.stream(ctx, client, since, func(msg NtfyMessage) {
			if msg.Time > lastTime {
				lastTime = msg.Time
			}
		})
		if ctx.Err() != nil {
			return
		}
		if time.Since(started) > 10*time.Second {
			backoff = time.Second
		}
		s.Logger.Printf("ntfy %s: %v (retrying in %s)", s.BaseURL, err, backoff)
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		backoff *= 2
		if backoff > time.Minute {
			backoff = time.Minute
		}
	}
}

func (s *NtfySubscriber) loadHistory(ctx context.Context, client *http.Client) {
	u, err := ntfyJSONURL(s.BaseURL, s.SinceHistory, true)
	if err != nil {
		s.Logger.Printf("ntfy history: %v", err)
		return
	}
	hctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(hctx, http.MethodGet, u, nil)
	if err != nil {
		return
	}
	req.Header.Set("Accept", "application/x-ndjson")
	resp, err := client.Do(req)
	if err != nil {
		s.Logger.Printf("ntfy history: %v", err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		s.Logger.Printf("ntfy history: HTTP %d", resp.StatusCode)
		return
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	count := 0
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		msg, err := parseNtfyLine(line)
		if err != nil {
			s.Logger.Printf("ntfy history: %v", err)
			continue
		}
		if msg.Event != "message" {
			continue
		}
		if s.OnMessage != nil {
			s.OnMessage(msg, true)
		}
		count++
		if count >= 100 {
			break
		}
	}
	if err := scanner.Err(); err != nil {
		s.Logger.Printf("ntfy history: %v", err)
	}
}

func (s *NtfySubscriber) stream(ctx context.Context, client *http.Client, since string, seen func(NtfyMessage)) error {
	u, err := ntfyJSONURL(s.BaseURL, since, false)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/x-ndjson")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		line := scanner.Bytes()
		if len(line) == 0 {
			continue
		}
		msg, err := parseNtfyLine(line)
		if err != nil {
			s.Logger.Printf("ntfy stream: %v", err)
			continue
		}
		if msg.Event != "message" {
			continue
		}
		seen(msg)
		if s.OnMessage != nil {
			s.OnMessage(msg, false)
		}
	}
	return scanner.Err()
}
