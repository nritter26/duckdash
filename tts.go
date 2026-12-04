package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/binary"
	"fmt"
	"log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type SpeechEngine interface {
	Generate(ctx context.Context, text string) ([]byte, error)
}

type PiperEngine struct {
	Binary string
	Voice  string
	Logger *log.Logger
}

func (p *PiperEngine) Available() bool {
	if p.Binary == "" || p.Voice == "" {
		return false
	}
	if _, err := os.Stat(p.Binary); err != nil {
		return false
	}
	if _, err := os.Stat(p.Voice); err != nil {
		return false
	}
	return true
}

func (p *PiperEngine) Generate(ctx context.Context, text string) ([]byte, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, fmt.Errorf("piper: empty text")
	}
	out, err := os.CreateTemp("", "duckdash-piper-*.wav")
	if err != nil {
		return nil, err
	}
	name := out.Name()
	_ = out.Close()
	_ = os.Remove(name)
	defer os.Remove(name)

	cmd := exec.CommandContext(ctx, p.Binary, "--model", p.Voice, "--output_file", name)
	cmd.Stdin = strings.NewReader(text)
	dir := filepath.Dir(p.Binary)
	cmd.Env = append(os.Environ(), "LD_LIBRARY_PATH="+dir+string(os.PathListSeparator)+os.Getenv("LD_LIBRARY_PATH"))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if p.Logger != nil {
			p.Logger.Printf("piper: %v: %s", err, strings.TrimSpace(stderr.String()))
		}
		return nil, fmt.Errorf("piper: %w", err)
	}
	data, err := os.ReadFile(name)
	if err != nil {
		return nil, err
	}
	if len(data) < 44 {
		return nil, fmt.Errorf("piper: empty wav")
	}
	return data, nil
}

type DisabledSpeechEngine struct {
	Reason string
}

func (d DisabledSpeechEngine) Generate(ctx context.Context, text string) ([]byte, error) {
	return nil, fmt.Errorf("speech disabled: %s", d.Reason)
}

var (
	markdownLink = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
	urlPattern   = regexp.MustCompile(`https?://\S+`)
	htmlTag      = regexp.MustCompile(`<[^>]*>`)
	durationM    = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*m\b`)
	durationH    = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*h\b`)
	durationS    = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*s\b`)
	durationD    = regexp.MustCompile(`(?i)(\d+(?:\.\d+)?)\s*d\b`)
	timesPattern = regexp.MustCompile(`(?i)\bx(\d+)\b`)
	camelLower   = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	camelUpper   = regexp.MustCompile(`([A-Z]+)([A-Z][a-z])`)
	spacePattern = regexp.MustCompile(`\s+`)
)

func sanitizeSpeech(s string) string {
	s = markdownLink.ReplaceAllString(s, "$1")
	s = urlPattern.ReplaceAllString(s, " ")
	s = htmlTag.ReplaceAllString(s, " ")
	s = strings.ReplaceAll(s, "&", " and ")
	s = strings.ReplaceAll(s, "->", " to ")
	s = regexp.MustCompile(`!{2,}`).ReplaceAllString(s, " ")
	s = strings.ReplaceAll(s, "%", " percent ")
	s = strings.ReplaceAll(s, "°C", " degrees Celsius ")
	s = strings.ReplaceAll(s, "°F", " degrees Fahrenheit ")
	s = durationM.ReplaceAllString(s, "$1 minutes")
	s = durationH.ReplaceAllString(s, "$1 hours")
	s = durationS.ReplaceAllString(s, "$1 seconds")
	s = durationD.ReplaceAllString(s, "$1 days")
	s = timesPattern.ReplaceAllString(s, "times $1")
	s = strings.ReplaceAll(s, "_", " ")
	s = strings.ReplaceAll(s, "-", " ")
	s = camelLower.ReplaceAllString(s, "$1 $2")
	s = camelUpper.ReplaceAllString(s, "$1 $2")

	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteByte(' ')
		case r == '.' || r == ',' || r == '!' || r == '?' || r == '\'' || r == '"':
			b.WriteRune(r)
		default:
			b.WriteByte(' ')
		}
	}
	out := strings.TrimSpace(spacePattern.ReplaceAllString(b.String(), " "))
	runes := []rune(out)
	if len(runes) > 600 {
		cut := string(runes[:600])
		if i := strings.LastIndex(cut, " "); i > 0 {
			cut = cut[:i]
		}
		out = strings.TrimSpace(cut)
	}
	return out
}

func summarizeBurst(n int) string {
	if n <= 0 {
		return ""
	}
	word := numberWord(n)
	word = strings.ToUpper(word[:1]) + word[1:]
	if n == 1 {
		return word + " alert firing."
	}
	return word + " alerts firing."
}

func numberWord(n int) string {
	words := []string{"zero", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten",
		"eleven", "twelve", "thirteen", "fourteen", "fifteen", "sixteen", "seventeen", "eighteen", "nineteen", "twenty"}
	if n >= 0 && n < len(words) {
		return words[n]
	}
	return strconv.Itoa(n)
}

type AudioStore struct {
	Dir string
}

func NewAudioStore(dir string) (*AudioStore, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &AudioStore{Dir: dir}, nil
}

func (a *AudioStore) Save(name string, data []byte) (string, error) {
	name = filepath.Base(strings.TrimSpace(name))
	if name == "" || name == "." || name == ".." {
		return "", fmt.Errorf("audio: invalid name")
	}
	if err := os.WriteFile(filepath.Join(a.Dir, name), data, 0o644); err != nil {
		return "", err
	}
	return "/audio/" + name, nil
}

func (a *AudioStore) Path(name string) string {
	return filepath.Join(a.Dir, filepath.Base(name))
}

func (a *AudioStore) Cleanup(maxAge time.Duration) {
	entries, err := os.ReadDir(a.Dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(a.Dir, entry.Name()))
		}
	}
}

type AudioEvent struct {
	IDs      []string `json:"ids"`
	AudioURL string   `json:"audio_url"`
}

type SpeechWorker struct {
	Store       *NotificationStore
	Hub         *EventHub
	Engine      SpeechEngine
	Audio       *AudioStore
	BurstWindow time.Duration
	Logger      *log.Logger
	jobs        chan Notification
}

func NewSpeechWorker(store *NotificationStore, hub *EventHub, engine SpeechEngine, audio *AudioStore, burstWindow time.Duration, logger *log.Logger) *SpeechWorker {
	if burstWindow <= 0 {
		burstWindow = 4 * time.Second
	}
	if logger == nil {
		logger = log.Default()
	}
	return &SpeechWorker{
		Store:       store,
		Hub:         hub,
		Engine:      engine,
		Audio:       audio,
		BurstWindow: burstWindow,
		Logger:      logger,
		jobs:        make(chan Notification, 256),
	}
}

func (w *SpeechWorker) Start(ctx context.Context) {
	if w.Engine == nil || w.Audio == nil {
		return
	}
	go w.loop(ctx)
}

func (w *SpeechWorker) Enqueue(n Notification) {
	if w.Engine == nil || w.Audio == nil || !n.IsCritical() {
		return
	}
	select {
	case w.jobs <- n:
	default:
		w.Logger.Printf("speech queue full, dropping %s", n.ID)
	}
}

func (w *SpeechWorker) loop(ctx context.Context) {
	var pending []Notification
	var timer *time.Timer
	var timerC <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			if timer != nil {
				timer.Stop()
			}
			return
		case n := <-w.jobs:
			pending = append(pending, n)
			if timer == nil {
				timer = time.NewTimer(w.BurstWindow)
				timerC = timer.C
			} else {
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(w.BurstWindow)
			}
		case <-timerC:
			batch := pending
			pending = nil
			timer = nil
			timerC = nil
			w.speak(ctx, batch)
		}
	}
}

func (w *SpeechWorker) speak(ctx context.Context, batch []Notification) {
	if len(batch) == 0 {
		return
	}
	text := ""
	if len(batch) == 1 {
		text = sanitizeSpeech(batch[0].Title + ". " + batch[0].Message)
	} else {
		text = summarizeBurst(len(batch))
	}
	if text == "" {
		return
	}
	genCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	wav, err := w.Engine.Generate(genCtx, text)
	if err != nil {
		w.Logger.Printf("speech generation failed: %v", err)
		return
	}
	sum := sha1.Sum([]byte(batch[0].ID))
	prefix := "speech"
	if len(batch) > 1 {
		prefix = "burst"
	}
	name := fmt.Sprintf("%s-%x.wav", prefix, sum[:8])
	audioURL, err := w.Audio.Save(name, wav)
	if err != nil {
		w.Logger.Printf("speech save failed: %v", err)
		return
	}
	ids := make([]string, 0, len(batch))
	for _, n := range batch {
		ids = append(ids, n.ID)
	}
	updated := w.Store.UpdateAudio(ids, audioURL)
	if len(updated) == 0 {
		return
	}
	updatedIDs := make([]string, 0, len(updated))
	for _, n := range updated {
		updatedIDs = append(updatedIDs, n.ID)
	}
	w.Hub.Broadcast(Event{Type: "audio", Data: AudioEvent{IDs: updatedIDs, AudioURL: audioURL}})
}

func generateChime(path string) error {
	const sampleRate = 22050
	const duration = 0.42
	n := int(sampleRate * duration)
	samples := make([]int16, n)
	for i := 0; i < n; i++ {
		t := float64(i) / sampleRate
		freq := 880.0
		if t >= duration/2 {
			freq = 1320.0
		}
		env := math.Sin(math.Pi * t / duration)
		if env < 0 {
			env = 0
		}
		samples[i] = int16(math.Sin(2*math.Pi*freq*t) * env * 0.28 * 32767)
	}
	return writeWAV(path, samples, sampleRate)
}

func writeWAV(path string, samples []int16, sampleRate int) error {
	buf := new(bytes.Buffer)
	dataLen := len(samples) * 2
	buf.WriteString("RIFF")
	_ = binary.Write(buf, binary.LittleEndian, uint32(36+dataLen))
	buf.WriteString("WAVEfmt ")
	_ = binary.Write(buf, binary.LittleEndian, uint32(16))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(buf, binary.LittleEndian, uint16(1))
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate))
	_ = binary.Write(buf, binary.LittleEndian, uint32(sampleRate*2))
	_ = binary.Write(buf, binary.LittleEndian, uint16(2))
	_ = binary.Write(buf, binary.LittleEndian, uint16(16))
	buf.WriteString("data")
	_ = binary.Write(buf, binary.LittleEndian, uint32(dataLen))
	for _, s := range samples {
		_ = binary.Write(buf, binary.LittleEndian, s)
	}
	return os.WriteFile(path, buf.Bytes(), 0o644)
}
