Server side TTS notification system which will play TTS sound of the alert from the ntfy on the phone's speaker

make sure the tts is done properly not reading [warning] as opening bracket warning closing bracket 

 Core pipeline
ntfy
  │
  ▼
Go Notification Manager
  │
  ├── Store notification
  ├── Push to dashboard (SSE)
  ├── Generate speech (Piper)
  └── Serve audio (HTTP)
         │
         ▼
      iPhone 5s
      ├── Display notification
      └── Play audio

2. Baseline features
Feature	First version
ntfy subscription	Subscribe to configured topics
Reconnection	Automatic reconnect with backoff
Notifications	Display title, message, priority, timestamp
Custom notifications	Accept notifications from your own services
Dashboard updates	SSE, no page refresh
TTS	Piper generates WAV files
Audio playback	Browser plays generated audio
Notification history	Keep recent notifications
Duplicate handling	Avoid processing the same notification twice
Failure handling	TTS failure must never break notifications

Keep notification types simple
Start with a few fixed categories:
type NotificationCategory string

const (
    CategorySystem     NotificationCategory = "system"
    CategoryMonitoring NotificationCategory = "monitoring"
    CategoryMallard    NotificationCategory = "mallard"
    CategoryCustom     NotificationCategory = "custom"
)

Each notification should have a consistent structure:
type Notification struct {
    ID        string    `json:"id"`
    Title     string    `json:"title"`
    Message   string    `json:"message"`
    Category  string    `json:"category"`
    Priority  int       `json:"priority"`
    Timestamp time.Time `json:"timestamp"`
    AudioURL  string    `json:"audio_url,omitempty"`
}

4. Piper baseline
For now, Piper should do exactly one thing:

Convert notification text into playable audio.
type SpeechEngine interface {
    Generate(ctx context.Context, text string) ([]byte, error)
}

The notification manager calls it after receiving a notification.

Important details:
- Generate audio once per notification, not every time someone requests the audio URL.
- Save generated WAV files temporarily.
- Serve them through a Go HTTP endpoint.
- If Piper fails, the notification still appears normally.
- Add a dashboard button to unlock audio playback on the iPhone. Safari requires a user interaction before it allows audio playback.

connect the ntfy to here http://192.168.1.121:8091/mallard-alerts

overhaul the UI make it Neon cyberpunk using some animation is ok like a Neon sign flickering and also make the auto refresh at 5 sec
use these colors instead [
  "#0B0320",
  "#140B36",
  "#260D45",
  "#2C2B7C",
  "#581388",
  "#7B1FA2",
  "#E61E8C",
  "#FF1E56",
  "#FF4BB4",
  "#1EA8FF"
]

