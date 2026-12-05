package media

import (
	"mime"
	"net/url"
	"path"
	"strings"
)

// InferContentType derives a useful media MIME type from a direct stream URL.
// Unknown extensions remain octet-stream instead of being mislabeled as MP3.
func InferContentType(rawURL string) string {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "application/octet-stream"
	}
	ext := strings.ToLower(path.Ext(parsed.Path))
	switch ext {
	case ".mp3":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".flac":
		return "audio/flac"
	case ".ogg", ".oga", ".opus":
		return "audio/ogg"
	case ".aac":
		return "audio/aac"
	case ".m4a":
		return "audio/mp4"
	case ".mp4":
		return "video/mp4"
	}
	if value := mime.TypeByExtension(ext); value != "" {
		return strings.TrimSpace(strings.SplitN(value, ";", 2)[0])
	}
	return "application/octet-stream"
}
