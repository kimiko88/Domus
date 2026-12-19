# mmWave Radar Point-Cloud DSP & Micro-Presence Filter (WASI)

> **EXPERIMENTAL — not executable:** this is a source-only prototype. No `plugin.wasm` artifact is shipped and Domus has no WASM execution runtime, so it cannot run, classify, control, or protect anything. Do not rely on it for safety.

Elaborazione ad alta velocità di segnali radar FMCW a 24 GHz e 60 GHz (LD2410, MR60BHA1) per la rilevazione di micro-presenza (respiro da fermi) e allarme caduta persone vulnerabili.

- **Sicurezza Biometrica**: Tutti i dati radar rimangono confinati nel sandbox lineare WASI; nessun dato esce dal dispositivo.
- **Licenza**: Apache-2.0
