# Day-Ahead Dynamic Energy Tariffs Engine (WASI)

> **EXPERIMENTAL — not executable:** this is a source-only prototype. No `plugin.wasm` artifact is shipped and Domus has no WASM execution runtime, so it cannot run, classify, control, or protect anything. Do not rely on it for safety.

Aggiornamento quotidiano dei prezzi zonali dell'energia elettrica (PUN italiano, Nord Pool scandinavo, EPEX Spot centro-europeo).

- **Sicurezza di Rete**: Esegue chiamate HTTP esclusivamente verso le API pubbliche dei mercati dell'energia, con isolamento sandbox WASI.
- **Licenza**: Apache-2.0
