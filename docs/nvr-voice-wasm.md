# NVR, voice privacy and WASM status

## RTSP / NVR
Ingestion reconnects with exponential backoff (1s doubling to 30s) until
stopped. Segment recording is opt-in: set `DOMUS_NVR_RECORD_DIR`; optional
`DOMUS_NVR_RETENTION_DAYS` (default 7) and `DOMUS_NVR_MAX_MB` (default
1024). Segments are length-prefixed RTP payload records with CRC32 in
per-camera directories (0700, files 0600), pruned by age and total size.
They are not playable MP4 clips: decode, transcode, WebRTC and inference
are not implemented and their endpoints fail closed.

## Voice / wake privacy
Wake-word detection is external (Wyoming). The satellite supports a
software privacy mute and a mute file for a hardware switch; while muted,
pre-roll and command audio are discarded and never forwarded to the wake
service or hub. No wake model is bundled or claimed.

## WASM apps
No WASM/WASI sandbox runtime is bundled. WASM catalog entries are
experimental metadata; installing one fails closed instead of reporting a
fabricated success. A future runtime must enforce CPU, memory, wall-time
and capability limits before this changes.
