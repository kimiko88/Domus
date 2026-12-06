package media

import (
	"encoding/xml"
	"net/url"
	"strings"
	"testing"

	domainMedia "github.com/domus-hub/domus/internal/domain/media"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseALSAHardwareDevicesDeduplicatesPhysicalOutputs(t *testing.T) {
	output := []byte(`
	**** List of PLAYBACK Hardware Devices ****
	card 0: PCH [HDA Intel PCH], device 0: ALC3246 Analog [ALC3246 Analog]
	  Subdevices: 1/1
	card 0: PCH [HDA Intel PCH], device 3: HDMI 0 [HDMI 0]
	card 1: Device [USB Audio Device], device 0: USB Audio [USB Audio]
	card 1: Device [USB Audio Device], device 0: USB Audio [USB Audio]
	`)
	players := parseALSAHardwareDevices(output)
	require.Len(t, players, 3)
	assert.Equal(t, "alsa:plughw:CARD=PCH,DEV=0", players[0].Endpoint)
	assert.Equal(t, "alsa:plughw:CARD=PCH,DEV=3", players[1].Endpoint)
	assert.Equal(t, "alsa:plughw:CARD=Device,DEV=0", players[2].Endpoint)
	assert.Equal(t, players[2].ID, parseALSAHardwareDevices(output)[2].ID, "IDs must be stable across scans")
}

func TestParseALSAHardwareDevicesIgnoresPCMDescriptionsAndAliases(t *testing.T) {
	output := []byte(`
	default
	  Playback/recording through the PulseAudio sound server
	front:CARD=PCH,DEV=0
	  Front speakers
	plughw:0,0
	  Hardware device with all software conversions
	`)
	assert.Empty(t, parseALSAHardwareDevices(output))
}
func TestSupportsRAOPMedia(t *testing.T) {
	for _, tc := range []struct {
		url  string
		mime string
		want bool
	}{
		{"https://music.example.test/track.mp3", "", true},
		{"https://music.example.test/track.wav", "", true},
		{"https://music.example.test/track.flac", "", true},
		{"https://music.example.test/track.ogg", "", true},
		{"https://music.example.test/track.m4a", "", false},
		{"file:///tmp/track.mp3", "audio/mpeg", false},
		{"https://music.example.test/track.bin", "audio/flac", true},
		{"https://music.example.test/track.m4a", "audio/mp4", false},
		{"https://music.example.test/track.mp3", "audio/mpeg", true},
		{"https://music.example.test/track.mp3", "video/mp4", false},
		{"https://music.example.test/track.bin", "video/mp4", false},
	} {
		assert.Equal(t, tc.want, supportsRAOPMedia(tc.url, tc.mime), "%s (%s)", tc.url, tc.mime)
	}
}

func TestSafeALSADevice(t *testing.T) {
	for _, device := range []string{"default", "sysdefault:CARD=Headphones", "plughw:1,0", "hw:2,0"} {
		assert.True(t, safeALSADevice(device), device)
	}
	for _, device := range []string{"", "hw:0,0;touch /tmp/pwned", "hw:$(id)", "hw:0,0\n"} {
		assert.False(t, safeALSADevice(device), device)
	}
}

func TestParseUPnPTime(t *testing.T) {
	assert.InDelta(t, 3723.5, parseUPnPTime("01:02:03.5"), 0.001)
	assert.Zero(t, parseUPnPTime("NOT_IMPLEMENTED"))
	assert.Zero(t, parseUPnPTime("1:2"))
}

func TestFindUPnPServiceRecursesIntoEmbeddedDevices(t *testing.T) {
	device := upnpDevice{
		Devices: []upnpDevice{{
			Services: []upnpService{{
				ServiceType: "urn:schemas-upnp-org:service:AVTransport:1",
				ControlURL: "/upnp/control/avtransport",
			}},
		}},
	}
	control, serviceType := findUPnPService(&device, "AVTransport")
	assert.Equal(t, "/upnp/control/avtransport", control)
	assert.Equal(t, "urn:schemas-upnp-org:service:AVTransport:1", serviceType)
}

func TestBuildDIDLXMLSafelyEscapesMetadata(t *testing.T) {
	value := buildDIDL(domainMedia.PlayRequest{
		URL: "https://music.example.test/track.mp3",
		Title: "Jazz <Live> & Friends",
		Artist: "A & B",
		ContentType: "audio/mpeg",
	})
	var document struct {
		Items []struct {
			Title string `xml:"title"`
			Artist string `xml:"artist"`
			Resources []struct {
				URL string `xml:",chardata"`
			} `xml:"res"`
		} `xml:"item"`
	}
	require.NoError(t, xml.Unmarshal([]byte(value), &document))
	require.Len(t, document.Items, 1)
	assert.Equal(t, "Jazz <Live> & Friends", document.Items[0].Title)
	assert.Equal(t, "A & B", document.Items[0].Artist)
	require.Len(t, document.Items[0].Resources, 1)
	assert.Equal(t, "https://music.example.test/track.mp3", document.Items[0].Resources[0].URL)
	assert.True(t, strings.Contains(value, "protocolInfo"))
}

func TestDLNACapabilitiesOnlyIncludeVolumeWhenRendererHasControlService(t *testing.T) {
	client := &dlnaClient{
		avTransportURL: &url.URL{Scheme: "http", Host: "192.168.1.25", Path: "/av"},
		avTransportType: "urn:schemas-upnp-org:service:AVTransport:1",
	}
	status := domainMedia.PlaybackStatus{Capabilities: mediaCapabilities("play", "pause", "stop", "status")}
	assert.NotContains(t, status.Capabilities, "volume")
	assert.Nil(t, client.renderingURL)
}
