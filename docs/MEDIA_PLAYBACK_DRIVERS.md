# Domus media playback drivers

Domus exposes a common renderer API while keeping the protocol-specific work in
separate drivers. The current implementation supports Google Cast, DLNA/UPnP,
AirPlay audio through RAOP, and local Raspberry Pi output through MPV/ALSA.

A row in `media_players` is a saved device identity, not proof that the device
is online. Domus probes a renderer before enabling playback controls and reads
its live state through the corresponding protocol.

## What each driver supports

| Driver | Discovery | Play URL | Pause | Stop | Volume | Live status |
|---|---|---:|---:|---:|---:|---:|
| Google Cast | mDNS | Yes | Yes | Yes | Yes | Yes |
| DLNA / UPnP | SSDP | Yes | Yes | Yes | When RenderingControl is advertised | Yes |
| AirPlay audio (RAOP) | mDNS | Yes | No | Yes | Yes | Volume; RAOP does not provide the same renderer status as Cast/DLNA |
| Local ALSA | Local device enumeration | Yes | Yes | Yes | Yes | MPV IPC |

AirPlay is deliberately not given a Pause button: RAOP streams can be started,
stopped and volume-adjusted, but the RAOP path used here does not expose a
reliable pause/resume operation. Resume starts the previous URL again.

## Install on Raspberry Pi OS / Debian

Run the normal Domus installer as root:

```bash
sudo ./deployments/scripts/install.sh
```

The installer adds the local audio dependencies (`mpv`, `alsa-utils`), Python
virtual-environment support, and an isolated pyatv 0.18.0 environment at:

```text
/opt/domus/venvs/media
```

On ARM Raspberry Pi systems, the installer also builds the `miniaudio`
dependency from source instead of using its prebuilt wheel. The pyatv project
documents an illegal-instruction issue with some Raspberry Pi miniaudio wheels.
The installer provisions Python development headers plus OpenSSL/libffi headers;
it adds `build-essential` only when a compiler is missing and applies pip's
`--no-binary=miniaudio` option for that platform.

It writes the following settings into `/etc/domus/domus.env` without replacing
existing values:

```text
DOMUS_MEDIA_PYTHON=/opt/domus/venvs/media/bin/python
DOMUS_MEDIA_AIRPLAY_STORAGE=/var/lib/domus/pyatv.conf
```

pyatv pairing credentials are stored in the Domus data directory. The systemd
unit uses a restrictive umask and keeps the storage inside
`/var/lib/domus`. Local output is allowed through the ALSA device group only;
other physical devices remain denied by the systemd device policy.

To verify the installed local audio devices:

```bash
sudo -u domus aplay -l
sudo -u domus /usr/bin/mpv --version
```

Domus deliberately uses `aplay -l`, which lists physical playback card/device
pairs. It does not expose every entry from `aplay -L`: names such as
`default`, `sysdefault`, `hw` and `plughw` are often aliases or wrappers
around the same PCM output, not separate speakers. Domus creates one
`plughw:CARD=...,DEV=...` renderer per physical pair so ALSA can still convert
sample formats without showing the same output several times.

The Domus service user must belong to the `audio` group. The installer uses
`SupplementaryGroups=audio` in the systemd unit; it does not grant access to
the entire host device tree.

## Network requirements

Discovery and playback work best when the Raspberry Pi and speakers are on the
same LAN/VLAN and wireless client isolation is disabled.

- **Google Cast:** mDNS discovery (UDP 5353) and Cast control on TCP 8009.
- **DLNA / UPnP:** SSDP discovery (UDP 1900 multicast), followed by HTTP device
  description and SOAP requests to the renderer's advertised control endpoints.
- **AirPlay / RAOP:** mDNS discovery and the receiver's advertised RAOP service.
  Pairing and the audio stream use the network ports advertised by the receiver.
  When `avahi-browse` is installed and the Avahi daemon is running, Domus also
  resolves `_raop._tcp` entries and asks pyatv to scan only the RAOP hosts that
  its multicast scan missed. Avahi is an optional discovery fallback; it does
  not replace pyatv for device validation or playback.
- **Local ALSA:** no network discovery; MPV opens a local PCM device exposed by
  ALSA (for example `default`, `sysdefault:CARD=...` or `plughw:1,0`).

Do not put the Raspberry Pi and speakers behind separate guest Wi-Fi networks
or a router that blocks multicast. SSDP and mDNS are normally not routed across
VLANs unless a reflector/repeater is configured.

The LAN scanner data is untrusted. Domus accepts only private LAN addresses
for Cast, DLNA and RAOP endpoints. DLNA description/control URLs are checked
against the renderer host, and HTTP redirects are not followed.

## Discover and register speakers

Open **Audio Multi-room** and select **Cerca dispositivi**. Domus scans the
network and lists the protocols that actually responded. Choose a room/area if
you want to assign the new renderer, then select **Aggiungi**.

For an AirPlay receiver that needs RAOP pairing, choose **Associa e aggiungi**
and enter the PIN displayed by the receiver. Domus stores the pairing
credentials in the pyatv storage file and registers the speaker only after
pairing succeeds.

AirPlay card names include the model when pyatv can identify it (for example,
`HomePod mini — Camera da letto` or `Apple TV 4 — Camera Mia`). If the model
is unknown, Domus keeps the receiver's advertised name instead of guessing.

The service uses the storage path configured by
`DOMUS_MEDIA_AIRPLAY_STORAGE` (installed by default as
`/var/lib/domus/pyatv.conf`). A manual `atvremote` check must use the same
file; otherwise it may test a different per-user file:

```bash
sudo -u domus /opt/domus/venvs/media/bin/atvremote \
  --storage-filename /var/lib/domus/pyatv.conf --debug scan
```

A zero-byte pyatv storage file is safely treated as new storage because it
cannot contain pairing credentials. A non-empty invalid file is left intact
and reported as a configuration error; back it up before repairing it.

Manual registration is available when discovery is blocked. Supply the actual
renderer endpoint, not a marketing name:

- Cast: `192.168.1.25:8009`
- DLNA: the renderer's device-description URL, for example
  `http://192.168.1.30:1400/xml/device_description.xml`
- AirPlay RAOP: the receiver's LAN IP address
- Local output: an ALSA PCM name such as `alsa:default`

For local output, the preferred method is to discover ALSA devices first. Do
not type shell commands or arbitrary device paths into the endpoint field.

## Play a stream

Each renderer card has a URL field. Enter a direct HTTP(S) URL that the
renderer itself can fetch, then press **Riproduci**. The URL must not be a
browser-only URL or a path that exists only on the Raspberry Pi's filesystem.
For example, a renderer cannot fetch `http://127.0.0.1:4533/...` unless that
address refers to the renderer itself.

The media source needs to be reachable from the speaker. Use a LAN address or
hostname resolvable by the speaker, and a URL that does not require browser
cookies or an interactive login. Domus does not currently include a music
catalogue, media proxy, or automatic transcoder; it controls renderers and
passes them a URL.

RAOP currently supports MP3, WAV, FLAC and OGG URLs through pyatv. Cast and DLNA
media compatibility depends on the receiver firmware and the MIME type exposed
by the source.

## API

All endpoints are under the authenticated `/api/v1/media` namespace and use
the same permission checks as the Home Assistant device-control operations.

Discover devices:

```http
POST /api/v1/media/discover
Content-Type: application/json

{}
```

Register a discovered or manually specified device:

```http
POST /api/v1/media/players
Content-Type: application/json

{
  "name": "Speaker Salotto",
  "platform": "dlna",
  "device_id": "uuid:renderer-1",
  "endpoint": "http://192.168.1.25:1400/xml/device_description.xml",
  "area_id": "area-living-room"
}
```

Pair an AirPlay RAOP receiver:

```http
POST /api/v1/media/pair-airplay
Content-Type: application/json

{
  "endpoint": "192.168.1.35",
  "pin": "1234"
}
```

Play a direct media URL:

```http
POST /api/v1/media/players/{id}/play
Content-Type: application/json

{
  "media_url": "http://192.168.1.20:8080/music/track.mp3",
  "title": "Track title",
  "artist": "Artist",
  "content_type": "audio/mpeg"
}
```

The state endpoint accepts `playing`, `paused` or `stopped`; the service
checks the probed per-device capability before sending the command. Volume is
a number between `0` and `1`. A renderer that does not support a requested
operation returns HTTP 409 with `MEDIA_OPERATION_UNSUPPORTED`. A missing or
unreachable transport returns HTTP 501 or a gateway error instead of a fake
success.

## Current limitations

- The application does not yet include a music-library browser or a media
  proxy/transcoder. A reachable HTTP(S) stream URL is required.
- Multi-room synchronisation/grouping is not implemented. Each renderer is
  controlled independently; the UI does not claim sample-accurate sync.
- AirPlay support here is RAOP audio. It does not expose Pause and does not
  provide the same current-track/transport status as Cast or DLNA.
- Voice announcements remain disabled until a Piper/TTS pipeline can produce
  a real audio URL and the announcement can be sent through the configured
  drivers.
- Discovery is dependent on multicast being permitted on the local network.
  Pairing may be required for some AirPlay receivers.

## Troubleshooting

Inspect service logs:

```bash
sudo journalctl -u domus -f
```

Check the local audio devices and MPV availability:

```bash
sudo -u domus aplay -L
sudo -u domus /usr/bin/mpv --version
```

Check the pyatv environment:

```bash
sudo -u domus /opt/domus/venvs/media/bin/python -c 'import pyatv; print(pyatv.__version__)'
sudo -u domus /opt/domus/venvs/media/bin/atvremote --storage-filename /var/lib/domus/pyatv.conf scan
```

If a speaker was paired outside Domus, use the same storage filename shown
above when pairing; otherwise the credentials will be saved in a different
file and Domus will still report that pairing is required.

### HomePod mini is not discovered

HomePod mini is supported by pyatv as an RAOP audio target. Start by checking
Bonjour discovery from the Raspberry Pi itself:

```bash
sudo apt install avahi-utils
sudo avahi-browse --all --resolve --terminate | grep -Ei 'raop|airplay|homepod'
sudo -u domus /opt/domus/venvs/media/bin/atvremote \
  --storage-filename /var/lib/domus/pyatv.conf scan
```

The HomePod and Raspberry Pi must be on the same LAN. Allow mDNS multicast
(UDP 5353), and disable guest-Wi-Fi/client isolation or inter-VLAN filtering
between them. In the Apple Home app, open Home Settings, then **Speakers &
TV**, and set **Allow Speaker Access** to **Anyone on the Same Network** while
testing. With more restrictive HomePod access settings, pyatv can report the
RAOP service as pairing-disabled rather than offering a PIN pairing flow.

If Avahi cannot see the HomePod's `_raop._tcp` / `_airplay._tcp` service,
the issue is below Domus (HomePod access configuration, multicast or network
isolation). If Avahi sees it but the pyatv scan does not, inspect the Domus
AirPlay discovery error and service log; the bridge uses the same pyatv scanner.

## Bluetooth A2DP speakers

Domus can use Bluetooth A2DP speakers (including Amazon Echo Pop) as individual media renderers. The Bluetooth driver is separate from the local ALSA driver and uses BlueZ for discovery/pairing plus BlueALSA's ALSA PCM plugin for MPV playback.

The installer adds `bluez-alsa-utils`, `libasound2-plugin-bluez`, and `bluez-tools`, then configures the BlueALSA service with both `a2dp-source` and `a2dp-sink` roles:
- `a2dp-source` lets the Raspberry Pi send audio to a Bluetooth speaker.
- `a2dp-sink` lets the Raspberry Pi receive audio from another Bluetooth source.

Each discovered speaker is identified by its Bluetooth MAC address and receives its own ALSA endpoint, for example:

```text
alsa:bluealsa:DEV=28:73:F6:33:8A:51,PROFILE=a2dp
```

Open **Media / Audio**, use **Discover** to find speakers, and add each Echo Pop separately. Domus pairs and trusts the selected address before registering its renderer. The Bluetooth panel also exposes the controller power and discoverability state.

A system-level `bt-agent` (NoInputNoOutput) remains registered so an Echo can initiate pairing with the Raspberry Pi. It accepts Just Works authorization only while BlueZ pairing is enabled; Domus turns `Pairable` on together with discoverability and turns both off when visibility is disabled. The controller is automatically powered off after 30 minutes without Bluetooth connections or discovery activity. A connected device or active Bluetooth scan prevents automatic shutdown. A manual power-off remains in effect until the user explicitly powers Bluetooth on again.

Multiple Echo Pop devices can be paired and registered independently. Domus treats them as separate renderers; this does not create an Amazon multi-room group or guarantee synchronized playback across multiple Bluetooth speakers. Select and test each renderer individually.

## HomePod mini discovery

AirPlay discovery first uses pyatv and then falls back to Avahi `_raop._tcp` host discovery for RAOP devices that do not appear in the multicast scan. The AirPlay driver has a longer discovery/probe budget than generic LAN renderers so the direct-host fallback and connection setup can complete on slower HomePod responses.