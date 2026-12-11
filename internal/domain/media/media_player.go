package media

import "time"

type Platform string

const (
	PlatformCast    Platform = "cast"
	PlatformAirPlay Platform = "airplay"
	PlatformDLNA    Platform = "dlna"
	PlatformLocal   Platform = "local"
	PlatformBluetooth Platform = "bluetooth"
)

type PlayerState string

const (
	StateIdle     PlayerState = "idle"
	StatePlaying  PlayerState = "playing"
	StatePaused   PlayerState = "paused"
	StateStopped  PlayerState = "stopped"
	StateBuffering PlayerState = "buffering"
)

// MediaPlayer stores the identity of a speaker/renderer. State, volume,
// capabilities and connectivity are refreshed from its real transport driver.
type MediaPlayer struct {
	ID               string      `json:"id"`
	Name             string      `json:"name"`
	DeviceID         string      `json:"device_id,omitempty"`
	Endpoint         string      `json:"endpoint,omitempty"`
	AreaID           *string     `json:"area_id,omitempty"`
	Platform         Platform    `json:"platform"`
	State            PlayerState `json:"state"`
	Volume           float64     `json:"volume"` // 0.0 to 1.0; zero when unknown
	Muted            bool        `json:"muted"`
	ControlAvailable bool        `json:"control_available"`
	ConnectionError  string      `json:"connection_error,omitempty"` // Last live probe failure; never persisted
	PairingRequired  bool        `json:"pairing_required,omitempty"`
	Capabilities     []string    `json:"capabilities,omitempty"`
	CurrentTitle     string      `json:"current_title,omitempty"`
	CurrentArtist    string      `json:"current_artist,omitempty"`
	// CurrentURL may include signed query tokens; retain it server-side only.
	CurrentURL       string      `json:"-"`
	PositionSeconds float64     `json:"position_seconds,omitempty"`
	DurationSeconds float64     `json:"duration_seconds,omitempty"`
	CreatedAt        time.Time   `json:"created_at"`
}

type PlayRequest struct {
	URL         string `json:"media_url"`
	Title       string `json:"title,omitempty"`
	Artist      string `json:"artist,omitempty"`
	ContentType string `json:"content_type,omitempty"`
}

type PlaybackStatus struct {
	State           PlayerState
	Volume          float64
	Muted           bool
	CurrentTitle    string
	CurrentArtist   string
	PositionSeconds float64
	DurationSeconds float64
	Capabilities    []string
}

type BroadcastAnnouncement struct {
	AudioURL        string   `json:"audio_url"`
	Message         string   `json:"message"`
	Volume          float64  `json:"volume"`                      // 0.0 to 1.0
	TargetPlayerIDs []string `json:"target_player_ids,omitempty"` // empty for all
}
