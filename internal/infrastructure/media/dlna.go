package media

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	domainMedia "github.com/domus-hub/domus/internal/domain/media"
	"go2tv.app/go2tv/v2/devices"
)

const maxUPnPDescriptionBytes = 1024 * 1024
const maxUPnPResponseBytes = 512 * 1024

type DLNADriver struct {
	scanner *LANScanner
}

func NewDLNADriver(scanner *LANScanner) *DLNADriver {
	return &DLNADriver{scanner: scanner}
}

func (d *DLNADriver) Platform() domainMedia.Platform { return domainMedia.PlatformDLNA }

func (d *DLNADriver) Capabilities() []string {
	return mediaCapabilities("play", "pause", "stop", "volume", "status")
}

func (d *DLNADriver) Discover(ctx context.Context) ([]*domainMedia.MediaPlayer, error) {
	found, err := d.scanner.Scan(ctx)
	if err != nil && len(found) == 0 {
		return nil, err
	}
	result := make([]*domainMedia.MediaPlayer, 0)
	for _, item := range found {
		if !strings.EqualFold(item.Type, devices.DeviceTypeDLNA) {
			continue
		}
		if _, err := validatePrivateHTTPURL(ctx, item.Addr); err != nil {
			continue
		}
		p := audioPlayer(item.Name, domainMedia.PlatformDLNA, item.ID, item.Addr)
		p.Capabilities = d.Capabilities()
		result = append(result, p)
	}
	return result, nil
}

type upnpService struct {
	ServiceType string `xml:"serviceType"`
	ControlURL  string `xml:"controlURL"`
}

type upnpDevice struct {
	FriendlyName string        `xml:"friendlyName"`
	UDN          string        `xml:"UDN"`
	Services     []upnpService `xml:"serviceList>service"`
	Devices      []upnpDevice  `xml:"deviceList>device"`
}

type upnpDescription struct {
	URLBase string     `xml:"URLBase"`
	Device  upnpDevice `xml:"device"`
}

type dlnaClient struct {
	descriptionURL *url.URL
	avTransportURL *url.URL
	avTransportType string
	renderingURL   *url.URL
	renderingType  string
	httpClient     *http.Client
}

func newDLNAClient(ctx context.Context, endpoint string) (*dlnaClient, error) {
	descriptionURL, err := validatePrivateHTTPURL(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("validate DLNA description URL: %w", err)
	}
	client := &http.Client{Timeout: 5 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, descriptionURL.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("read DLNA device description: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("DLNA description returned HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxUPnPDescriptionBytes+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxUPnPDescriptionBytes {
		return nil, errors.New("DLNA device description exceeds size limit")
	}

	var description upnpDescription
	if err := xml.Unmarshal(body, &description); err != nil {
		return nil, fmt.Errorf("parse DLNA device description: %w", err)
	}
	baseURL := descriptionURL
	if strings.TrimSpace(description.URLBase) != "" {
		parsedBase, err := url.Parse(strings.TrimSpace(description.URLBase))
		if err != nil {
			return nil, fmt.Errorf("invalid DLNA URLBase: %w", err)
		}
		baseURL = descriptionURL.ResolveReference(parsedBase)
	}
	avURL, avType := findUPnPService(&description.Device, "AVTransport")
	if avURL == "" {
		return nil, errors.New("DLNA renderer does not expose AVTransport")
	}
	resolvedAV, err := baseURL.Parse(avURL)
	if err != nil {
		return nil, fmt.Errorf("invalid AVTransport control URL: %w", err)
	}
	if err := validateUPnPControlURL(ctx, descriptionURL, resolvedAV); err != nil {
		return nil, err
	}

	renderURL, renderType := findUPnPService(&description.Device, "RenderingControl")
	var resolvedRender *url.URL
	if renderURL != "" {
		resolvedRender, err = baseURL.Parse(renderURL)
		if err != nil {
			return nil, fmt.Errorf("invalid RenderingControl URL: %w", err)
		}
		if err := validateUPnPControlURL(ctx, descriptionURL, resolvedRender); err != nil {
			return nil, err
		}
	}
	return &dlnaClient{
		descriptionURL: descriptionURL,
		avTransportURL: resolvedAV,
		avTransportType: avType,
		renderingURL: resolvedRender,
		renderingType: renderType,
		httpClient: client,
	}, nil
}

func findUPnPService(device *upnpDevice, serviceName string) (string, string) {
	for _, service := range device.Services {
		if strings.Contains(strings.ToLower(service.ServiceType), strings.ToLower(serviceName)) && service.ControlURL != "" {
			return service.ControlURL, service.ServiceType
		}
	}
	for i := range device.Devices {
		if control, serviceType := findUPnPService(&device.Devices[i], serviceName); control != "" {
			return control, serviceType
		}
	}
	return "", ""
}

func validateUPnPControlURL(ctx context.Context, descriptionURL, controlURL *url.URL) error {
	if controlURL == nil || controlURL.Hostname() == "" || controlURL.User != nil ||
		(controlURL.Scheme != "http" && controlURL.Scheme != "https") {
		return errors.New("DLNA service control URL is invalid")
	}
	if err := validatePrivateHost(ctx, controlURL.Hostname()); err != nil {
		return fmt.Errorf("DLNA control endpoint rejected: %w", err)
	}
	baseIPs, _ := net.DefaultResolver.LookupIPAddr(ctx, descriptionURL.Hostname())
	controlIPs, _ := net.DefaultResolver.LookupIPAddr(ctx, controlURL.Hostname())
	for _, baseIP := range baseIPs {
		for _, controlIP := range controlIPs {
			if baseIP.IP.Equal(controlIP.IP) {
				return nil
			}
		}
	}
	return errors.New("DLNA service control URL resolves to a different host than the renderer description")
}

type soapArg struct {
	name  string
	value string
}

func (c *dlnaClient) soap(ctx context.Context, controlURL *url.URL, serviceType, action string, args ...soapArg) ([]byte, error) {
	if controlURL == nil || strings.TrimSpace(serviceType) == "" {
		return nil, errors.New("UPnP service is unavailable")
	}
	var body strings.Builder
	body.WriteString(`<?xml version="1.0" encoding="utf-8"?>`)
	body.WriteString(`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/"><s:Body><u:`)
	body.WriteString(action)
	body.WriteString(` xmlns:u="`)
	_ = xml.EscapeText(&body, []byte(serviceType))
	body.WriteString(`">`)
	for _, arg := range args {
		body.WriteString("<")
		body.WriteString(arg.name)
		body.WriteString(">")
		_ = xml.EscapeText(&body, []byte(arg.value))
		body.WriteString("</")
		body.WriteString(arg.name)
		body.WriteString(">")
	}
	body.WriteString(`</u:`)
	body.WriteString(action)
	body.WriteString(`></s:Body></s:Envelope>`)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, controlURL.String(), strings.NewReader(body.String()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
	req.Header.Set("SOAPAction", `"`+serviceType+`#`+action+`"`)
	req.Header.Set("Connection", "close")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("UPnP %s failed: %w", action, err)
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxUPnPResponseBytes+1))
	if err != nil {
		return nil, err
	}
	if len(payload) > maxUPnPResponseBytes {
		return nil, errors.New("UPnP response exceeds size limit")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("UPnP %s returned HTTP %d: %s", action, resp.StatusCode, strings.TrimSpace(string(payload)))
	}
	if strings.Contains(string(payload), "<Fault") || strings.Contains(string(payload), ":Fault") {
		return nil, fmt.Errorf("UPnP %s returned a SOAP fault: %s", action, strings.TrimSpace(string(payload)))
	}
	return payload, nil
}

func (c *dlnaClient) transportInfo(ctx context.Context) (string, error) {
	payload, err := c.soap(ctx, c.avTransportURL, c.avTransportType, "GetTransportInfo",
		soapArg{name: "InstanceID", value: "0"})
	if err != nil {
		return "", err
	}
	var response struct {
		State string `xml:"Body>GetTransportInfoResponse>CurrentTransportState"`
	}
	if err := xml.Unmarshal(payload, &response); err != nil {
		return "", err
	}
	return strings.ToUpper(strings.TrimSpace(response.State)), nil
}

func (c *dlnaClient) volume(ctx context.Context) (float64, error) {
	if c.renderingURL == nil {
		return 0, errors.New("DLNA renderer has no RenderingControl service")
	}
	payload, err := c.soap(ctx, c.renderingURL, c.renderingType, "GetVolume",
		soapArg{name: "InstanceID", value: "0"},
		soapArg{name: "Channel", value: "Master"})
	if err != nil {
		return 0, err
	}
	var response struct {
		Value string `xml:"Body>GetVolumeResponse>CurrentVolume"`
	}
	if err := xml.Unmarshal(payload, &response); err != nil {
		return 0, err
	}
	value, err := strconv.ParseFloat(strings.TrimSpace(response.Value), 64)
	if err != nil {
		return 0, fmt.Errorf("parse DLNA volume: %w", err)
	}
	return math.Max(0, math.Min(1, value/100)), nil
}

func (c *dlnaClient) setVolume(ctx context.Context, volume float64) error {
	if c.renderingURL == nil {
		return errors.New("DLNA renderer has no RenderingControl service")
	}
	level := int(math.Round(math.Max(0, math.Min(1, volume)) * 100))
	_, err := c.soap(ctx, c.renderingURL, c.renderingType, "SetVolume",
		soapArg{name: "InstanceID", value: "0"},
		soapArg{name: "Channel", value: "Master"},
		soapArg{name: "DesiredVolume", value: strconv.Itoa(level)})
	return err
}

func (c *dlnaClient) getPosition(ctx context.Context) (title, artist string, position, duration float64, err error) {
	payload, err := c.soap(ctx, c.avTransportURL, c.avTransportType, "GetPositionInfo",
		soapArg{name: "InstanceID", value: "0"})
	if err != nil {
		return "", "", 0, 0, err
	}
	var response struct {
		Position string `xml:"Body>GetPositionInfoResponse>RelTime"`
		Duration string `xml:"Body>GetPositionInfoResponse>TrackDuration"`
		Metadata string `xml:"Body>GetPositionInfoResponse>TrackMetaData"`
	}
	if err := xml.Unmarshal(payload, &response); err != nil {
		return "", "", 0, 0, err
	}
	position = parseUPnPTime(response.Position)
	duration = parseUPnPTime(response.Duration)
	var meta struct {
		Title  string `xml:"title"`
		Artist string `xml:"artist"`
	}
	if response.Metadata != "" && response.Metadata != "NOT_IMPLEMENTED" {
		_ = xml.Unmarshal([]byte(response.Metadata), &meta)
	}
	return strings.TrimSpace(meta.Title), strings.TrimSpace(meta.Artist), position, duration, nil
}

func parseUPnPTime(value string) float64 {
	parts := strings.Split(value, ":")
	if len(parts) != 3 {
		return 0
	}
	h, e1 := strconv.ParseFloat(parts[0], 64)
	m, e2 := strconv.ParseFloat(parts[1], 64)
	s, e3 := strconv.ParseFloat(parts[2], 64)
	if e1 != nil || e2 != nil || e3 != nil {
		return 0
	}
	return h*3600 + m*60 + s
}

func (c *dlnaClient) status(ctx context.Context) (domainMedia.PlaybackStatus, error) {
	transport, err := c.transportInfo(ctx)
	if err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	status := domainMedia.PlaybackStatus{Capabilities: mediaCapabilities("play", "pause", "stop", "status")}
	switch transport {
	case "PLAYING":
		status.State = domainMedia.StatePlaying
	case "PAUSED_PLAYBACK":
		status.State = domainMedia.StatePaused
	case "TRANSITIONING":
		status.State = domainMedia.StateBuffering
	case "STOPPED", "NO_MEDIA_PRESENT":
		status.State = domainMedia.StateStopped
	default:
		status.State = domainMedia.StateIdle
	}
	if c.renderingURL != nil {
		if volume, volumeErr := c.volume(ctx); volumeErr == nil {
			status.Volume = volume
			status.Capabilities = append(status.Capabilities, "volume")
		}
	}
	if title, artist, position, duration, positionErr := c.getPosition(ctx); positionErr == nil {
		status.CurrentTitle = title
		status.CurrentArtist = artist
		status.PositionSeconds = position
		status.DurationSeconds = duration
	}
	return status, nil
}

func buildDIDL(request domainMedia.PlayRequest) string {
	title := strings.TrimSpace(request.Title)
	if title == "" {
		title = request.URL
	}
	mimeType := strings.TrimSpace(request.ContentType)
	if mimeType == "" {
		mimeType = "audio/mpeg"
	}
	var didl bytes.Buffer
	encoder := xml.NewEncoder(&didl)
	start := xml.StartElement{Name: xml.Name{Local: "DIDL-Lite"}, Attr: []xml.Attr{
		{Name: xml.Name{Local: "xmlns"}, Value: "urn:schemas-upnp-org:metadata-1-0/DIDL-Lite/"},
		{Name: xml.Name{Local: "xmlns:dc"}, Value: "http://purl.org/dc/elements/1.1/"},
		{Name: xml.Name{Local: "xmlns:upnp"}, Value: "urn:schemas-upnp-org:metadata-1-0/upnp/"},
	}}
	_ = encoder.EncodeToken(start)
	item := xml.StartElement{Name: xml.Name{Local: "item"}, Attr: []xml.Attr{
		{Name: xml.Name{Local: "id"}, Value: "0"},
		{Name: xml.Name{Local: "parentID"}, Value: "0"},
		{Name: xml.Name{Local: "restricted"}, Value: "1"},
	}}
	_ = encoder.EncodeToken(item)
	for _, field := range []struct{ name, value string }{
		{"dc:title", title},
		{"upnp:artist", request.Artist},
		{"upnp:class", "object.item.audioItem.musicTrack"},
	} {
		if field.value == "" {
			continue
		}
		_ = encoder.EncodeElement(field.value, xml.StartElement{Name: xml.Name{Local: field.name}})
	}
	resource := xml.StartElement{Name: xml.Name{Local: "res"}, Attr: []xml.Attr{
		{Name: xml.Name{Local: "protocolInfo"}, Value: "http-get:*:" + mimeType + ":*"},
	}}
	_ = encoder.EncodeElement(request.URL, resource)
	_ = encoder.EncodeToken(item.End())
	_ = encoder.EncodeToken(start.End())
	_ = encoder.Flush()
	return didl.String()
}

func (c *dlnaClient) load(ctx context.Context, request domainMedia.PlayRequest) error {
	metadata := ""
	if request.Title != "" || request.Artist != "" {
		metadata = buildDIDL(request)
	}
	if _, err := c.soap(ctx, c.avTransportURL, c.avTransportType, "SetAVTransportURI",
		soapArg{name: "InstanceID", value: "0"},
		soapArg{name: "CurrentURI", value: request.URL},
		soapArg{name: "CurrentURIMetaData", value: metadata}); err != nil {
		return err
	}
	_, err := c.soap(ctx, c.avTransportURL, c.avTransportType, "Play",
		soapArg{name: "InstanceID", value: "0"},
		soapArg{name: "Speed", value: "1"})
	return err
}

func (c *dlnaClient) setState(ctx context.Context, state domainMedia.PlayerState) error {
	action := ""
	args := []soapArg{{name: "InstanceID", value: "0"}}
	switch state {
	case domainMedia.StatePlaying:
		action = "Play"
		args = append(args, soapArg{name: "Speed", value: "1"})
	case domainMedia.StatePaused:
		action = "Pause"
	case domainMedia.StateStopped:
		action = "Stop"
	default:
		return fmt.Errorf("unsupported DLNA state %q", state)
	}
	_, err := c.soap(ctx, c.avTransportURL, c.avTransportType, action, args...)
	return err
}

type DLNADriver struct {
	scanner *LANScanner
}

func NewDLNADriver(scanner *LANScanner) *DLNADriver {
	return &DLNADriver{scanner: scanner}
}

func (d *DLNADriver) Platform() domainMedia.Platform { return domainMedia.PlatformDLNA }

func (d *DLNADriver) Capabilities() []string {
	return mediaCapabilities("play", "pause", "stop", "volume", "status")
}

func (d *DLNADriver) Discover(ctx context.Context) ([]*domainMedia.MediaPlayer, error) {
	found, err := d.scanner.Scan(ctx)
	if err != nil && len(found) == 0 {
		return nil, err
	}
	result := make([]*domainMedia.MediaPlayer, 0)
	for _, item := range found {
		if !strings.EqualFold(item.Type, devices.DeviceTypeDLNA) {
			continue
		}
		if _, err := validatePrivateHTTPURL(ctx, item.Addr); err != nil {
			continue
		}
		p := audioPlayer(item.Name, domainMedia.PlatformDLNA, item.ID, item.Addr)
		p.Capabilities = d.Capabilities()
		result = append(result, p)
	}
	return result, nil
}

func (d *DLNADriver) withClient(ctx context.Context, player *domainMedia.MediaPlayer, call func(*dlnaClient) (domainMedia.PlaybackStatus, error)) (domainMedia.PlaybackStatus, error) {
	client, err := newDLNAClient(ctx, player.Endpoint)
	if err != nil {
		return domainMedia.PlaybackStatus{}, err
	}
	return call(client)
}

func (d *DLNADriver) Probe(ctx context.Context, player *domainMedia.MediaPlayer) (domainMedia.PlaybackStatus, error) {
	return d.withClient(ctx, player, func(client *dlnaClient) (domainMedia.PlaybackStatus, error) {
		return client.status(ctx)
	})
}

func (d *DLNADriver) Play(ctx context.Context, player *domainMedia.MediaPlayer, request domainMedia.PlayRequest) (domainMedia.PlaybackStatus, error) {
	return d.withClient(ctx, player, func(client *dlnaClient) (domainMedia.PlaybackStatus, error) {
		if err := client.load(ctx, request); err != nil {
			return domainMedia.PlaybackStatus{}, err
		}
		status, err := client.status(ctx)
		if err != nil {
			return domainMedia.PlaybackStatus{State: domainMedia.StatePlaying, Capabilities: d.Capabilities()}, nil
		}
		return status, nil
	})
}

func (d *DLNADriver) SetState(ctx context.Context, player *domainMedia.MediaPlayer, state domainMedia.PlayerState) (domainMedia.PlaybackStatus, error) {
	return d.withClient(ctx, player, func(client *dlnaClient) (domainMedia.PlaybackStatus, error) {
		if err := client.setState(ctx, state); err != nil {
			return domainMedia.PlaybackStatus{}, err
		}
		status, err := client.status(ctx)
		if err != nil {
			return domainMedia.PlaybackStatus{State: state, Capabilities: d.Capabilities()}, nil
		}
		return status, nil
	})
}

func (d *DLNADriver) SetVolume(ctx context.Context, player *domainMedia.MediaPlayer, volume float64) (domainMedia.PlaybackStatus, error) {
	return d.withClient(ctx, player, func(client *dlnaClient) (domainMedia.PlaybackStatus, error) {
		if err := client.setVolume(ctx, volume); err != nil {
			return domainMedia.PlaybackStatus{}, err
		}
		status, err := client.status(ctx)
		if err != nil {
			return domainMedia.PlaybackStatus{Volume: volume, Capabilities: d.Capabilities()}, nil
		}
		return status, nil
	})
}
