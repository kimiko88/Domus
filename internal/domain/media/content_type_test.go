package media

import "testing"

func TestInferContentTypeFromDirectURL(t *testing.T) {
	tests := []struct {
		name string
		url string
		want string
	}{
		{"MP3 with signed query", "https://music.example.test/track.mp3?token=secret", "audio/mpeg"},
		{"WAV", "https://music.example.test/track.wav", "audio/wav"},
		{"FLAC", "https://music.example.test/track.flac", "audio/flac"},
		{"OGG", "https://music.example.test/track.ogg", "audio/ogg"},
		{"Opus", "https://music.example.test/track.opus", "audio/ogg"},
		{"M4A is not MP3", "https://music.example.test/track.m4a", "audio/mp4"},
		{"unknown extension", "https://music.example.test/track.unknown", "application/octet-stream"},
		{"no extension", "https://music.example.test/live", "application/octet-stream"},
		{"invalid URL", "://invalid", "application/octet-stream"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := InferContentType(test.url); got != test.want {
				t.Fatalf("InferContentType(%q) = %q, want %q", test.url, got, test.want)
			}
		})
	}
}
