# NVR, voice privacy and WASM status

## RTSP / NVR
Ingestion reconnects with exponential backoff (1s doubling to 30s) until
stopped. H.264 video is depacketized (RFC 6184 single/STAP-A/FU-A) into
access units with measured dimensions, FPS (RTP timestamps), keyframe and
drop counters in the NVR status.

Segment recording is opt-in: set `DOMUS_NVR_RECORD_DIR`; optional
`DOMUS_NVR_RETENTION_DAYS` (default 7), `DOMUS_NVR_MAX_MB` (default 1024)
and `DOMUS_NVR_SEGMENT_MINUTES` (default 10). Per camera (dirs 0700, files
0600, pruned by age and total size) Domus writes both length-prefixed RTP
records with CRC32 (`.rtpseg`, forensics) and playable fragmented MP4
segments (`.mp4`, H.264, one fragment per GOP/~2 s; written as `.part` and
renamed on rotation/close). Non-H.264 video (e.g. H.265) is recorded raw
only and declared in stats.

WebRTC live view (`POST /api/v1/cameras/{id}/webrtc`, authenticated admin
with camera-view permission) serves the same H.264 samples via
pion/webrtc (ICE/DTLS/SRTP). The camera must already be ingesting with a
recent keyframe, otherwise signaling fails `409` instead of fabricating
SDP. ICE defaults to LAN host candidates (plus loopback for kiosk use);
configure `DOMUS_WEBRTC_ICE_SERVERS` (`url[|user|pass]`, comma-separated),
`DOMUS_WEBRTC_NAT_IPS`, `DOMUS_WEBRTC_UDP_PORTS` (`min-max`) and
`DOMUS_WEBRTC_TCP_PORT` (ICE-TCP fallback for UDP-blocked networks) as
needed. Audio is not forwarded and PLI cannot be relayed to the RTSP
camera, so receivers resync at the next natural keyframe.

Pixel decoding is opt-in (`DOMUS_NVR_PIXEL_DECODE=1`) and uses an external
ffmpeg binary (`DOMUS_FFMPEG_PATH` or PATH); without ffmpeg the status
reports `pixel_decode=unavailable` and no frames are invented. AI
inference and event clips remain not implemented and fail closed.

## Voice / wake privacy
Two wake modes, selected with `wake_mode` (plugin config) /
`DOMUS_VOICE_SATELLITE_WAKE_MODE` (satellite binary):

- `local`: on-device template model, no wake audio leaves the device.
  Enroll the phrase from at least 3 recordings made with the listening
  microphone, then point `local_wake_model_path` /
  `DOMUS_VOICE_SATELLITE_LOCAL_WAKE_MODEL` at the model file:
  `domus-wake-enroll -name ehi_domus -out ehi_domus.json take1.wav take2.wav take3.wav`
  (WAV PCM16 mono or raw PCM16, 16 kHz). Detection is mel-band
  log-energy features + DTW template matching with a per-model
  threshold (default 0.73, override `local_wake_threshold`). It is a
  speaker-dependent template matcher, not a neural model: expect
  openWakeWord-class accuracy only after in-room validation, and
  re-enroll if the speaker/microphone changes. No model is bundled;
  a missing/invalid model fails startup (fail-closed).
- `wyoming`: external Wyoming/openWakeWord service. This streams
  microphone audio off-device, so it requires explicit consent:
  `allow_wake_egress=true` / `DOMUS_VOICE_SATELLITE_ALLOW_WAKE_EGRESS=true`.
  An address alone no longer implies consent.

Uploading the captured command to the hub likewise requires
`allow_command_egress=true` /
`DOMUS_VOICE_SATELLITE_ALLOW_COMMAND_EGRESS=true`; without it the
command is discarded after capture. The software privacy mute and the
mute file (`privacy_mute_file`, hardware switch) discard pre-roll and
command audio in both modes and clear the local detector's buffers:
muted audio is never forwarded or scored.

## WASM apps
A real sandbox runtime is bundled (`internal/plugins/wasm`, wazero,
pure Go). Guest modules run with:

- verified install only: pinned SHA-256 and/or Ed25519 signature over
  the module bytes; marketplace WASM artifacts additionally require a
  signed repository index (unsigned indexes cannot pin executable code)
  and imports within the sandbox allowlist;
- no WASI, filesystem, network, environment or args. The only imports
  are capability-gated host functions: `domus.log` (`log:write`),
  `domus.publish_event` (`events:write`, `plugin.*` types only, source
  forced to `wasm:<plugin-id>`), `domus.now_ms` (`clock:read`);
- memory capped in 64 KiB pages (default 16 = 1 MiB, max 256);
  `memory.grow` past the cap returns -1, out-of-bounds traps;
- per-call wall/CPU deadline (default 250 ms, max 5 s): a guest that
  loops forever is terminated and the instance stays poisoned until
  restarted. (wazero has no instruction fuel; the guest is
  single-threaded and host calls are capped, so the deadline bounds
  guest CPU.)
- hooks `domus_init()`, `domus_handle_event(ptr,len)`,
  `domus_handle_command(ptr,len)` (JSON/raw bytes written via the
  guest's `domus_alloc` export), each returning an i32 status.
  `_start`/start sections are never executed.

Store catalog WASM entries remain metadata without a verified
artifact, so installing those still fails closed; installable WASM
packages come through the signed marketplace catalog.
