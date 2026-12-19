# Solar Irradiance & Clear-Sky Local Predictor (WASI)

> **EXPERIMENTAL — not executable:** this is a source-only prototype. No `plugin.wasm` artifact is shipped and Domus has no WASM execution runtime, so it cannot run, classify, control, or protect anything. Do not rely on it for safety.

Previsione della produzione solare fotovoltaica a 24–48 ore eseguita localmente su Domus OS tramite equazioni astronomiche ad alta precisione, senza dipendenza da server esterni o connessione a internet.

- **Modello Matematico**: Clear-Sky Ineichen / Perez
- **Licenza**: Apache-2.0
- **Esecuzione**: Sandboxed WASI con zero chiamate di rete esterne.
