package main

import (
	"compress/gzip"
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

//go:embed static/*
var staticFS embed.FS

type App struct {
	service        *Service
	renderer       *Renderer
	interval       time.Duration
	notifications  *NotificationStore
	hub            *EventHub
	notifier       *Notifier
	speech         *SpeechWorker
	audio          *AudioStore
	notifyToken    string
	refreshSeconds int
}

func main() {
	loadDotEnv(".env")

	listen := flag.String("listen", envOr("DUCK_LISTEN", ":8080"), "listen address")
	promURL := flag.String("prometheus", envOr("PROMETHEUS_URL", "http://192.168.1.121:9090"), "Prometheus base URL")
	interval := flag.Duration("interval", 5*time.Second, "dashboard refresh interval")
	window := flag.Duration("window", 6*time.Hour, "chart time window")
	step := flag.Duration("step", 5*time.Minute, "chart resolution")
	ntfyTopics := flag.String("ntfy", envOr("NTFY_TOPICS", "http://192.168.1.121:8091/mallard-alerts"), "comma-separated ntfy topic URLs")
	ntfySince := flag.String("ntfy-since", envOr("NTFY_SINCE", "24h"), "ntfy history window")
	piperBin := flag.String("piper", envOr("PIPER_BIN", "tools/piper/piper"), "path to piper binary")
	piperVoice := flag.String("voice", envOr("PIPER_VOICE", "tools/piper/voices/en_US-lessac-medium.onnx"), "path to piper voice model")
	audioDir := flag.String("audio-dir", envOr("AUDIO_DIR", filepath.Join(os.TempDir(), "duckdash-audio")), "directory for generated WAV files")
	speechWindow := flag.Duration("speech-window", 4*time.Second, "burst window before speaking")
	notifyToken := flag.String("notify-token", envOr("NOTIFY_TOKEN", ""), "optional bearer token for POST /api/notify")
	flag.Parse()

	spec, err := LoadSpec()
	if err != nil {
		log.Fatal(err)
	}
	renderer, err := NewRenderer()
	if err != nil {
		log.Fatal(err)
	}
	prom := &PromClient{BaseURL: *promURL, HTTP: &http.Client{Timeout: 15 * time.Second}}
	service := NewService(spec, prom, *interval, *window, *step)

	store := NewNotificationStore(100)
	hub := NewEventHub()

	audio, err := NewAudioStore(*audioDir)
	if err != nil {
		log.Printf("audio disabled: %v", err)
		audio = nil
	}
	chimeURL := ""
	if audio != nil {
		chimePath := audio.Path("chime.wav")
		if _, statErr := os.Stat(chimePath); statErr != nil {
			if genErr := generateChime(chimePath); genErr != nil {
				log.Printf("chime generation failed: %v", genErr)
			}
		}
		if _, statErr := os.Stat(chimePath); statErr == nil {
			chimeURL = "/audio/chime.wav"
		}
	}

	engine := SpeechEngine(DisabledSpeechEngine{Reason: "piper binary or voice missing"})
	piper := &PiperEngine{Binary: *piperBin, Voice: *piperVoice, Logger: log.Default()}
	if piper.Available() {
		engine = piper
	} else {
		log.Printf("piper unavailable at %s (voice %s); notifications will stay silent", *piperBin, *piperVoice)
	}

	appCtx, appCancel := context.WithCancel(context.Background())
	defer appCancel()

	speech := NewSpeechWorker(store, hub, engine, audio, *speechWindow, log.Default())
	speech.Start(appCtx)
	notifier := NewNotifier(store, hub, speech, chimeURL, log.Default())

	app := &App{
		service:        service,
		renderer:       renderer,
		interval:       *interval,
		notifications:  store,
		hub:            hub,
		notifier:       notifier,
		speech:         speech,
		audio:          audio,
		notifyToken:    *notifyToken,
		refreshSeconds: int(interval.Seconds()),
	}

	topics := 0
	for _, raw := range strings.Split(*ntfyTopics, ",") {
		base := strings.TrimSpace(raw)
		if base == "" {
			continue
		}
		topics++
		sub := &NtfySubscriber{
			BaseURL:      base,
			SinceHistory: *ntfySince,
			Logger:       log.Default(),
			OnMessage: func(msg NtfyMessage, historical bool) {
				notifier.Ingest(notificationFromNtfy(msg, time.Now()), historical)
			},
		}
		go sub.Run(appCtx)
	}
	if topics == 0 {
		log.Printf("no ntfy topics configured")
	}

	go func() {
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-appCtx.Done():
				return
			case <-ticker.C:
				if audio != nil {
					audio.Cleanup(2 * time.Hour)
				}
			}
		}
	}()

	mux := http.NewServeMux()
	mux.Handle("/", gzipMiddleware(http.HandlerFunc(app.handleIndex)))
	mux.Handle("/fragment", gzipMiddleware(http.HandlerFunc(app.handleFragment)))
	mux.HandleFunc("/ws", app.handleWS)
	mux.HandleFunc("/events", app.handleEvents)
	mux.HandleFunc("/api/notifications", app.handleNotifications)
	mux.HandleFunc("/api/notify", app.handleNotify)
	mux.HandleFunc("/audio/", app.handleAudio)
	mux.HandleFunc("/healthz", app.handleHealth)
	mux.HandleFunc("/favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/static/favicon-32.png", http.StatusFound)
	})

	static, err := fs.Sub(staticFS, "static")
	if err != nil {
		log.Fatal(err)
	}
	fileServer := http.FileServer(http.FS(static))
	mux.Handle("/static/", http.StripPrefix("/static/", gzipMiddleware(cacheForever(fileServer))))

	srv := &http.Server{
		Addr:              *listen,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	go func() {
		log.Printf("mallard cyberpunk dashboard on %s (prometheus %s, refresh %s, ntfy topics %d)", *listen, *promURL, *interval, topics)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatal(err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	appCancel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("shutdown: %v", err)
	}
}

func (app *App) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := app.service.Dashboard(r.Context(), filtersFromRequest(r), false)
	if err != nil {
		http.Error(w, "dashboard unavailable", http.StatusBadGateway)
		return
	}
	view := *data
	view.Notifications = app.notifications.List(30)
	view.RefreshSeconds = app.refreshSeconds
	page, err := app.renderer.Page(&view)
	if err != nil {
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, page)
}

func (app *App) handleFragment(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("force") == "1"
	data, err := app.service.Dashboard(r.Context(), filtersFromRequest(r), force)
	if err != nil {
		http.Error(w, "dashboard unavailable", http.StatusBadGateway)
		return
	}
	view := *data
	view.RefreshSeconds = app.refreshSeconds
	fragment, err := app.renderer.Fragment(&view)
	if err != nil {
		http.Error(w, "render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = io.WriteString(w, fragment)
}

func (app *App) handleNotifications(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	_ = json.NewEncoder(w).Encode(app.notifications.List(100))
}

func (app *App) handleNotify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if app.notifyToken != "" {
		token := r.Header.Get("X-Notify-Token")
		if token == "" {
			auth := r.Header.Get("Authorization")
			if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
				token = strings.TrimSpace(auth[7:])
			}
		}
		if token == "" {
			token = r.URL.Query().Get("token")
		}
		if token != app.notifyToken {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	}

	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	var n Notification
	if strings.Contains(r.Header.Get("Content-Type"), "application/json") {
		if err := json.NewDecoder(r.Body).Decode(&n); err != nil {
			http.Error(w, "invalid json", http.StatusBadRequest)
			return
		}
	} else {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "invalid body", http.StatusBadRequest)
			return
		}
		n.Message = strings.TrimSpace(string(body))
	}
	q := r.URL.Query()
	if n.Title == "" {
		n.Title = q.Get("title")
	}
	if n.Title == "" {
		n.Title = "Notification"
	}
	if n.Category == "" {
		n.Category = q.Get("category")
	}
	if n.Priority == 0 {
		if p, err := strconv.Atoi(q.Get("priority")); err == nil {
			n.Priority = p
		}
	}
	if n.Message == "" && n.Title == "Notification" {
		http.Error(w, "empty notification", http.StatusBadRequest)
		return
	}

	stored, ok := app.notifier.Ingest(n, false)
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if !ok {
		w.WriteHeader(http.StatusOK)
		_, _ = io.WriteString(w, `{"duplicate":true}`)
		return
	}
	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(stored)
}

func (app *App) handleAudio(w http.ResponseWriter, r *http.Request) {
	if app.audio == nil {
		http.NotFound(w, r)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/audio/")
	if name == "" || strings.Contains(name, "/") || strings.Contains(name, "..") {
		http.NotFound(w, r)
		return
	}
	path := app.audio.Path(name)
	if _, err := os.Stat(path); err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "audio/wav")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, path)
}

func (app *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	samples, err := app.service.Prom.Query(ctx, "up")
	w.Header().Set("Content-Type", "application/json")
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprintf(w, `{"ok":false,"error":%q}`, err.Error())
		return
	}
	fmt.Fprintf(w, `{"ok":true,"series":%d,"notifications":%d}`, len(samples), len(app.notifications.List(100)))
}

type gzipWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	compress    bool
	wroteHeader bool
}

func (g *gzipWriter) WriteHeader(code int) {
	if g.wroteHeader {
		return
	}
	g.wroteHeader = true
	if code == http.StatusOK {
		g.compress = true
		g.Header().Del("Content-Length")
		g.Header().Set("Content-Encoding", "gzip")
		g.Header().Add("Vary", "Accept-Encoding")
	}
	g.ResponseWriter.WriteHeader(code)
}

func (g *gzipWriter) Write(p []byte) (int, error) {
	if !g.wroteHeader {
		g.WriteHeader(http.StatusOK)
	}
	if !g.compress {
		return g.ResponseWriter.Write(p)
	}
	if g.gz == nil {
		g.gz = gzip.NewWriter(g.ResponseWriter)
	}
	return g.gz.Write(p)
}

func (g *gzipWriter) Close() error {
	if g.gz == nil {
		return nil
	}
	return g.gz.Close()
}

func gzipMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead ||
			!strings.Contains(strings.ToLower(r.Header.Get("Accept-Encoding")), "gzip") ||
			strings.HasSuffix(r.URL.Path, ".png") ||
			strings.HasSuffix(r.URL.Path, ".ico") ||
			strings.HasSuffix(r.URL.Path, ".wav") {
			next.ServeHTTP(w, r)
			return
		}
		gw := &gzipWriter{ResponseWriter: w}
		defer gw.Close()
		next.ServeHTTP(gw, r)
	})
}

func cacheForever(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		next.ServeHTTP(w, r)
	})
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
